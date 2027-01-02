package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	// mayLandReads is shorter than the 3 seconds that the agents plugin waits for factory.may-land.
	mayLandReads = 2500 * time.Millisecond

	mayLandNotPassed = "Card #%s has not passed its final gate, or the user took the approval back. Nothing was committed. Do not call git_land again: end your turn."
	mayLandDone      = "Card #%s is closed already. Nothing was committed. A change after that needs a new card: end your turn."
	mayLandLabel     = "Card #%s now changes something that only the user may approve (%s). Nothing was committed and the user decides. Do not call git_land again: end your turn."
	mayLandUnread    = "Clubmate could not read which files card #%s changes, so nothing was committed. Call git_land again in this turn."
	mayLandToUser    = "Clubmate still can not read which files card #%s changes. Nothing was committed and the user decides. Do not call git_land again: end your turn."
	mayLandElsewhere = "Card #%s lands in %s. Nothing was committed. Call git_land with into %s."
	mayLandPR        = "Card #%s ends with a pull request, so nothing was committed to the base. Do not call git_land again: call factory_pr_open."
	mayLandOther     = "Another session works on card #%s now. Nothing was committed. Do not call git_land again: end your turn."
	mayLandNoRun     = "Clubmate could not read yet which session works on card #%s, so nothing was committed. Call git_land again in this turn; if it says this again, end your turn and say so."
	mayLandWaits     = "Card #%s waits for %s. Nothing was committed. Do not call git_land again: end your turn, and Clubmate prompts you in this session when it goes on."
	mayLandDay       = "A session of the daily retro lands nothing. Nothing was committed. Do not call git_land again: end your turn."
	mayLandRevert    = "The user did not ask to revert card #%s. Nothing was committed. End your turn."
)

var errAgentsOnly = errors.New("only the agents plugin asks if a card may land or its session may be handed off")

type mayLandArgs struct {
	Card    string   `json:"card"`
	Session string   `json:"session"`
	Into    string   `json:"into"`
	Files   []string `json:"files,omitempty"`
	Unread  bool     `json:"unread,omitempty"`
	// Last says that git commits right after this answer, so the card is landing from now on.
	Last bool `json:"last,omitempty"`
}

type mayLandReply struct {
	OK   bool   `json:"ok"`
	Text string `json:"text,omitempty"`
}

// refusesEarly gives the refusals that need git or the sessions, so it runs before the lock. All of it ends before the agents plugin stops to wait for the answer.
func (a *app) refusesEarly(ctx context.Context, ws string, c Card, args mayLandArgs, revert bool) string {
	ctx, cancel := context.WithTimeout(ctx, mayLandReads)
	defer cancel()
	if text := a.notItsSession(ctx, ws, args); text != "" {
		return fmt.Sprintf(text, cardNo(c))
	}
	if revert || args.Into != "" && args.Into == c.Branch {
		return ""
	}
	if err := a.mergedFirst(ctx, ws, c); err != nil {
		return err.Error()
	}
	return ""
}

// landRefusal says why the card may not land there now. Over says that nothing else is asked: the run brings work to the card's own branch, or it reverts the card.
func landRefusal(b Board, c Card, args mayLandArgs, revert bool) (text string, over bool) {
	no := func(format string, more ...any) (string, bool) {
		return fmt.Sprintf(format, append([]any{cardNo(c)}, more...)...), false
	}
	switch {
	case args.Into != "" && args.Into == c.Branch:
		return "", true
	case args.Into != "" && startBase(c, b) != "" && args.Into != landsIn(c, b):
		return no(mayLandElsewhere, landsIn(c, b), landsIn(c, b))
	case revert && (c.Landing == nil || !c.Landing.Reverted):
		return no(mayLandRevert)
	case revert && c.PR != nil && c.PR.State == prMerged:
		return no(mayLandPR)
	case revert:
		return "", true
	case c.State == stateDone || c.State == stateWontDo:
		return no(mayLandDone)
	case len(c.holding(b)) > 0:
		return no(mayLandWaits, numbersOf(c.holding(b)))
	case !approved(b, c):
		return no(mayLandNotPassed)
	case c.Landing.Ends == endsPR:
		return no(mayLandPR)
	}
	return "", false
}

// riskAnswer is what the board's list says about a landing. An empty Text lets it go on.
type riskAnswer struct {
	Text  string
	Marks []RiskMark
	// ToUser gives the card back to the user, Changed says that the card has something to store.
	ToUser, Changed bool
}

// landingRisk asks the board's list. An ordinary card of a shared branch passes: Accept and land answers for its files and labels.
func landingRisk(b Board, c *Card, args mayLandArgs, now time.Time) riskAnswer {
	if c.landsShared() || c.Landing.ByUser || len(b.Risk) == 0 {
		return riskAnswer{}
	}
	marks := landingMarks(b, c, args, now)
	switch {
	case len(marks) > 0:
		return riskAnswer{Text: fmt.Sprintf(mayLandLabel, cardNo(*c), markWords(marks)), Marks: marks, ToUser: true}
	case args.Unread && !unreadAgain(c.Landing, now):
		return riskAnswer{Text: fmt.Sprintf(mayLandUnread, cardNo(*c)), Changed: noteUnread(c.Landing, now) == nil}
	case args.Unread:
		return riskAnswer{Text: fmt.Sprintf(mayLandToUser, cardNo(*c)), ToUser: true}
	case c.Landing.UnreadAt.IsZero():
		return riskAnswer{}
	}
	c.Landing.UnreadAt = time.Time{}
	return riskAnswer{Changed: true}
}

func mayLandCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args mayLandArgs) (any, error) {
	if cmd.Agent || cmd.Via != viaAgents {
		return nil, errAgentsOnly
	}
	ws := cmd.WorkspaceID
	if dayretro.IsDay(args.Card) {
		return mayLandReply{Text: mayLandDay}, nil
	}
	card, revert := strings.CutSuffix(args.Card, revertSuffix)
	p, ok := a.store.card(ws, card)
	if text := a.refusesEarly(ctx, ws, p, args, revert); text != "" {
		return mayLandReply{Text: text}, nil
	}
	if ok && p.Part != nil {
		return mayLandReply{Text: errPartHistory.Error() + ". Nothing was committed. End your turn."}, nil
	}
	reply := mayLandReply{OK: true}
	var returned *Request
	var marks []RiskMark
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		text, over := landRefusal(b, *c, args, revert)
		if over {
			return errNoChange
		}
		if text == "" {
			text = a.store.acceptRefusal(ws, *c, b, args.Into)
		}
		var risk riskAnswer
		if text == "" {
			risk = landingRisk(b, c, args, a.now())
			text = risk.Text
		}
		reply = mayLandReply{OK: text == "", Text: text}
		let := c.letLand(args.Last && reply.OK, a.now())
		if risk.ToUser {
			r := a.returnToUser(ws, c, b, "", a.now(), put)
			returned, marks = &r, risk.Marks
			return nil
		}
		if !risk.Changed && !let {
			return errNoChange
		}
		return nil
	})
	if errors.Is(err, errNoChange) {
		return reply, nil
	}
	if err != nil {
		return nil, err
	}
	if returned != nil {
		if err := a.tellReturned(ctx, ws, c, *returned, returnedText(marks)); err != nil {
			fmt.Fprintf(os.Stderr, "factory: card #%s goes back to the user: %v\n", cardNo(c), err)
		}
	}
	return reply, nil
}

func (a *app) notItsSession(ctx context.Context, ws string, args mayLandArgs) string {
	_, _, err := a.exec.RunFor(ctx, ws, args.Session)
	switch {
	case a.exec.Works(args.Session, args.Card):
		return ""
	case err != nil:
		fmt.Fprintf(os.Stderr, "factory: find the run of session %s that lands: %v\n", args.Session, err)
		return mayLandNoRun
	}
	return mayLandOther
}

func landingMarks(b Board, c *Card, args mayLandArgs, now time.Time) []RiskMark {
	if args.Unread {
		return holdOf(b, *c).Marks
	}
	marks := withConditions(b.Risk, riskMarks(b.Risk, args.Files), c.Conditions)
	if len(marks) == 0 {
		return nil
	}
	risk := CardRisk{Rules: rulesHash(b.Risk), Marks: riskMarks(b.Risk, args.Files), At: now}
	if c.Risk != nil {
		risk.Tip = c.Risk.Tip
	}
	c.Risk = &risk
	return marks
}

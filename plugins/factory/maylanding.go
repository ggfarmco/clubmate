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
	mayLandNotPassed = "Card #%s has not passed its final gate, or the user took the approval back. Nothing was committed. Do not call git_land again: end your turn."
	mayLandDone      = "Card #%s is closed already. Nothing was committed. A change after that needs a new card: end your turn."
	mayLandLabel     = "Card #%s now changes something that only the user may approve (%s). Nothing was committed and the user decides. Do not call git_land again: end your turn."
	mayLandUnread    = "Clubmate could not read which files card #%s changes, so nothing was committed. Call git_land again in this turn."
	mayLandToUser    = "Clubmate still can not read which files card #%s changes. Nothing was committed and the user decides. Do not call git_land again: end your turn."
	mayLandPlace     = "Part #%s lands only in %s, the branch of its card. Nothing was committed. Call git_land again into that branch."
	mayLandStopped   = "Card #%s does not build its parts now: the user stopped or moved it. Nothing was committed. Do not call git_land again: end your turn."
	mayLandUnsized   = "Clubmate could not count the code lines of part #%s, so nothing was committed. Call git_land again in this turn; if it says this again, end your turn and say so."
	mayLandOver      = "Part #%s has %s lines of code now, %s over the limit of %s. Nothing was committed. Say why it is larger with factory_thread_post {card: \"%s\", text: \"<the reason>\", over: true}, then call git_land again in this turn."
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
}

type mayLandReply struct {
	OK   bool   `json:"ok"`
	Text string `json:"text,omitempty"`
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
	if text := a.notItsSession(ctx, ws, args); text != "" {
		return mayLandReply{Text: fmt.Sprintf(text, cardNo(p))}, nil
	}
	if ok && p.Part != nil && !revert {
		return a.mayLandPart(ctx, ws, p, args.Into)
	}
	reply := mayLandReply{OK: true}
	var returned *Request
	var marks []RiskMark
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		no := func(format string, more ...any) error {
			reply = mayLandReply{Text: fmt.Sprintf(format, append([]any{cardNo(*c)}, more...)...)}
			return errNoChange
		}
		toUser := func() {
			r := a.returnToUser(ws, c, b, "", a.now(), put)
			returned = &r
		}
		switch {
		case args.Into != "" && args.Into == c.Branch:
			return errNoChange
		case args.Into != "" && startBase(*c, b) != "" && args.Into != landsIn(*c, b):
			return no(mayLandElsewhere, landsIn(*c, b), landsIn(*c, b))
		case revert && (c.Landing == nil || !c.Landing.Reverted):
			return no(mayLandRevert)
		case revert && c.PR != nil && c.PR.State == prMerged:
			return no(mayLandPR)
		case revert:
			return errNoChange
		case c.State == stateDone || c.State == stateWontDo:
			return no(mayLandDone)
		case len(c.holding(b)) > 0:
			return no(mayLandWaits, numbersOf(c.holding(b)))
		case !approved(b, *c):
			return no(mayLandNotPassed)
		case c.Landing.Ends == endsPR:
			return no(mayLandPR)
		case c.Landing.ByUser || len(b.Risk) == 0:
			return errNoChange
		}
		marks = landingMarks(b, c, args, a.now())
		switch {
		case len(marks) > 0:
			_ = no(mayLandLabel, markWords(marks))
			toUser()
			return nil
		case args.Unread && !unreadAgain(c.Landing, a.now()):
			_ = no(mayLandUnread)
			return noteUnread(c.Landing, a.now())
		case args.Unread:
			_ = no(mayLandToUser)
			toUser()
			return nil
		case c.Landing.UnreadAt.IsZero():
			return errNoChange
		}
		c.Landing.UnreadAt = time.Time{}
		return nil
	})
	if errors.Is(err, errNoChange) {
		return reply, nil
	}
	if gone, ok := errors.AsType[engineElsewhere](err); ok {
		return mayLandReply{Text: gone.toAgent().Error()}, nil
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

func (a *app) mayLandPart(ctx context.Context, ws string, part Card, into string) (mayLandReply, error) {
	no := func(format string, more ...any) (mayLandReply, error) {
		return mayLandReply{Text: fmt.Sprintf(format, more...)}, nil
	}
	b, ok := a.store.board(ws, part.Board)
	parent, found := a.parentOf(ws, part)
	switch {
	case !ok || !found:
		return mayLandReply{}, errBoardNotFound
	case into != "" && into == part.Branch:
		return mayLandReply{OK: true}, nil
	case partClosed(part):
		return no(mayLandDone, cardNo(part))
	case parent.State != stateParts:
		return no(mayLandStopped, cardNo(parent))
	case len(part.holding(b)) > 0:
		return no(mayLandWaits, cardNo(part), numbersOf(part.holding(b)))
	case !approved(b, part):
		return no(mayLandNotPassed, cardNo(part))
	case into != parent.Branch:
		return no(mayLandPlace, cardNo(part), parent.Branch)
	}
	size, err := a.sizeToLand(ctx, ws, part)
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "factory: measure part %s before it lands: %v\n", cardNo(part), err)
		return no(mayLandUnsized, cardNo(part))
	case size.Lines > maxPartLines && size.Over == "":
		return no(mayLandOver, cardNo(part), thousands(size.Lines), thousands(size.Lines-maxPartLines), thousands(maxPartLines), part.ID)
	}
	return mayLandReply{OK: true}, nil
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

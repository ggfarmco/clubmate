package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	mayLandNotPassed = "Card #%d has not passed its final gate, or the user took the approval back. Nothing was committed. Do not call git_land again: end your turn."
	mayLandDone      = "Card #%d is closed already. Nothing was committed. A change after that needs a new card: end your turn."
	mayLandLabel     = "Card #%d now changes something that only the user may approve (%s). Nothing was committed and the user decides. Do not call git_land again: end your turn."
	mayLandUnread    = "Clubmate could not read which files card #%d changes, so nothing was committed. Call git_land again in this turn."
	mayLandToUser    = "Clubmate still can not read which files card #%d changes. Nothing was committed and the user decides. Do not call git_land again: end your turn."
	mayLandPR        = "Card #%d ends with a pull request, so nothing was committed to the base. Do not call git_land again: call factory_pr_open."
	mayLandRevert    = "The user did not ask to revert card #%d. Nothing was committed. End your turn."
)

var errAgentsOnly = errors.New("only the agents plugin asks if a card may land")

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
	card, revert := strings.CutSuffix(args.Card, revertSuffix)
	reply := mayLandReply{OK: true}
	var returned *Request
	var marks []RiskMark
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		no := func(format string, more ...any) error {
			reply = mayLandReply{Text: fmt.Sprintf(format, append([]any{c.Number}, more...)...)}
			return errNoChange
		}
		toUser := func() {
			r := a.returnToUser(ws, c, b, "", a.now(), put)
			returned = &r
		}
		switch {
		case args.Into != "" && args.Into == c.Branch:
			return errNoChange
		case revert && (c.Landing == nil || !c.Landing.Reverted):
			return no(mayLandRevert)
		case revert && c.PR != nil && c.PR.State == prMerged:
			return no(mayLandPR)
		case revert:
			return errNoChange
		case c.State == stateDone || c.State == stateWontDo:
			return no(mayLandDone)
		case !onFinal(b, *c) || c.Landing == nil || !c.Landing.Go:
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
			fmt.Fprintf(os.Stderr, "factory: card #%d goes back to the user: %v\n", c.Number, err)
		}
	}
	return reply, nil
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

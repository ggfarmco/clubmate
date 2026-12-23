package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/plural"
)

const (
	reviewLead         = "Review: "
	reviewModeSendBack = "sendBack"
	reviewModePost     = "post"

	viaEditorNvim     = "editor-nvim"
	reviewOpenTimeout = 8 * time.Second
)

var (
	errUserOnlyReview = errors.New("only the user reviews a card")
	errNoWorktree     = errors.New("No worktree on this Mac")
	errReviewMode     = fmt.Errorf("invalid_params: mode must be %s or %s", reviewModeSendBack, reviewModePost)
	errReviewNoStep   = errors.New("invalid_params: sendBack needs step")
	errReviewNoText   = errors.New("invalid_params: comments need at least one comment with a file and a text")
	errReviewLong     = fmt.Errorf("invalid_params: the comments are longer than %d characters", maxText)
)

type reviewOpenArgs struct {
	Card    string `json:"card"`
	Request string `json:"request,omitempty"`
}

type reviewSendReply struct {
	Entry Entry `json:"entry"`
	Moved bool  `json:"moved"`
}

type diffviewArgs struct {
	Cwd  string               `json:"cwd"`
	Base string               `json:"base"`
	Card editorapi.ReviewCard `json:"card"`
}

func reviewCaller(cmd pluginsdk.CommandRun) bool {
	return isUser(cmd) || cmd.Via == viaEditorNvim && cmd.Caller == "" && !cmd.Agent
}

func reviewOpenCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args reviewOpenArgs) (any, error) {
	if !isRelayedUser(cmd, args.Request) {
		return nil, errUserOnlyReview
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	tree, ok := a.reviewTree(c.ID)
	if !ok {
		return nil, errNoWorktree
	}
	if _, err := os.Stat(tree); err != nil {
		return nil, errNoWorktree
	}
	card, err := a.reviewCard(ctx, ws, b, c)
	if err != nil {
		return nil, err
	}
	call := diffviewArgs{Cwd: tree, Base: diffBase(b, c), Card: card}
	callCtx, cancel := context.WithTimeout(ctx, reviewOpenTimeout)
	defer cancel()
	if err := a.host.RunCommand(callCtx, cmdid.EditorNvimDiffview, ws, call, nil); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func reviewCardCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardArgs) (any, error) {
	if !reviewCaller(cmd) {
		return nil, errUserOnlyReview
	}
	c, ok := a.store.card(cmd.WorkspaceID, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	b, ok := a.store.board(cmd.WorkspaceID, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	return a.reviewCard(ctx, cmd.WorkspaceID, b, c)
}

func (a *app) reviewCard(ctx context.Context, ws string, b Board, c Card) (editorapi.ReviewCard, error) {
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return editorapi.ReviewCard{}, err
	}
	_, atGate := a.userGate(ws, c)
	places := a.returnsOf(ws, b, c, c.Step, atGate)
	s, _ := stepOf(b, c.Step)
	return editorapi.ReviewCard{
		ID: c.ID, Board: liveBoard(c.Board), Number: c.Number, Step: c.Step, StepTitle: titleOf(s),
		BackSteps: lists.NonNil(places.Main), Earlier: places.Earlier,
	}, nil
}

func reviewSendCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args factoryapi.SendReviewArgs) (any, error) {
	if !reviewCaller(cmd) {
		return nil, errUserOnlyReview
	}
	text, err := checkReview(args)
	if err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	if args.Mode == reviewModePost {
		entry, err := a.quietPost(ctx, ws, c, text)
		if err != nil {
			return nil, err
		}
		return reviewSendReply{Entry: entry}, nil
	}
	return a.reviewSendBack(ctx, ws, c, args, text)
}

func (a *app) reviewSendBack(ctx context.Context, ws string, c Card, args factoryapi.SendReviewArgs, text string) (any, error) {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if r, waits := a.waitingGate(ws, c); waits {
		if !isUserAddress(r.To) {
			return nil, errGateWaits
		}
		return a.reviewAtGate(ctx, ws, c, args, text)
	}
	why := fmt.Sprintf("%d %s", len(args.Comments), plural.Word(len(args.Comments), "review comment", "review comments"))
	var entries []Entry
	c, _, err := a.store.mutateGate(ctx, ws, c.ID, func(cur *Card, _ func(Request) Request) error {
		if err := stillAt(b, *cur, args.From); err != nil {
			return err
		}
		if _, waits := a.waitingGate(ws, *cur); waits {
			return errGateWaits
		}
		if !mayReturn(b, cur.Step, args.Step, false, nil) {
			return errNoReturn(cur.Step, args.Step)
		}
		entries = []Entry{{Kind: entryPost, By: userLocal, Step: cur.Step, Text: text}}
		for _, e := range returnCard(cur, b, args.Step, userLocal) {
			e.Why = why
			entries = append(entries, e)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	stored, err := a.finish(ctx, ws, c, entries)
	if err != nil {
		return nil, err
	}
	return reviewReply(stored), nil
}

func stillAt(b Board, c Card, from string) error {
	if from == "" || from == c.Step {
		return nil
	}
	s, _ := stepOf(b, c.Step)
	return fmt.Errorf("#%d moved to %s. Choose the step again.", c.Number, cmp.Or(titleOf(s), c.Step))
}

func (a *app) reviewAtGate(ctx context.Context, ws string, c Card, args factoryapi.SendReviewArgs, text string) (any, error) {
	b, _ := a.store.board(ws, c.Board)
	pick := func(cur Card) (Request, error) {
		if err := stillAt(b, cur, args.From); err != nil {
			return Request{}, err
		}
		if r, ok := a.waitingGate(ws, cur); ok && isUserAddress(r.To) {
			return r, nil
		}
		return Request{}, errNoOpenGate
	}
	verdict := func(Request) Verdict {
		return Verdict{Kind: verdictSendBack, To: args.Step, Notes: text, By: userLocal, At: a.now()}
	}
	reply, err := a.settle(ctx, ws, c.ID, pick, verdict)
	if err != nil {
		return nil, err
	}
	return reviewReply(reply.Entries), nil
}

func reviewReply(stored []Entry) reviewSendReply {
	reply := reviewSendReply{Moved: slices.ContainsFunc(stored, func(e Entry) bool { return e.Kind == entryMove })}
	if len(stored) > 0 {
		reply.Entry = stored[0]
	}
	return reply
}

func checkReview(args factoryapi.SendReviewArgs) (string, error) {
	switch {
	case args.Mode != reviewModeSendBack && args.Mode != reviewModePost:
		return "", errReviewMode
	case args.Mode == reviewModeSendBack && args.Step == "":
		return "", errReviewNoStep
	case len(args.Comments) == 0:
		return "", errReviewNoText
	}
	var lines []string
	for _, c := range args.Comments {
		if strings.TrimSpace(c.File) == "" || strings.TrimSpace(c.Text) == "" {
			return "", errReviewNoText
		}
		where := c.File
		if c.Line > 0 {
			where = fmt.Sprintf("%s:%d", c.File, c.Line)
		}
		lines = append(lines, "- "+where+": "+strings.TrimSpace(c.Text))
	}
	n := len(args.Comments)
	text := fmt.Sprintf(reviewLead+"%d %s\n%s", n, plural.Word(n, "comment", "comments"), strings.Join(lines, "\n"))
	if len([]rune(text)) > maxText {
		return "", errReviewLong
	}
	return text, nil
}

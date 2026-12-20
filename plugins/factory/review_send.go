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
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/plural"
)

const (
	reviewModeSendBack = "sendBack"
	reviewModePost     = "post"

	viaEditorNvim     = "editor-nvim"
	reviewBaseDefault = "main"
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
	Card string `json:"card"`
}

type reviewComment struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type reviewSendArgs struct {
	Card     string          `json:"card"`
	Mode     string          `json:"mode"`
	Step     string          `json:"step"`
	Comments []reviewComment `json:"comments"`
}

type reviewSendReply struct {
	Entry Entry `json:"entry"`
	Moved bool  `json:"moved"`
}

type reviewStep struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type reviewCardRef struct {
	ID        string       `json:"id"`
	Board     string       `json:"board"`
	BackSteps []reviewStep `json:"backSteps"`
}

type diffviewArgs struct {
	Cwd  string        `json:"cwd"`
	Base string        `json:"base"`
	Card reviewCardRef `json:"card"`
}

func reviewCaller(cmd pluginsdk.CommandRun) bool {
	return isUser(cmd) || cmd.Via == viaEditorNvim && cmd.Caller == "" && !cmd.Agent
}

func reviewOpenCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args reviewOpenArgs) (any, error) {
	if !isUser(cmd) {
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
	call := diffviewArgs{
		Cwd:  tree,
		Base: cmp.Or(b.Base, reviewBaseDefault),
		Card: reviewCardRef{ID: c.ID, Board: c.Board, BackSteps: backSteps(b, c.Step)},
	}
	callCtx, cancel := context.WithTimeout(ctx, reviewOpenTimeout)
	defer cancel()
	if err := a.host.RunCommand(callCtx, cmdid.EditorNvimDiffview, ws, call, nil); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func backSteps(b Board, from string) []reviewStep {
	order := routeOrder(b)
	var steps []Step
	for _, m := range b.Moves {
		if s, ok := stepOf(b, m.To); ok && m.From == from && m.Back {
			steps = append(steps, s)
		}
	}
	slices.SortStableFunc(steps, func(x, y Step) int {
		if x.Code != y.Code {
			if x.Code {
				return -1
			}
			return 1
		}
		return cmp.Compare(slices.Index(order, y.ID), slices.Index(order, x.ID))
	})
	out := make([]reviewStep, len(steps))
	for i, s := range steps {
		out[i] = reviewStep{ID: s.ID, Title: s.Title}
	}
	return out
}

func reviewSendCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args reviewSendArgs) (any, error) {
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
		stored, err := a.record(ctx, ws, c, []Entry{{Kind: entryPost, By: userLocal, Step: c.Step, Text: text}})
		if err != nil {
			return nil, err
		}
		return reviewSendReply{Entry: stored[0]}, nil
	}
	return a.reviewSendBack(ctx, ws, c, args, text)
}

func (a *app) reviewSendBack(ctx context.Context, ws string, c Card, args reviewSendArgs, text string) (any, error) {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if m, ok := allowed(b, c.Step, args.Step); !ok || !m.Back {
		return nil, fmt.Errorf("the board has no back move %s → %s", c.Step, args.Step)
	}
	if r, waits := a.waitingGate(ws, c); waits {
		if !isUserAddress(r.To) {
			return nil, errGateWaits
		}
		return a.reviewAtGate(ctx, ws, c, args, text)
	}
	why := fmt.Sprintf("%d %s", len(args.Comments), plural.Word(len(args.Comments), "review comment", "review comments"))
	_, stored, err := a.advanceWith(ctx, ws, c.ID, args.Step, userLocal, why, func(cur *Card) ([]Entry, error) {
		return []Entry{{Kind: entryPost, By: userLocal, Step: cur.Step, Text: text}}, nil
	})
	if err != nil {
		return nil, err
	}
	return reviewReply(stored), nil
}

func (a *app) reviewAtGate(ctx context.Context, ws string, c Card, args reviewSendArgs, text string) (any, error) {
	pick := func(cur Card) (Request, error) {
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

func checkReview(args reviewSendArgs) (string, error) {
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
	text := fmt.Sprintf("Review: %d %s\n%s", n, plural.Word(n, "comment", "comments"), strings.Join(lines, "\n"))
	if len([]rune(text)) > maxText {
		return "", errReviewLong
	}
	return text, nil
}

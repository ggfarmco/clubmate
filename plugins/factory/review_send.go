package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/plural"
)

const (
	reviewLead         = "Review: "
	reviewModeSendBack = "sendBack"
	reviewModePost     = "post"

	viaEditors        = "editors"
	reviewOpenTimeout = 25 * time.Second
)

var (
	errUserOnlyReview = errors.New("only the user reviews a card")
	errNoWorktree     = errors.New("No worktree on this Mac")
	errNoView         = errors.New("invalid_params: view must be a landed part of the card or assembly")
	errNothingAfter   = errors.New("Nothing was written after the parts")
	errReviewMode     = fmt.Errorf("invalid_params: mode must be %s or %s", reviewModeSendBack, reviewModePost)
	errReviewNoStep   = errors.New("invalid_params: sendBack needs step")
	errReviewNoText   = errors.New("invalid_params: comments need at least one comment with a file and a text")
	errReviewLong     = fmt.Errorf("invalid_params: the comments are longer than %d characters", maxText)
)

type reviewOpenArgs struct {
	Card    string `json:"card"`
	View    string `json:"view,omitempty"`
	Request string `json:"request,omitempty"`
	From    string `json:"from,omitempty"`
	File    string `json:"file,omitempty"`
}

type reviewSendReply struct {
	Entry Entry `json:"entry"`
	Moved bool  `json:"moved"`
}

func reviewCaller(cmd pluginsdk.CommandRun) bool {
	return isUser(cmd) || cmd.Via == viaEditors && cmd.Caller == "" && !cmd.Agent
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
	tree, parent, own, ok := a.reviewPlace(ws, c)
	if !ok {
		return nil, errNoWorktree
	}
	view := cmp.Or(args.View, own)
	call := editorapi.DiffviewArgs{Cwd: tree, Base: diffBase(b, parent), From: cmp.Or(editorcall.From(cmd), args.From)}
	if view != "" {
		if err := a.aimAt(ctx, ws, b, parent, view, &call); err != nil {
			return nil, err
		}
	}
	if _, ok := a.changedFile(ctx, b, c, args.File); ok && view == "" {
		call.File = args.File
	}
	card, err := a.reviewCard(ctx, ws, b, parent)
	if err != nil {
		return nil, err
	}
	call.Card = &card
	callCtx, cancel := context.WithTimeout(ctx, reviewOpenTimeout)
	defer cancel()
	if err := a.host.RunCommand(callCtx, cmdid.EditorsDiffview, ws, call, nil); err != nil {
		return nil, editorcall.Plain(err)
	}
	return struct{}{}, nil
}

func (a *app) aimAt(ctx context.Context, ws string, b Board, c Card, view string, call *editorapi.DiffviewArgs) error {
	landed := landedParts(a.store.partsOf(ws, c.ID), nil)
	if len(landed) == 0 || view != viewAssembly && !slices.ContainsFunc(landed, func(p Card) bool { return p.ID == view }) {
		return errNoView
	}
	bases, landed, err := a.basesOf(ctx, b, c, landed)
	if err != nil {
		return err
	}
	if view == viewAssembly && !assembled(c.Split, bases) {
		return errNothingAfter
	}
	views := reviewViews(landed, true, nil)
	at := slices.IndexFunc(views, func(v reviewView) bool { return v.ID == view })
	call.Base = ""
	call.Rev, call.Head = views[at].sides(bases)
	call.Scope = scopeOf(c, landed, at-1, landsIn(c, b), bases.FromBase)
	return nil
}

func reviewCardCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args editorapi.ReviewCardArgs) (any, error) {
	if !reviewCaller(cmd) {
		return nil, errUserOnlyReview
	}
	c, ok := a.store.card(cmd.WorkspaceID, args.Card)
	if !ok && args.Send != "" {
		return editorapi.ReviewCard{ID: args.Card}, nil
	}
	if !ok {
		return nil, errCardNotFound
	}
	b, ok := a.store.board(cmd.WorkspaceID, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	out, err := a.reviewCard(ctx, cmd.WorkspaceID, b, c)
	if err != nil {
		return nil, err
	}
	out.Sent = args.Send != "" && a.sendKnown(cmd.WorkspaceID, c.ID, args.Send)
	return out, nil
}

func (a *app) sendKnown(ws, card, key string) bool {
	entries := a.tl.list(ws, card, 0, a.tl.count(ws, card))
	return slices.ContainsFunc(entries, func(e Entry) bool { return e.Send == key })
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
		BackSteps: lists.NonNil(places.Main), Earlier: places.Earlier, Views: a.namedViews(ws, c),
	}, nil
}

func (a *app) namedViews(ws string, c Card) []editorapi.ReviewView {
	_, rd := a.reviewViewsOf(ws, c)
	var out []editorapi.ReviewView
	for _, v := range reviewViews(landedParts(a.store.partsOf(ws, c.ID), rd.bases.Order), true, nil) {
		out = append(out, editorapi.ReviewView{ID: v.ID, Name: v.Name, Commit: v.Commit})
	}
	return out
}

func reviewSendCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args factoryapi.SendReviewArgs) (any, error) {
	if !reviewCaller(cmd) {
		return nil, errUserOnlyReview
	}
	if err := checkReview(args); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	text, err := reviewText(args.Comments, a.namedViews(ws, c))
	if err != nil {
		return nil, err
	}
	if args.Mode == reviewModePost {
		entry, err := a.quietPost(ctx, ws, c, Entry{Text: text, Send: args.Key})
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
	if r, waits := a.store.waitingGate(ws, c); waits {
		if !isHuman(r.To) {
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
		if _, waits := a.store.waitingGate(ws, *cur); waits {
			return errGateWaits
		}
		if !mayReturn(b, cur.Step, args.Step, false, nil) {
			return errNoReturn(cur.Step, args.Step)
		}
		if err := mayEnter(ctx, b, args.Step); err != nil {
			return err
		}
		entries = []Entry{{Kind: entryPost, By: actorOf(ctx), Step: cur.Step, Text: text, Send: args.Key}}
		for _, e := range returnCard(cur, b, args.Step, actorOf(ctx)) {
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
		if r, ok := a.store.waitingGate(ws, cur); ok && isHuman(r.To) {
			return r, a.mayAnswer(ctx, ws, b, r)
		}
		return Request{}, errNoOpenGate
	}
	verdict := func(Request) Verdict {
		return Verdict{Kind: verdictSendBack, To: args.Step, Notes: text, By: actorOf(ctx), At: a.now(), Send: args.Key}
	}
	reply, err := a.settle(ctx, ws, c.ID, "", pick, verdict)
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

func checkReview(args factoryapi.SendReviewArgs) error {
	switch {
	case args.Mode != reviewModeSendBack && args.Mode != reviewModePost:
		return errReviewMode
	case args.Mode == reviewModeSendBack && args.Step == "":
		return errReviewNoStep
	case len(args.Comments) == 0:
		return errReviewNoText
	case slices.ContainsFunc(args.Comments, func(c factoryapi.ReviewComment) bool {
		return strings.TrimSpace(c.File) == "" || strings.TrimSpace(c.Text) == ""
	}):
		return errReviewNoText
	}
	return nil
}

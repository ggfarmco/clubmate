package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	formReview      = "review"
	reviewReadGap   = time.Second
	reviewRetryGap  = 5 * time.Second
	progressTimeout = 10 * time.Second
	progressAtOnce  = 2
)

var codeKinds = []string{execDiff, execQuiet, execAsks, execFailed, execEnded}

type reviewReads struct {
	jobs coalesce.Keyed
	mu   sync.Mutex
	got  map[string]reviewRead
}

type reviewRead struct {
	ws     string
	card   string
	key    string
	tree   string
	stale  bool
	marks  int
	failed bool
	at     time.Time
	bases  ReviewBases
	counts map[string]viewCount
}

func newReviewReads() *reviewReads {
	return &reviewReads{got: map[string]reviewRead{}}
}

func (a *app) reviewPlace(ws string, c Card) (tree string, parent Card, view string, ok bool) {
	parent = c
	if c.Part != nil && len(landedParts([]Card{c}, nil)) > 0 {
		if parent, ok = a.parentOf(ws, c); !ok {
			return "", Card{}, "", false
		}
		view = c.ID
	}
	if a.reviewTree == nil {
		return "", Card{}, "", false
	}
	if tree, ok = a.reviewTree(parent.ID); !ok {
		return "", Card{}, "", false
	}
	_, err := os.Stat(tree)
	return tree, parent, view, err == nil
}

func (a *app) reviewable(ws string, c Card) bool {
	_, _, _, ok := a.reviewPlace(ws, c)
	return ok
}

func (a *app) reviewViewsOf(ws string, c Card) ([]reviewView, reviewRead) {
	a.reviews.mu.Lock()
	rd := a.reviews.got[ws+"/"+c.ID]
	a.reviews.mu.Unlock()
	landed := landedParts(a.store.partsOf(ws, c.ID), rd.bases.Order)
	after := rd.key == landedKey(landed, c.Split) && assembled(c.Split, rd.bases)
	return reviewViews(landed, after, rd.counts), rd
}

func (a *app) reviewListOf(ws string, c Card) *agentsapi.ReviewList {
	if a.reviews == nil || c.Part != nil || c.Split == nil || !a.reviewable(ws, c) {
		return nil
	}
	views, rd := a.reviewViewsOf(ws, c)
	if len(views) == 0 {
		return nil
	}
	if rd.stale || rd.failed && time.Since(rd.at) > reviewRetryGap || rd.key != landedKey(landedParts(a.store.partsOf(ws, c.ID), nil), c.Split) {
		a.readReviews(ws, c.ID)
	}
	return reviewList(views, rd.bases.Outside)
}

func (a *app) readReviews(ws, card string) {
	if a.pl == nil || a.reviews == nil || a.pl.bg.Err() != nil {
		return
	}
	a.reviews.jobs.Go(ws+"/"+card, func() { a.readReviewsOnce(a.pl.bg, ws, card) })
}

func (a *app) readReviewsOnce(ctx context.Context, ws, card string) {
	c, ok := a.store.card(ws, card)
	if !ok {
		return
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return
	}
	tree, _, _, ok := a.reviewPlace(ws, c)
	landed := landedParts(a.store.partsOf(ws, c.ID), nil)
	if !ok || c.Part != nil || len(landed) == 0 {
		return
	}
	id := ws + "/" + card
	a.reviews.mu.Lock()
	rd := a.reviews.got[id]
	a.reviews.mu.Unlock()
	select {
	case <-ctx.Done():
		return
	case <-time.After(readPause(rd.at, time.Now())):
	}
	next := reviewRead{ws: ws, card: card, marks: rd.marks, key: landedKey(landed, c.Split), tree: gitrepo.Canonical(tree), at: time.Now(), counts: map[string]viewCount{}}
	bases, ordered, err := a.basesOf(ctx, b, c, landed)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: read the parts of card %s: %v\n", card, err)
		next.failed = true
		bases, ordered = rd.bases, landedParts(landed, rd.bases.Order)
	}
	next.bases = bases
	views := reviewViews(ordered, assembled(c.Split, next.bases), nil)
	for _, v := range views {
		n := rd.counts[v.ID]
		if err != nil && !n.Known {
			n.Failed = true
		}
		next.counts[v.ID] = n
	}
	a.storeReviews(ctx, ws, c, next)
	if err != nil {
		return
	}
	for chunk := range slices.Chunk(views, progressAtOnce) {
		counts := a.countViews(ctx, ws, tree, chunk, bases)
		next.counts = maps.Clone(next.counts)
		for i, v := range chunk {
			next.failed = next.failed || counts[i].Failed
			if counts[i].Failed && next.counts[v.ID].Known {
				continue
			}
			next.counts[v.ID] = counts[i]
		}
		a.storeReviews(ctx, ws, c, next)
	}
}

func (a *app) basesOf(ctx context.Context, b Board, c Card, landed []Card) (ReviewBases, []Card, error) {
	bases, err := a.exec.ReviewBases(ctx, c.ID, diffBase(b, c), landedCommits(landed))
	if err != nil {
		return ReviewBases{}, nil, err
	}
	return bases, landedParts(landed, bases.Order), nil
}

func (a *app) countViews(ctx context.Context, ws, tree string, views []reviewView, bases ReviewBases) []viewCount {
	args := editorapi.ProgressArgs{}
	for _, v := range views {
		rev, head := v.sides(bases)
		args.Items = append(args.Items, editorapi.ProgressItem{Cwd: tree, Rev: rev, Head: head, Scope: v.ID})
	}
	ctx, cancel := context.WithTimeout(ctx, progressTimeout)
	defer cancel()
	var reply editorapi.ProgressReply
	err := a.host.RunCommand(ctx, cmdid.EditorsReviewProgress, ws, args, &reply)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: count reviewed files in %s: %v\n", ws, err)
	}
	out := make([]viewCount, len(views))
	for i := range out {
		if err != nil || i >= len(reply.Items) || reply.Items[i].Error != "" {
			out[i].Failed = true
			continue
		}
		n := reply.Items[i]
		out[i] = viewCount{Known: true, Total: n.Total, Reviewed: n.Reviewed, Tests: n.Tests, Generated: n.Generated}
	}
	return out
}

func (a *app) storeReviews(ctx context.Context, ws string, c Card, next reviewRead) {
	id := ws + "/" + c.ID
	list := func() *agentsapi.ReviewList {
		views, rd := a.reviewViewsOf(ws, c)
		return reviewList(views, rd.bases.Outside)
	}
	before := list()
	a.reviews.mu.Lock()
	marks := a.reviews.got[id].marks
	next.stale, next.marks = marks != next.marks, marks
	a.reviews.got[id] = next
	a.reviews.mu.Unlock()
	if reflect.DeepEqual(before, list()) {
		return
	}
	a.touch(ws, c.ID, c.Board)
	if _, waits := a.waitingGate(ws, c); waits {
		a.pl.mu.Lock()
		delete(a.pl.sent, sentKey{what: sentNeeds, workspace: ws})
		a.pl.mu.Unlock()
		a.sendNeeds(ctx, ws)
	}
}

func (a *app) noteReview(ev pluginsdk.Event) {
	var r editorapi.Review
	if ev.Source != pluginSource+viaEditors || json.Unmarshal(ev.Payload, &r) != nil || r.Worktree == "" {
		return
	}
	a.renewReviews(func(rd reviewRead) bool { return rd.tree == r.Worktree })
}

func (a *app) renewReviews(changed func(reviewRead) bool) {
	if a.reviews == nil {
		return
	}
	a.reviews.mu.Lock()
	var hit []reviewRead
	for id, rd := range a.reviews.got {
		if changed(rd) {
			rd.stale, rd.marks = true, rd.marks+1
			a.reviews.got[id] = rd
			hit = append(hit, rd)
		}
	}
	a.reviews.mu.Unlock()
	for _, rd := range hit {
		if c, ok := a.store.card(rd.ws, rd.card); ok && a.showsReviews(rd.ws, c) {
			a.readReviews(rd.ws, rd.card)
		}
	}
}

func (a *app) showsReviews(ws string, c Card) bool {
	if _, waits := a.waitingGate(ws, c); waits {
		return true
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	for _, s := range a.ui.pages(ws).seats {
		for _, f := range s.forms {
			if f.Kind == formReview && f.About == c.ID {
				return true
			}
		}
	}
	return false
}

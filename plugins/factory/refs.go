package main

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

const refsDelay = 200 * time.Millisecond

type refsFeed struct {
	due  *dueWorkspaces
	mu   sync.Mutex
	sent map[string]uint64
}

func (f *refsFeed) mark(workspaces ...string) {
	if f != nil {
		f.due.ask(workspaces...)
	}
}

func (f *refsFeed) differs(ws string, sum uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	old, ok := f.sent[ws]
	f.sent[ws] = sum
	return !ok || old != sum
}

func (f *refsFeed) forget(ws string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sent, ws)
}

func (a *app) startRefs() {
	a.refs = &refsFeed{due: newDueWorkspaces(refsDelay), sent: map[string]uint64{}}
	a.store.watch(func(ws, _, _ string) { a.refs.mark(ws) })
	a.pl.wg.Go(func() {
		a.refs.due.run(a.pl.bg, func(due []string, _ bool) {
			for _, ws := range due {
				a.sendRefs(a.pl.bg, ws)
			}
		})
	})
}

func (a *app) sendRefs(ctx context.Context, ws string) {
	raw, err := json.Marshal(a.buildRefs(ws, a.spaceNames(ctx, ws)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: card references of %s: %v\n", ws, err)
		return
	}
	h := fnv.New64a()
	_, _ = h.Write(raw)
	if !a.refs.differs(ws, h.Sum64()) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	if _, err := a.pub.Publish(ctx, factoryapi.TopicRefsChanged, factoryapi.RefsChanged{Workspace: ws}); err != nil {
		a.refs.forget(ws)
		fmt.Fprintf(os.Stderr, "factory: publish %s: %v\n", factoryapi.TopicRefsChanged, err)
	}
}

func refsCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := a.loadPins(ctx); err != nil {
		return nil, err
	}
	return a.buildRefs(cmd.WorkspaceID, a.spaceNames(ctx, cmd.WorkspaceID)), nil
}

func (a *app) spaceNames(ctx context.Context, ws string) map[string]string {
	if len(a.pins.list(func(p pin) bool { return p.Workspace != ws && p.Kind == placeWiki })) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, namesTimeout)
	defer cancel()
	var all []pluginsdk.Workspace
	if err := a.host.Call(ctx, "workspace.list", struct{}{}, &all); err != nil {
		fmt.Fprintf(os.Stderr, "factory: names of the workspaces: %v\n", err)
		return nil
	}
	names := make(map[string]string, len(all))
	for _, one := range all {
		names[one.ID] = one.Name
	}
	return names
}

func (a *app) buildRefs(ws string, names map[string]string) factoryapi.Refs {
	cards := a.store.cardsAll(ws, "")
	out := factoryapi.Refs{Cards: make([]factoryapi.CardRef, 0, len(cards)), Wiki: map[string][]factoryapi.CardRef{}, Tasks: map[string][]factoryapi.CardRef{}}
	for _, c := range cards {
		ref := a.cardRef(ws, c)
		out.Cards = append(out.Cards, ref)
		if c.Backlog != 0 {
			task := strconv.Itoa(c.Backlog)
			ref.Own = true
			out.Tasks[task] = append([]factoryapi.CardRef{ref}, out.Tasks[task]...)
		}
	}
	for _, p := range a.pins.list(func(p pin) bool { return p.Kind == placeWiki || p.Kind == placeTask && p.Workspace == ws }) {
		place := out.Wiki
		if p.Kind == placeTask {
			place = out.Tasks
		}
		place[p.Ref] = append(place[p.Ref], a.pinnedRef(ws, p.Card, p, names))
	}
	return out
}

func (a *app) cardRef(ws string, c Card) factoryapi.CardRef {
	state, icon := refState(c, a.store.log(ws, c.ID), a.now())
	b, _ := a.store.board(ws, liveBoard(c.Board))
	return factoryapi.CardRef{ID: c.ID, Board: liveBoard(c.Board), BoardTitle: b.Title, Number: c.Number, Title: c.Title, State: state, Icon: icon, Opens: true}
}

func (a *app) pinnedRef(ws, card string, p pin, names map[string]string) factoryapi.CardRef {
	ref := factoryapi.CardRef{ID: card, Number: p.Number, Title: p.Title, Icon: iconRefGone}
	c, ok := a.store.card(p.Workspace, card)
	if ok {
		ref = a.cardRef(p.Workspace, c)
	}
	ref.At = p.At
	switch {
	case p.Workspace != ws:
		name, open := names[p.Workspace]
		// The rights of this workspace say nothing about a board of another one.
		ref.Board, ref.BoardTitle = "", ""
		ref.Opens, ref.Icon, ref.Note = false, iconRefGone, refElsewhere(name, names != nil && !open)
	case !ok:
		ref.Note = refNoBoard
	}
	return ref
}

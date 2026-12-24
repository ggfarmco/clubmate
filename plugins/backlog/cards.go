package main

import (
	"context"
	"slices"
	"strconv"

	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

type cardView struct {
	factoryapi.CardRef
	Detail string `json:"detail,omitempty"`
}

func (b *backlog) cardsEvent(ctx context.Context, ev pluginsdk.Event) {
	b.cards.Event(ctx, ev, func(ws string, before, after *factoryapi.Refs) {
		b.publishCards(ctx, ws, before, after)
		if b.painter.Present(ws) {
			b.redraw(ctx, ws)
		}
	})
}

func (b *backlog) publishCards(ctx context.Context, ws string, before, after *factoryapi.Refs) {
	if before == nil || after == nil {
		return
	}
	differs := map[string]bool{}
	for task := range before.Tasks {
		differs[task] = !slices.Equal(before.Tasks[task], after.Tasks[task])
	}
	for task := range after.Tasks {
		differs[task] = !slices.Equal(before.Tasks[task], after.Tasks[task])
	}
	for task, changed := range differs {
		if id, err := strconv.Atoi(task); err == nil && changed {
			b.publishChange(ctx, ws, id, "cards")
		}
	}
}

func describe(desc string, tasks map[int]Task, refs *factoryapi.Refs) string {
	if desc == "" {
		return ""
	}
	targets := refs.Targets(desc, docrender.BareTask, func(id int) (string, bool) {
		t, ok := tasks[id]
		return t.Title, ok
	})
	return docrender.Render([]byte(desc), docrender.Options{Numbers: targets}).HTML
}

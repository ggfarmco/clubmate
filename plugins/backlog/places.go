package main

import (
	"context"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/wikiapi"
)

type wikiPage struct {
	wikiapi.Name
	Title string
}

func (b *backlog) wikiPages(workspaceID string) []wikiPage {
	return b.wiki.Get(b.h.Own("read the names of the wiki pages"), workspaceID, func(ctx context.Context) ([]wikiPage, error) {
		return b.readWiki(ctx, workspaceID)
	}, func(ctx context.Context) { b.redraw(ctx, workspaceID) })
}

func (b *backlog) readWiki(ctx context.Context, workspaceID string) ([]wikiPage, error) {
	var names contract.Names
	if err := b.h.RunCommand(ctx, cmdid.WikiNames, workspaceID, nil, &names); err != nil {
		return nil, err
	}
	var ids, titles []string
	for _, n := range names.Items {
		for _, local := range contract.LocalIDs([]string{n.Activity}, wikiapi.PluginID) {
			if id, ok := strings.CutPrefix(local, wikiapi.PageLocal); ok {
				ids, titles = append(ids, id), append(titles, n.Title)
			}
		}
	}
	pages := make([]wikiPage, 0, len(ids))
	for i, name := range wikiapi.Names(ids) {
		pages = append(pages, wikiPage{Name: name, Title: titles[i]})
	}
	return pages, nil
}

func (b *backlog) wikiEvent(ctx context.Context, ev pluginsdk.Event) {
	if ev.Topic != wikiapi.TopicChanged && ev.Topic != wikiapi.TopicReady {
		return
	}
	b.wiki.Stale(func(string) bool { return true })
	b.redrawAll(ctx)
}

func (t *Task) sessions() []string {
	ids := []string{t.ClaimedBy, t.LastClaimedBy, t.CreatedBy}
	if t.Discussion != nil {
		ids = append([]string{t.Discussion.Session}, ids...)
	}
	var out []string
	for _, id := range ids {
		if strings.HasPrefix(id, sessionPfx) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func pageItems(t *Task, pages []wikiPage) []sdui.Item {
	var items []sdui.Item
	for _, p := range pages {
		if project, _, _ := strings.Cut(p.ID, "/"); p.In(t.Title, t.Description, t.Note) {
			items = append(items, sdui.Item{ID: p.ID, Label: p.Title, Icon: "book.closed", Caption: "Wiki · " + project})
		}
	}
	return items
}

func sessionItems(t *Task, owners map[string]owner) []sdui.Item {
	var items []sdui.Item
	for _, id := range t.sessions() {
		o := owners[id]
		if o.label == "" || o.label == id {
			continue
		}
		item := sdui.Item{ID: id, Label: strings.TrimSuffix(o.label, closedSuffix), Icon: "sparkles", Caption: "Session"}
		switch {
		case o.stale:
			item.Caption += " · closed"
		case o.state != "":
			item.Caption += " · " + o.state
		}
		items = append(items, item)
	}
	return items
}

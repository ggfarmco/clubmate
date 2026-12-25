package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/wikiapi"
)

const (
	placesNode = "places"
	wikiPlace  = "wiki:"
)

type wikiPage struct {
	wikiapi.Name
	Title string
}

func (b *backlog) wikiPages(ctx context.Context, workspaceID string) []wikiPage {
	return b.wiki.Get(ctx, workspaceID, func(ctx context.Context) ([]wikiPage, error) {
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
	for _, id := range b.painter.PresentIDs() {
		b.redraw(ctx, id)
	}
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

func placeItems(t *Task, d detail) []sdui.Item {
	var items []sdui.Item
	for _, p := range d.pages {
		if project, _, _ := strings.Cut(p.ID, "/"); p.In(t.Title, t.Description, t.Note) {
			items = append(items, sdui.Item{ID: wikiPlace + p.ID, Label: p.Title, Icon: "book.closed", Caption: "Wiki · " + project})
		}
	}
	for _, id := range t.sessions() {
		o := d.owners[id]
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

func (b *backlog) openLinked(ctx context.Context, ev pluginsdk.UIEvent) error {
	if !ev.ByUser() {
		return errShowUser
	}
	var item string
	if err := json.Unmarshal(ev.Value, &item); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	if page, ok := strings.CutPrefix(item, wikiPlace); ok {
		return b.h.RunCommand(ctx, cmdid.WikiReveal, ev.WorkspaceID, map[string]string{"page": page}, nil)
	}
	return b.openOwner(ctx, ev.WorkspaceID, item)
}

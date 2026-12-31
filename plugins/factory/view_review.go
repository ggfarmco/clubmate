package main

import (
	"context"
	"slices"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionReviewPick = "reviewPick"

	labelChanges   = "Review changes"
	reviewKey      = "r"
	reviewSuffix   = "/review"
	reviewWholeRow = "whole"
)

type reviewShown struct {
	list *agentsapi.ReviewList
	at   int
}

func (a *app) reviewShown(ws, id string, c Card) (reviewShown, bool) {
	f := a.form(ws, id)
	if f.Kind != formReview || f.About != c.ID || a.editors.State().Review == nil {
		return reviewShown{}, false
	}
	list := a.reviewListOf(ws, c)
	if list == nil {
		return reviewShown{}, false
	}
	return reviewShown{list: list, at: reviewRowAt(list.Rows, f.Cursor)}, true
}

func (a *app) dropReview(ws, id string, c Card) {
	if a.form(ws, id).Kind != formReview {
		return
	}
	if _, ok := a.reviewShown(ws, id, c); !ok {
		a.setForm(ws, id, pageForm{})
	}
}

func (s reviewShown) node(id string) sdui.Node {
	items := make([]sdui.Item, len(s.list.Rows))
	for i, r := range s.list.Rows {
		items[i] = sdui.Item{ID: reviewRowID(r), Label: r.Name, Detail: r.Detail, Icon: r.Icon}
	}
	rows := sdui.WithAction(sdui.List(id+reviewSuffix+"/rows", items, "").WithFocus(items[s.at].ID).WithKeyCursor(), actionReviewPick)
	nodes := []sdui.Node{sdui.StrongText("Review"), rows}
	for _, line := range []string{s.list.Outside, s.list.Foot} {
		if line != "" {
			nodes = append(nodes, sdui.MutedText(line))
		}
	}
	return section(nodes...)
}

func (a *app) reviewButton(id, label, hint string, open bool) sdui.Node {
	if open {
		label = agentsapi.LabelHideReviews
	}
	action := actionReview
	if a.visit != nil {
		action = actionChanges
	}
	b := sdui.WithAction(sdui.Button(id+reviewSuffix, label, "doc.text.magnifyingglass"), action)
	if hint == "" {
		return b
	}
	return sdui.WithHelp(b, hint)
}

func (a *app) reviewLabel(ws string, c Card, mac bool) (label, hint string, ok bool) {
	if !a.seesWork() {
		return "", "", false
	}
	if !mac {
		return labelChanges, "", a.visit != nil && a.hasFolder(c.ID)
	}
	if a.visit != nil && a.hasWorktree(c.ID) {
		return labelChanges, "", true
	}
	st := a.editors.State()
	label, _, ok = st.ReviewLabel(labelChanges)
	if !ok || !a.reviewable(ws, c) {
		return "", "", false
	}
	if a.reviewListOf(ws, c) != nil {
		return labelChanges, "", true
	}
	return label, st.ReviewHint(), true
}

func (a *app) reviewNodes(ctx context.Context, ws, id string, b Board, c Card, mac bool) []sdui.Node {
	if a.watches() || !a.seesWork() || !mac && !a.hasFolder(c.ID) || mac && !a.reviewable(ws, c) && !a.hasWorktree(c.ID) {
		return nil
	}
	diff := a.diffLine(ctx, b, c)
	label, hint, ok := a.reviewLabel(ws, c, mac)
	if !ok {
		return []sdui.Node{sdui.MutedText("Changes" + keySeparator + diff)}
	}
	list, open := a.reviewShown(ws, id, c)
	open = open && mac
	nodes := []sdui.Node{sdui.WithDetail(sdui.WithFill(a.reviewButton(id, label, hint, open)), diff)}
	if open {
		nodes = append(nodes, list.node(id))
	}
	return []sdui.Node{section(nodes...)}
}

func (a *app) reviewKeyed(ws, id string, c Card, mac bool) reviewKeyFacts {
	label, _, ok := a.reviewLabel(ws, c, mac)
	if !ok {
		return reviewKeyFacts{}
	}
	_, list := a.reviewShown(ws, id, c)
	return reviewKeyFacts{Label: label, List: list && mac}
}

func (a *app) toggleReview(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, mac bool) error {
	ws := ev.WorkspaceID
	if !mac && !a.hasFolder(c.ID) {
		return pluginsdk.ErrGone
	}
	if a.visit != nil && !ev.By.Local {
		result, err := a.changesPress(ctx, ev)
		a.visit.nav = result.Nav
		return err
	}
	if _, ok := a.reviewShown(ws, id, c); ok && mac {
		a.setForm(ws, id, pageForm{})
		return a.focusKeys(ctx, ws, id)
	}
	if mac && a.reviewListOf(ws, c) != nil {
		a.setForm(ws, id, pageForm{Kind: formReview, About: c.ID})
		a.readReviews(ws, c.ID)
		return a.focusKeys(ctx, ws, id)
	}
	return a.openReview(ctx, ev, c, "")
}

func (a *app) openReview(ctx context.Context, ev pluginsdk.UIEvent, c Card, view string) error {
	return discard(a.run(ctx, ev, cmdid.FactoryReviewOpen, reviewOpenArgs{Card: c.ID, View: view}))
}

func (a *app) pickReview(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card) error {
	row, err := stringValue(ev.Value)
	if err != nil {
		return err
	}
	s, ok := a.reviewShown(ev.WorkspaceID, id, c)
	if !ok {
		return nil
	}
	i := slices.IndexFunc(s.list.Rows, func(r agentsapi.ReviewRow) bool { return reviewRowID(r) == row })
	if i < 0 {
		return errNoView
	}
	a.moveReview(ev.WorkspaceID, id, func(string) string { return row })
	return a.openReview(ctx, ev, c, s.list.Rows[i].View)
}

func (a *app) reviewListKey(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, combo string, mac bool) (bool, error) {
	if !mac || !slices.Contains(cardRowKeys, combo) {
		return false, nil
	}
	s, ok := a.reviewShown(ev.WorkspaceID, id, c)
	if !ok {
		return false, nil
	}
	rows, step := s.list.Rows, 1
	switch combo {
	case "return":
		a.moveReview(ev.WorkspaceID, id, func(string) string { return reviewRowID(rows[s.at]) })
		return true, a.openReview(ctx, ev, c, rows[s.at].View)
	case "k", "up":
		step = -1
	}
	a.moveReview(ev.WorkspaceID, id, func(at string) string {
		return reviewRowID(rows[min(max(reviewRowAt(rows, at)+step, 0), len(rows)-1)])
	})
	return true, nil
}

func (a *app) moveReview(ws, id string, move func(at string) string) {
	a.editForm(ws, id, func(f *pageForm) {
		if f.Kind == formReview {
			f.Cursor = move(f.Cursor)
		}
	})
}

func reviewRowAt(rows []agentsapi.ReviewRow, cursor string) int {
	if i := slices.IndexFunc(rows, func(r agentsapi.ReviewRow) bool { return reviewRowID(r) == cursor }); i >= 0 {
		return i
	}
	return max(slices.IndexFunc(rows, func(r agentsapi.ReviewRow) bool { return r.Picked }), 0)
}

func reviewRowID(r agentsapi.ReviewRow) string {
	if r.View == "" {
		return reviewWholeRow
	}
	return r.View
}

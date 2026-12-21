package main

import (
	"context"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionPickNeed = "pickNeed"
	actionOpenNeed = "openNeed"

	needsPickList   = pageNeeds + "/pick"
	needsOpenPrefix = pageNeeds + "/open/"

	sideList    = ""
	sidePreview = "preview"
)

func (a *app) needsBody(ctx context.Context, ws string, needs []Need, mac bool) sdui.Node {
	rows := a.needRows(ws, needs)
	if len(rows) == 0 {
		return sdui.Empty("Nothing waits for you")
	}
	if !mac {
		return sdui.WithPickLocal(sdui.WithAction(sdui.List(pageNeeds+"/cards", rows, ""), actionOpen))
	}

	pick := slices.Clone(rows)
	for i := range pick {
		pick[i].Activity = ""
	}
	picked := a.pickedNeed(ws, rows)
	list := sdui.WithPickLocal(sdui.WithAction(sdui.List(needsPickList, pick, ""), actionPickNeed)).WithFocus(picked)
	return sdui.Split("horizontal", sdui.Scroll(list), sdui.Scroll(a.needPreview(ctx, ws, needs, picked)))
}

func (a *app) pickedNeed(ws string, rows []sdui.Item) string {
	if f := a.form(ws, pageNeeds); f.Kind == formPick && slices.ContainsFunc(rows, func(r sdui.Item) bool { return r.ID == f.Step }) {
		return f.Step
	}
	return rows[0].ID
}

func (a *app) pickedNeedCard(ws string) string {
	needs := a.needList(ws)
	rows := a.needRows(ws, needs)
	if len(rows) == 0 {
		return ""
	}
	picked := a.pickedNeed(ws, rows)
	i := slices.IndexFunc(needs, func(n Need) bool { return a.cardTarget(ws, n.ID) == picked })
	if i < 0 {
		return ""
	}
	return needs[i].ID
}

func (a *app) needPreview(ctx context.Context, ws string, needs []Need, target string) sdui.Node {
	for _, n := range needs {
		c, ok := a.store.card(ws, n.ID)
		if !ok || a.cardTarget(ws, c.ID) != target {
			continue
		}
		b, _ := a.store.board(ws, c.Board)
		state, _ := a.stateLine(b, c)
		words := a.fallbackWords(ws, c, true)
		if words == wordsNoFallback {
			words = "no fallback"
		}
		line := strings.Join(slices.DeleteFunc([]string{state, words, n.Label}, func(s string) bool { return s == "" }), " · ")
		body := []sdui.Node{sdui.StrongText(n.Title), sdui.MutedText(line)}
		if sub := a.substituteLine(ws, c); sub != "" {
			body = append(body, sdui.MutedText(sub))
		}
		text := n.Text
		if q, ok := openQuestion(a.store.requestsOf(ws, c.ID), ""); ok && q.Form != nil && c.State == stateAsksYou {
			text = q.Form.markdown()
		}
		if text != "" {
			body = append(body, sdui.Markdown(text))
		}
		body = append(body, a.summaryNodes(ws, b, c, c.Step)...)
		if docs := a.stepDocs(ctx, ws, c, c.Step); len(docs) > 0 {
			body = append(body, docsNode(pageNeeds, docs))
		}
		word, icon := needAction(c)
		open := sdui.WithVariant(sdui.WithAction(sdui.Button(needsOpenPrefix+target, word, icon), actionOpenNeed), sdui.VariantPrimary)
		return sdui.WithInset(sdui.WithGap(sdui.VStack(append(body, sdui.HStack(open))...), 10), sdui.InsetPage)
	}
	return sdui.Empty("Nothing waits for you")
}

func (a *app) needsPick(ws string, ev pluginsdk.UIEvent) error {
	target, err := stringValue(ev.Value)
	if err != nil {
		return err
	}
	a.setForm(ws, pageNeeds, pageForm{Kind: formPick, Step: target, Side: sideList})
	return nil
}

func (a *app) needsOpen(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	target, ok := strings.CutPrefix(ev.NodeID, needsOpenPrefix)
	if !ok {
		return nil, nil
	}
	a.setForm(ev.WorkspaceID, pageNeeds, pageForm{})
	return a.show(ctx, ev.WorkspaceID, target, mac)
}

func (a *app) needsTab(ctx context.Context, ws string) error {
	rows := a.needRows(ws, a.needList(ws))
	if len(rows) == 0 || a.uiHost == nil {
		return nil
	}
	picked := a.pickedNeed(ws, rows)
	f := a.form(ws, pageNeeds)
	node, side := needsOpenPrefix+picked, sidePreview
	if f.Side == sidePreview {
		node, side = needsPickList, sideList
	}
	a.setForm(ws, pageNeeds, pageForm{Kind: formPick, Step: picked, Side: side})
	return a.uiHost.FocusNode(ctx, ws, factorySection, viewSlot(pageNeeds), node)
}

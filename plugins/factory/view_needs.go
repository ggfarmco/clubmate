package main

import (
	"context"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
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
	if !mac {
		rows := a.needRows(ws, needs)
		if len(rows) == 0 {
			return sdui.Empty("Nothing waits for you")
		}
		return sdui.WithPickLocal(sdui.WithAction(sdui.List(pageNeeds+"/cards", rows, ""), actionOpen))
	}

	rows := a.listedNeeds(ws, needs)
	if len(rows) == 0 {
		return sdui.Empty("Nothing waits for you")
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
	rows := a.listedNeeds(ws, needs)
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
		if a.cardTarget(ws, n.ID) != target {
			continue
		}
		c, ok := a.store.card(ws, n.ID)
		if !ok {
			return needPreviewNode([]sdui.Node{sdui.StrongText(n.Title), sdui.MutedText(n.Label), sdui.Text(n.Text + ".")}, target, labelCheck, iconJoin)
		}
		b, _ := a.store.board(ws, c.Board)
		if r, ok := a.closingOf(ws, c.ID); ok && c.State == stateAsksYou {
			return previewNode(n.Title, n.Label+keySeparator+a.waitingText(), a.closeNode(pageNeeds, c, r, false), target)
		}
		if w, _, ok := a.docOnCard(ws, c); ok {
			state, _ := a.stateLine(ws, b, c)
			return previewNode(n.Title, joinRow(a.boardLabel(ws, n), state), docBlock(pageNeeds+"/"+c.ID, w, true, true), target)
		}
		body, text := []sdui.Node{sdui.StrongText(n.Title)}, ""
		if board := a.boardLabel(ws, n); board != "" {
			body = append(body, sdui.MutedText(board))
		}
		if n.Kind == agentsapi.DecideQuestion || n.Kind == agentsapi.DecideYours {
			text = strings.TrimPrefix(n.Text, onTheMac)
		} else {
			body = append(body, sdui.StrongText(n.Question))
		}
		if words, ok := a.cardWords(ws, c); ok {
			body = append(body, sdui.MutedText(words.Line))
		}
		if sub := a.substituteLine(ws, c); sub != "" {
			body = append(body, sdui.MutedText(sub))
		}
		if q, ok := a.cardQuestion(ws, c.ID); ok && q.Form != nil && a.asksNow(ws, c) {
			text = q.Form.markdown()
		}
		if r, ok := a.openTalkOf(ws, c); ok {
			text = a.talkOpenLine(r)
			if note := r.talkNote(); note != "" {
				text += "\n\n" + note
			}
		}
		if text != "" {
			body = append(body, sdui.Markdown(text))
		}
		body = append(body, a.summaryNodes(ws, b, c, c.Step)...)
		if docs := a.stepDocs(ctx, ws, c, c.Step); len(docs) > 0 {
			body = append(body, a.boardDocs(ws, pageNeeds, c.Board, docs))
		}
		word, icon := a.needAction(ws, c)
		return needPreviewNode(body, target, word, icon)
	}
	if n, ok := a.answeredPreview(ws, target); ok {
		return n
	}
	return sdui.Empty("Nothing waits for you")
}

func needPreviewNode(body []sdui.Node, target, word, icon string) sdui.Node {
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(needsOpenPrefix+target, word, icon), actionOpenNeed), sdui.VariantPrimary)
	return sdui.WithInset(sdui.WithGap(sdui.VStack(append(body, sdui.HStack(open))...), 10), sdui.InsetPage)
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
	for _, n := range a.needList(ev.WorkspaceID) {
		if n.Talk == nil || n.Page != target {
			continue
		}
		if r, ok := a.store.request(ev.WorkspaceID, n.Waits); ok && r.discussed() {
			return a.openChat(ctx, ev, r.Discuss.Run, mac)
		}
	}
	out, err := a.show(ctx, ev.WorkspaceID, target, mac)
	_, ref := pageOf(target)
	if _, q := pageQuery(ref); err != nil || !mac || q.Get(queryJoin) == "" {
		return out, err
	}
	return nil, a.focusNode(ctx, ev.WorkspaceID, target, "form/code")
}

func (a *app) needsTab(ctx context.Context, ws string) error {
	rows := a.listedNeeds(ws, a.needList(ws))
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

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionApprove  = "approve"
	actionAskOpen  = "askOpen"
	actionBackOpen = "backOpen"
	actionRevise   = "revise"
	actionAsk      = "ask"
	actionSendBack = "sendBack"
	actionBackStep = "backStep"

	formAsk  = "ask"
	formBack = "back"

	threadTailLines = 10
)

const (
	gateKeyLine  = "A approve · Q ask or revise · B send back · Esc back"
	gateKeyHints = gateKeyLine + " · R open review · ⌘N new card or idea"
)

var gateKeys = []string{"a", "q", "b", "r", "cmd+n", "esc"}

func (a *app) gateCards(ws string, b Board, step string) []Card {
	var out []Card
	for _, c := range a.store.cards(ws, b.ID) {
		if r, ok := a.openGateOf(ws, c); ok && r.Step == step {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(x, y Card) int { return a.needSince(ws, x).Compare(a.needSince(ws, y)) })
	return out
}

func (a *app) gateOf(ws, ref string) (Board, Step, []Card, Card, bool) {
	base, q := pageQuery(ref)
	board, step, _ := strings.Cut(base, ":")
	b, ok := a.store.board(ws, board)
	if !ok {
		return Board{}, Step{}, nil, Card{}, false
	}
	s, ok := stepOf(b, step)
	if !ok || s.Gate == nil {
		return Board{}, Step{}, nil, Card{}, false
	}
	cards := a.gateCards(ws, b, step)
	var picked Card
	if i := slices.IndexFunc(cards, func(c Card) bool { return c.ID == q.Get("card") }); i >= 0 {
		picked = cards[i]
	} else if len(cards) > 0 {
		picked = cards[0]
	}
	return b, s, cards, picked, true
}

func (a *app) gateView(ctx context.Context, ws, ref string) sdui.Node {
	b, s, cards, picked, ok := a.gateOf(ws, ref)
	if !ok {
		return sdui.Empty(textGone)
	}
	id := kindGate + ":" + ref
	title := roleTitle(b, s) + " gate"
	header := sdui.Header(title, sdui.HeaderProps{Icon: "checkmark.seal", Meta: b.Title})
	body := []sdui.Node{header, sdui.MutedText(a.ruleLine(ws, b, s))}
	if len(cards) == 0 {
		body = append(body, sdui.Empty("No card waits at this gate"))
		return pageKeys(id, gateKeys, gateKeyHints, sdui.VStack(body...))
	}
	var rows []sdui.Item
	for _, c := range cards {
		target := gatePage(b.ID, s.ID, c.ID)
		rows = append(rows, sdui.Item{ID: target, Label: cardTitle(c), Caption: clockLine(a.fallbackOf(ws, c)), Icon: "rectangle.portrait", Activity: pageActivity(target)})
	}
	body = append(body, sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/cards", rows, gatePage(b.ID, s.ID, picked.ID)), actionOpen)))
	body = append(body, sdui.StrongText(cardTitle(picked)))
	if picked.Text != "" {
		body = append(body, sdui.Markdown(picked.Text))
	}
	if summary := a.stepSummary(ws, picked, s.ID); summary != "" {
		body = append(body, sdui.MutedText("Summary"), sdui.Markdown(summary))
	}
	body = append(body, property("Diff", a.diffLine(ctx, picked.ID)))
	actions := []sdui.Node{
		sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/approve", "Approve", "checkmark"), actionApprove), sdui.VariantPrimary),
		sdui.WithAction(sdui.Button(id+"/askOpen", "Ask or revise…", "questionmark.bubble"), actionAskOpen),
		sdui.WithAction(sdui.Button(id+"/backOpen", "Send back to…", "arrow.uturn.backward"), actionBackOpen),
	}
	if a.hasWorktree(picked.ID) {
		actions = append(actions, sdui.WithAction(sdui.Button(id+"/review", "Open review", "doc.text.magnifyingglass"), actionReview))
	}
	body = append(body, sdui.HStack(actions...))
	if f := a.form(ws, id); f.Kind != "" {
		body = append(body, a.gateForm(id, b, s, f))
	}
	body = append(body, a.threadTail(ws, id, b, picked))
	body = append(body, sdui.MutedText(gateFooter(a.fallbackOf(ws, picked))))
	return pageKeys(id, gateKeys, gateKeyHints, sdui.VStack(sdui.Scroll(sdui.VStack(body...))))
}

func (a *app) deciderName(ws string, b Board, s Step) string {
	if s.Gate.Decider != "" {
		return a.whoName(ws, s.Gate.Decider)
	}
	if r, ok := roleOf(b, s.Role); ok {
		if names, _ := a.fillerNames(ws, b, r); len(names) > 0 {
			return strings.Join(names, ", ")
		}
	}
	return "the requester"
}

func (a *app) ruleLine(ws string, b Board, s Step) string {
	g := s.Gate
	parts := []string{"decides: " + a.deciderName(ws, b, s)}
	if len(g.When) > 0 {
		parts = append(parts, "applies when the card changes the "+strings.Join(g.When, " or "))
	}
	if g.Fallback != nil {
		parts = append(parts, fmt.Sprintf("if you are away or silent %d min: %s", int(g.Fallback.After.Minutes()), a.whoName(ws, g.Fallback.To)))
	} else {
		parts = append(parts, "no fallback")
	}
	return strings.Join(parts, " · ")
}

func gateFooter(fb *sdui.BoardFallback) string {
	switch {
	case fb == nil:
		return ""
	case fb.Paused:
		return fmt.Sprintf("%d min left, paused", (fb.Left+59)/60)
	}
	return clockLine(fb)
}

func (a *app) stepSummary(ws string, c Card, step string) string {
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	for _, e := range slices.Backward(entries) {
		if e.Kind == entryPost && e.Step == step && !isUserAddress(e.By) {
			return e.Text
		}
	}
	return ""
}

func (a *app) diffLine(ctx context.Context, card string) string {
	d, err := a.exec.Diff(ctx, card)
	if err != nil {
		return "diff not read yet"
	}
	return fmt.Sprintf("%d files · +%d −%d", d.Files, d.Added, d.Removed)
}

func (a *app) threadTail(ws, id string, b Board, c Card) sdui.Node {
	entries := a.tl.list(ws, c.ID, 0, threadTailLines)
	if len(entries) == 0 {
		return sdui.MutedText("Nothing in the thread yet")
	}
	items := make([]sdui.Item, 0, len(entries))
	for _, e := range entries {
		items = append(items, sdui.Item{ID: e.ID, Label: a.entryText(ws, b, e), Caption: e.At.Format(entryLayout), Icon: entryIcon(e)})
	}
	return sdui.VStack(sdui.MutedText("Thread"), sdui.List(id+"/thread", items, ""))
}

func (a *app) gateForm(id string, b Board, s Step, f pageForm) sdui.Node {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	notes := sdui.WithLines(sdui.TextField(id+"/form/notes", "", "Notes"), 4)
	if f.Kind == formAsk {
		revise := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/revise", "Revise", ""), actionRevise), sdui.VariantPrimary), "cmd+return"))
		ask := sdui.WithForm(sdui.WithShortcut(sdui.WithAction(sdui.Button(id+"/form/ask", "Ask in the thread", ""), actionAsk), "opt+return"))
		return sdui.Form(id+"/form", sdui.StrongText("Ask or revise"), sdui.MutedText("Revise: the "+roleTitle(b, s)+" reworks with your notes. Ask: the fallback timer stops while the question is open."), notes, sdui.HStack(revise, ask, cancel))
	}
	var items []sdui.Item
	for _, st := range backSteps(b, s.ID) {
		items = append(items, sdui.Item{ID: st.ID, Label: st.Title})
	}
	pick := cmp.Or(f.Step, firstID(items))
	list := sdui.WithAction(sdui.List(id+"/form/steps", items, "").WithFocus(pick), actionBackStep)
	send := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/send", "Send back", ""), actionSendBack), sdui.VariantPrimary), "cmd+return"))
	return sdui.Form(id+"/form", sdui.StrongText("Send back to…"), list, notes, sdui.HStack(send, cancel))
}

func (a *app) gateAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	b, s, _, picked, ok := a.gateOf(ws, ref)
	if !ok {
		return nil, errNoOpenGate
	}
	action := ev.Action
	if action == actionKey {
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		switch combo {
		case "a":
			action = actionApprove
		case "q":
			action = actionAskOpen
		case "b":
			action = actionBackOpen
		case "r":
			action = actionReview
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		case "esc":
			if !mac {
				return nil, nil
			}
			if a.form(ws, id).Kind != "" {
				a.setForm(ws, id, pageForm{})
				return nil, nil
			}
			return a.show(ctx, ws, a.origin(ws, id, boardPage(b.ID)), mac)
		default:
			return nil, nil
		}
	}
	notes := fieldsValue(ev.Value)[id+"/form/notes"]
	answer := func(verdict, step string) (any, error) {
		if picked.ID == "" {
			return nil, errNoOpenGate
		}
		_, err := a.run(ctx, ev, cmdid.FactoryGateAnswer, gateAnswerArgs{Card: picked.ID, Verdict: verdict, Step: step, Notes: notes})
		return nil, a.closeAfter(ws, id, err)
	}
	switch action {
	case actionApprove:
		return answer(verdictApprove, "")
	case actionRevise:
		return answer(verdictRevise, "")
	case actionAsk:
		return answer(answerAsk, "")
	case actionSendBack:
		step := a.form(ws, id).Step
		if step == "" {
			if back := backSteps(b, s.ID); len(back) > 0 {
				step = back[0].ID
			}
		}
		return answer(verdictSendBack, step)
	case actionAskOpen:
		a.setForm(ws, id, pageForm{Kind: formAsk})
	case actionBackOpen:
		a.setForm(ws, id, pageForm{Kind: formBack})
	case actionBackStep:
		step, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		a.setForm(ws, id, pageForm{Kind: formBack, Step: step})
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
	case actionReview:
		if picked.ID == "" {
			return nil, errNoOpenGate
		}
		_, err := a.run(ctx, ev, cmdid.FactoryReviewOpen, cardArgs{Card: picked.ID})
		return nil, err
	default:
		return nil, errors.New("unknown action " + action)
	}
	return nil, nil
}

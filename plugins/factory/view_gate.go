package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

var errGateLeft = errors.New("this card left the gate")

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

	entryKey    = "/entry"
	foldedLines = 4

	threadLabelChars = 140

	threadTailLines = 10
)

const (
	gateKeyLine  = "A approve · Q ask or revise · B send back · Esc back"
	gateKeyHints = gateKeyLine + " · R open review · ⌘N new card or idea"
)

var gateKeys = []string{"a", "q", "b", "r", "cmd+n", "cmd+[", "esc"}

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

func (a *app) gateHints(b Board, s Step) string {
	if len(backSteps(b, s.ID)) == 0 {
		return strings.Replace(gateKeyHints, " · B send back", "", 1)
	}
	return gateKeyHints
}

func (a *app) gateLine(ws, ref string) string {
	b, s, _, _, ok := a.gateOf(ws, ref)
	if !ok || len(backSteps(b, s.ID)) > 0 {
		return gateKeyLine
	}
	return strings.Replace(gateKeyLine, " · B send back", "", 1)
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
	want := cmp.Or(q.Get("card"), a.shownCard(ws, kindGate+":"+ref))
	if i := slices.IndexFunc(cards, func(c Card) bool { return c.ID == want }); i >= 0 {
		picked = cards[i]
	} else if len(cards) > 0 {
		picked = cards[0]
	}
	return b, s, cards, picked, true
}

func (a *app) noteShown(ws, page, card string) {
	if a.ui == nil {
		return
	}
	a.ui.mu.Lock()
	a.ui.pages(ws).shown[page] = card
	a.ui.mu.Unlock()
}

func (a *app) openAnew(ws, target string) {
	kind, ref := pageOf(target)
	if _, q := pageQuery(ref); kind == kindGate && q.Get("card") == "" {
		a.noteShown(ws, target, "")
	}
}

func (a *app) shownCard(ws, page string) string {
	if a.ui == nil {
		return ""
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return a.ui.pages(ws).shown[page]
}

func (a *app) gateView(ctx context.Context, ws, ref string) sdui.Node {
	b, s, cards, picked, ok := a.gateOf(ws, ref)
	if !ok {
		return sdui.Empty(textGone)
	}
	id := kindGate + ":" + ref
	header := sdui.Header(roleTitle(b, s)+" gate", sdui.HeaderProps{Icon: "checkmark.seal", Meta: b.Title})
	decision := []sdui.Node{sdui.MutedText(a.ruleLine(ws, b, s))}
	_, q := pageQuery(ref)
	leftCard := ""
	if want := cmp.Or(q.Get("card"), a.shownCard(ws, id)); want != "" && want != picked.ID {
		leftCard = want
		a.noteShown(ws, id, want)
		decision = append(decision, a.leftNode(ws, id, b, want))
	}
	if len(cards) == 0 {
		decision = append(decision, sdui.Empty("No card waits at this gate"))
		return pageKeys(id, gateKeys, a.gateHints(b, s), sdui.VStack(header, sdui.VStack(decision...)))
	}
	selected := gatePage(b.ID, s.ID, picked.ID)
	left := sdui.Node{}
	if leftCard != "" {
		selected = ""
		left = sdui.VStack(sdui.Scroll(sdui.VStack(decision...)), sdui.MutedText("Open a card from the queue to decide it."))
	} else {
		a.noteShown(ws, id, picked.ID)
		content, actions := a.gatePicked(ctx, ws, id, b, s, picked)
		left = sdui.VStack(sdui.Scroll(sdui.VStack(append(decision, content...)...)), actions)
	}
	queue := sdui.VStack(sdui.MutedText("Next at this gate"), a.gateQueue(ws, id, b, s, cards, selected))
	return pageKeys(id, gateKeys, a.gateHints(b, s), sdui.VStack(header, sdui.Split("horizontal", left, queue)))
}

func (a *app) gateQueue(ws, id string, b Board, s Step, cards []Card, selected string) sdui.Node {
	rows := make([]sdui.Item, 0, len(cards))
	for _, c := range cards {
		target := gatePage(b.ID, s.ID, c.ID)
		rows = append(rows, sdui.Item{ID: target, Label: cardTitle(c), Caption: a.fallbackWords(ws, c, false), Icon: "rectangle.portrait", Activity: pageActivity(target)})
	}
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/cards", rows, selected), actionOpen))
}

func (a *app) gatePicked(ctx context.Context, ws, id string, b Board, s Step, picked Card) ([]sdui.Node, sdui.Node) {
	body := []sdui.Node{sdui.StrongText(cardTitle(picked)), sdui.MutedText(a.fallbackWords(ws, picked, true))}
	if line := a.substituteLine(ws, picked); line != "" {
		body = append(body, sdui.MutedText(line))
	}
	if picked.Text != "" {
		body = append(body, foldedText(picked))
	}
	body = append(body, a.summaryNodes(ws, b, picked, s.ID)...)
	body = append(body, property("Diff", a.diffLine(ctx, picked.ID)), a.threadTail(ws, id, b, picked))
	primary := sdui.HStack(
		sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/approve", "Approve #"+strconv.Itoa(picked.Number), "checkmark"), actionApprove), sdui.VariantPrimary),
		sdui.WithAction(sdui.Button(id+"/askOpen", "Ask or revise…", "questionmark.bubble"), actionAskOpen),
	)
	var more []sdui.Node
	if len(backSteps(b, s.ID)) > 0 {
		more = append(more, sdui.WithAction(sdui.Button(id+"/backOpen", "Send back to…", "arrow.uturn.backward"), actionBackOpen))
	}
	if a.hasWorktree(picked.ID) {
		more = append(more, sdui.WithAction(sdui.Button(id+"/review", "Open review", "doc.text.magnifyingglass"), actionReview))
	}
	row := primary
	if len(more) > 0 {
		row = sdui.WithTwoRows(sdui.HStack(primary, sdui.HStack(more...)))
	}
	pinned := []sdui.Node{row}
	if f := a.form(ws, id); f.Kind != "" {
		pinned = append([]sdui.Node{sdui.FitScroll(a.gateForm(id, b, s, f))}, pinned...)
	}
	return body, sdui.VStack(pinned...)
}

func foldedText(c Card) sdui.Node {
	return sdui.WithLines(sdui.Text(c.Text), foldedLines)
}

func (a *app) summaryNodes(ws string, b Board, c Card, step string) []sdui.Node {
	note, ok := a.stepSummary(ws, c, step)
	if !ok {
		return nil
	}
	title := "Summary"
	if s, found := stepOf(b, note.From); found && note.From != "" {
		title += " · " + roleTitle(b, s)
	}
	return []sdui.Node{sdui.MutedText(title), sdui.Markdown(note.Text)}
}

func (a *app) leftNode(ws, id string, b Board, card string) sdui.Node {
	c, ok := a.store.card(ws, card)
	if !ok {
		return sdui.MutedText("This card is gone")
	}
	where := "now at " + c.Step
	if s, ok := stepOf(b, c.Step); ok {
		where = "now at " + s.Title
	}
	line := fmt.Sprintf("#%d left this gate · %s", c.Number, where)
	target := a.cardTarget(ws, c.ID)
	row := sdui.Item{ID: target, Label: line, Caption: "Open " + cardTitle(c), Icon: "arrow.right.circle", Activity: pageActivity(target)}
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/left", []sdui.Item{row}, ""), actionOpen))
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
		parts = append(parts, wordsNoFallback)
	}
	return strings.Join(parts, " · ")
}

func (a *app) stepSummary(ws string, c Card, step string) (stepNote, bool) {
	return stepNoteOf(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), step)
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
	opened := a.form(ws, id+entryKey).Step
	items := make([]sdui.Item, 0, len(entries))
	var whole sdui.Node
	for _, e := range entries {
		item := sdui.Item{ID: e.ID, Label: clip(strings.Join(strings.Fields(a.entryText(ws, b, e)), " "), threadLabelChars), Detail: e.At.In(time.Local).Format(entryLayout), Icon: entryIcon(e)}
		if e.Kind == entryRetro && e.Run != "" {
			item.Caption = "transcript"
		}
		if e.Kind != entryPost && !(e.Kind == entryRetro && e.Run != "") {
			item.Disabled = true
		}
		if e.ID == opened && e.Kind == entryPost {
			whole = sdui.VStack(sdui.MutedText(a.whoName(ws, e.By)), sdui.Markdown(e.Text))
		}
		items = append(items, item)
	}
	list := sdui.WithAction(sdui.List(id+"/thread", items, ""), actionEntry)
	if whole.Type == "" {
		return sdui.VStack(sdui.MutedText("Thread"), list)
	}
	return sdui.VStack(sdui.MutedText("Thread"), list, whole)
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
	_, q := pageQuery(ref)
	want := cmp.Or(a.shownCard(ws, id), q.Get("card"))
	left := false
	if want != "" {
		cards := a.gateCards(ws, b, s.ID)
		if i := slices.IndexFunc(cards, func(c Card) bool { return c.ID == want }); i >= 0 {
			picked = cards[i]
		} else {
			left = true
		}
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
		case "esc", "cmd+[":
			if !mac {
				return nil, nil
			}
			if combo == "esc" && a.form(ws, id).Kind != "" {
				a.setForm(ws, id, pageForm{})
				return nil, nil
			}
			return a.goBack(ctx, ws, id)
		default:
			return nil, nil
		}
	}
	notes := fieldsValue(ev.Value)[id+"/form/notes"]
	answer := func(verdict, step string) (any, error) {
		if left {
			return nil, errGateLeft
		}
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
		if len(backSteps(b, s.ID)) == 0 {
			return nil, nil
		}
		a.setForm(ws, id, pageForm{Kind: formBack})
	case actionBackStep:
		step, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		a.setForm(ws, id, pageForm{Kind: formBack, Step: step})
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
	case actionEntry:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if left || picked.ID == "" {
			return nil, nil
		}
		return a.gateEntry(ctx, ev, id, picked, value, mac)
	case actionReview:
		if left {
			return nil, errGateLeft
		}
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

func (a *app) gateEntry(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, entry string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == entry })
	if i < 0 {
		return nil, nil
	}
	switch e := entries[i]; {
	case e.Kind == entryPost:
		next := entry
		if a.form(ws, id+entryKey).Step == entry {
			next = ""
		}
		a.setForm(ws, id+entryKey, pageForm{Kind: formPick, Step: next})
	case e.Kind == entryRetro && e.Run != "":
		return a.openEntry(ctx, ev, c, entry, mac)
	}
	return nil, nil
}

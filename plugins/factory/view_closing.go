package main

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	actionClose     = "close"
	actionCloseEpic = "closeEpic"
	actionKeep      = "keep"
	actionNoteOnly  = "closingNote"
	actionStopClose = "stopClose"

	formStop = "stop"

	iconClose   = agentsapi.CloseIcon
	iconRestart = "arrow.uturn.forward"
	askClose    = "Close this card?"
	labelDecide = "Decide"

	wordClosed      = "Closed"
	wordKept        = "Kept"
	wordBroughtBack = "Brought back"
)

type answeredNeed struct {
	Need
	Closing string
	Word    string
}

func (a *app) closeNode(id string, c Card, r Request, keys bool) sdui.Node {
	if a.watches() {
		return sdui.WithGap(sdui.VStack(sdui.StrongText(a.voice("You decide if this card closes", "%s decides if this card closes")), sdui.Markdown(r.Ask)), 10)
	}
	form := id + "/closing/" + r.ID
	shut := sdui.WithForm(sdui.WithVariant(sdui.WithAction(sdui.Button(form+"/"+verdictClose, "Close #"+strconv.Itoa(c.Number), ""), actionClose), sdui.VariantPrimary))
	keep := sdui.WithForm(sdui.WithVariant(sdui.WithAction(sdui.Button(form+"/"+verdictKeep, "Keep and restart", ""), actionKeep), sdui.VariantSecondary))
	if keys {
		shut, keep = sdui.WithShortcut(shut, "w"), sdui.WithShortcut(keep, "b")
	}
	note := sdui.WithLines(sdui.TextField(form+"/note", "", "Note for either choice (optional)"), 2)
	return sdui.WithAction(sdui.Form(form, sdui.StrongText(askClose), sdui.Markdown(r.Ask), sdui.WithGap(sdui.HStack(shut, keep), 10), note), actionNoteOnly)
}

func (a *app) closedNode(ws string, b Board, c Card, button string) sdui.Node {
	nodes := []sdui.Node{sdui.StrongText(a.closedText(c))}
	if mayBringBack(c) {
		nodes = append(nodes, sdui.HStack(sdui.WithVariant(sdui.WithAction(sdui.Button(button, "Bring back", iconRestart), actionBringBack), sdui.VariantSecondary)))
	}
	if c.Ended == nil {
		return section(nodes...)
	}
	r, suggested := a.closedBy(ws, c)
	switch {
	case suggested && r.Verdict.Notes != "":
		nodes = append(nodes, a.noteText(r.Verdict.Notes))
	case suggested:
		nodes = append(nodes, sdui.MutedText(stepLabel(b, r.Step)+keySeparator+r.Ask))
	case c.Ended.Reason != "":
		nodes = append(nodes, sdui.MutedText(c.Ended.Reason))
	}
	return sdui.WithGap(sdui.VStack(nodes...), 10)
}

func (a *app) closedText(c Card) string {
	if c.Ended == nil {
		return "This card is closed as won't do."
	}
	at := " at " + whenText(c.Ended.At, a.now()) + "."
	switch c.Ended.Why {
	case backlogapi.WhyReturned:
		return "Its task was returned to the backlog" + at
	case backlogapi.WhyDone:
		return "Its task was marked done in the backlog" + at
	case backlogapi.WhyDeleted:
		return "The backlog task was deleted" + at
	}
	if c.Ended.Backlog {
		return "Its task was marked won't do in the backlog" + at
	}
	switch {
	case c.Epic == nil:
		return a.voice("You closed this card", "%s closed this card") + at
	case c.Epic.Closing == nil:
		return "This epic closed by itself" + at
	}
	return a.voice("You closed this epic", "%s closed this epic") + at
}

func (a *app) closedBy(ws string, c Card) (Request, bool) {
	for _, r := range slices.Backward(a.store.requestsOf(ws, c.ID)) {
		if r.Kind == requestClose && r.Verdict != nil && r.Verdict.Kind == verdictClose {
			return r, r.Verdict.At.Equal(c.Ended.At)
		}
	}
	return Request{}, false
}

func (a *app) keptNode(ws string, b Board, c Card) sdui.Node {
	r, _ := a.store.request(ws, c.Kept.Request)
	who := a.whoDid(ws, userLocal)
	if r.Verdict != nil {
		who = a.whoDid(ws, r.Verdict.By)
	}
	kept := who + " kept this card and restarted " + stepLabel(b, c.Step) + " at " + whenText(c.Kept.At, a.now()) + "."
	nodes := []sdui.Node{sdui.WithLines(sdui.StrongText(kept), 50)}
	if c.Kept.Note != "" {
		nodes = append(nodes, a.noteText(c.Kept.Note))
	}
	return sdui.WithGap(sdui.VStack(nodes...), 10)
}

func (a *app) noteWords(note string) string {
	return a.voice("Your note", "The note of %s") + keySeparator + note
}

func (a *app) noteText(note string) sdui.Node { return sdui.Text(a.noteWords(note)) }

func stepLabel(b Board, id string) string {
	s, ok := stepOf(b, id)
	if !ok {
		return id
	}
	word, _ := stepAndRole(b, s)
	return word
}

func mayBringBack(c Card) bool {
	return c.Part == nil && c.State == stateWontDo && endedWhy(c) != backlogapi.WhyDeleted
}

func (a *app) setWontDo(ctx context.Context, ev pluginsdk.UIEvent, card string, wontDo bool) error {
	args := cardSetArgs{Card: card, WontDo: &wontDo}
	if wontDo {
		args.Closes = listedCards(ev.Value)
	}
	return discard(a.run(ctx, ev, cmdid.FactoryCardSet, args))
}

// listedCards are the open cards that the form of an epic showed when it was pressed.
func listedCards(raw json.RawMessage) []string {
	var v struct {
		Closes []string `json:"closes"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.Closes
}

func (a *app) wontDoPressed(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card) error {
	ws := ev.WorkspaceID
	if _, closing := a.store.closingOf(ws, c.ID); closing || c.State == stateWontDo {
		return nil
	}
	_, working := a.store.claim(ws, c.ID)
	if c.endsEpic() || working || c.atWork() != nil {
		a.setForm(ws, id, pageForm{Kind: formStop})
		return nil
	}
	return a.closeAfter(ws, id, a.setWontDo(ctx, ev, c.ID, true))
}

// stopForm asks before work stops. A card that ends its epic shows the cards that close with it.
func (s *store) stopForm(ws, id string, c Card, names bool, cancel sdui.Node) sdui.Node {
	if e, ok := s.wholeEpic(ws, c); ok && c.endsEpic() {
		return endEpicForm(id+"/form", e, s.openMembers(ws, e.ID), names, actionStopClose, sdui.WithVariant(cancel, sdui.VariantGhost))
	}
	stop := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/stop", "Stop and close", ""), actionStopClose), sdui.VariantPrimary)
	return sdui.Form(id+"/form", sdui.StrongText("Stop work on #"+cardNo(c)+"?"), sdui.WithGap(sdui.HStack(sdui.WithVariant(cancel, sdui.VariantGhost), stop), buttonGap))
}

// wontDoEntry is Won't do in the menu of a card. On Accept and land it opens the sheet of its epic.
func (s *store) wontDoEntry(ws, id string, c Card) sdui.Node {
	if e, ok := s.epicOf(ws, c); ok && c.endsEpic() {
		return endEpicEntry(id, e)
	}
	drop := sdui.WithAction(sdui.Button(id+"/wontDo", "Won't do", iconClose), actionWontDo)
	return sdui.WithMenu(sdui.WithVariant(drop, sdui.VariantDanger), sdui.MenuWords{Label: "Won't do", Group: menuClose})
}

func closingPressed(node, answer string) (form, request string) {
	form = strings.TrimSuffix(node, "/"+answer)
	return form, form[strings.LastIndex(form, "/")+1:]
}

func (a *app) answerClosing(ctx context.Context, ev pluginsdk.UIEvent) error {
	form, request := closingPressed(ev.NodeID, ev.Action)
	r, ok := a.store.request(ev.WorkspaceID, request)
	if !ok || r.Kind != requestClose {
		return errRequestNotFound
	}
	return discard(a.run(ctx, ev, cmdid.FactoryCloseAnswer, closeAnswerArgs{Card: r.Card, Request: r.ID, Answer: ev.Action, Note: fieldsValue(ev.Value)[form+"/note"]}))
}

func (a *app) answerInNeeds(ctx context.Context, ev pluginsdk.UIEvent) error {
	ws := ev.WorkspaceID
	_, request := closingPressed(ev.NodeID, ev.Action)
	r, _ := a.store.request(ws, request)
	if !a.mayActOn(ctx, ws, r.Card) {
		return pluginsdk.ErrBoardRight
	}
	needs := a.needList(ws)
	i := slices.IndexFunc(needs, func(n Need) bool { return n.ID == r.Card })
	if err := a.answerClosing(ctx, ev); err != nil {
		return err
	}
	after, _ := a.store.request(ws, request)
	if i < 0 || r.Verdict != nil || after.Verdict == nil {
		return nil
	}
	word := wordKept
	if after.Verdict.Kind == verdictClose {
		word = wordClosed
	}
	a.keepAnswered(ws, answeredNeed{Need: needs[i], Closing: request, Word: word})
	a.setForm(ws, pageNeeds, pageForm{Kind: formPick, Step: a.cardTarget(ws, r.Card), Side: a.form(ws, pageNeeds).Side})
	return nil
}

// mayActOn looks at the board of the card that a press in Needs you names, since that page shows the cards of many boards.
// A card that is gone is left to the command, which says so.
func (a *app) mayActOn(ctx context.Context, ws, card string) bool {
	c, ok := a.store.card(ws, card)
	return !ok || pluginsdk.MayOn(ctx, c.Board, contract.RightBoardAct)
}

func (a *app) bringBackInNeeds(ctx context.Context, ev pluginsdk.UIEvent) error {
	card := strings.TrimPrefix(ev.NodeID, pageNeeds+"/bringBack/")
	if !a.mayActOn(ctx, ev.WorkspaceID, card) {
		return pluginsdk.ErrBoardRight
	}
	if err := a.setWontDo(ctx, ev, card, false); err != nil {
		return err
	}
	for _, n := range a.answeredNeeds(ev.WorkspaceID) {
		if n.ID == card {
			n.Word = wordBroughtBack
			a.keepAnswered(ev.WorkspaceID, n)
		}
	}
	return nil
}

func (a *app) keepAnswered(ws string, n answeredNeed) {
	if a.visit == nil {
		return
	}
	a.visit.Answered = append(slices.DeleteFunc(a.visit.Answered, func(id string) bool { return id == n.Closing }), n.Closing)
}
func (a *app) answeredNeeds(ws string) (out []answeredNeed) {
	if a.visit == nil {
		return nil
	}
	for _, id := range a.visit.Answered {
		r, ok := a.store.request(ws, id)
		if !ok || r.Kind != requestClose || r.Verdict == nil {
			continue
		}
		c, ok := a.store.card(ws, r.Card)
		if !ok {
			continue
		}
		word := wordKept
		if r.Verdict.Kind == verdictClose {
			word = wordClosed
			if c.State != stateWontDo {
				word = wordBroughtBack
			}
		}
		b, _ := a.store.board(ws, c.Board)
		out = append(out, answeredNeed{Need: Need{ID: c.ID, Title: cardTitle(c), Label: b.Title, Question: r.Ask, Page: a.cardTarget(ws, c.ID), Since: r.Created}, Closing: id, Word: word})
	}
	return out
}
func (a *app) listedNeeds(ws string, needs []Need) []sdui.Item {
	words := map[string]string{}
	all := slices.Clone(needs)
	for _, n := range a.answeredNeeds(ws) {
		if !slices.ContainsFunc(needs, func(open Need) bool { return open.ID == n.ID }) {
			words[n.ID] = n.Word
			all = append(all, n.Need)
		}
	}
	slices.SortStableFunc(all, needOrder)
	rows := a.needRows(ws, all, true)
	for i := range rows {
		_, card, _ := strings.Cut(rows[i].ID, ":")
		if word := words[card]; word != "" {
			b := slices.IndexFunc(all, func(n Need) bool { return n.ID == card })
			rows[i].Detail, rows[i].Icon, rows[i].Tone, rows[i].Faint = joinRow(word, a.boardLabel(ws, all[b].Label)), iconClose, "", true
		}
	}
	return rows
}

func needOrder(x, y Need) int {
	return cmp.Or(x.Since.Compare(y.Since), cmp.Compare(x.Card.Number, y.Card.Number))
}

func (a *app) answeredPreview(ws, target string) (sdui.Node, bool) {
	for _, n := range a.answeredNeeds(ws) {
		c, ok := a.store.card(ws, n.ID)
		if !ok || a.cardTarget(ws, c.ID) != target {
			continue
		}
		b, _ := a.store.board(ws, c.Board)
		state, _ := a.stateLine(ws, b, c)
		var result sdui.Node
		switch {
		case c.State == stateWontDo:
			result = a.closedNode(ws, b, c, pageNeeds+"/bringBack/"+c.ID)
		case c.Kept != nil && c.Kept.Request == n.Closing:
			result = a.keptNode(ws, b, c)
		case n.Word == wordBroughtBack:
			result = sdui.StrongText("You brought this card back.")
		default:
			result = sdui.StrongText("You kept this card.")
		}
		return previewNode(n.Title, joinRow(a.boardLabel(ws, n.Label), state), result, target), true
	}
	return sdui.Node{}, false
}

func previewNode(title, state string, body sdui.Node, target string) sdui.Node {
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(needsOpenPrefix+target, labelOpenCard, "chevron.right"), actionOpenNeed), sdui.VariantGhost)
	return sdui.WithInset(sdui.WithGap(sdui.VStack(sdui.StrongText(title), sdui.MutedText(state), body, sdui.HStack(open)), 14), sdui.InsetPage)
}

func (a *app) closingRow(row *sdui.Item, b Board, e Entry, who string) bool {
	note := ""
	if e.Why != "" {
		note = a.noteWords(e.Why)
	}
	switch e.Text {
	case markSuggestedClosing:
		row.Label, row.Detail = stepLabel(b, e.Step)+keySeparator+markSuggestedClosing, e.Why
	case markWontDo:
		row.Label, row.Detail = who+" · closed it as won't do", note
	case markKept:
		row.Label, row.Detail = who+keySeparator+markKept+" "+stepLabel(b, e.Step), note
	case markBroughtBack:
		row.Label = who + " · brought it back"
	default:
		return false
	}
	row.Strong = true
	return true
}

func markIcon(text string) string {
	switch text {
	case markSuggestedClosing, markWontDo:
		return iconClose
	case markKept, markBroughtBack:
		return iconRestart
	}
	switch {
	case isDocMark(text):
		return docIcon
	case isTalkMark(text):
		return agentsapi.TalkIcon
	}
	return "flag"
}

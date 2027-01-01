package main

import (
	"cmp"
	"context"
	"errors"
	"strconv"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	noteLines = 6
	openKey   = "cmd+opt+o"

	readsDiff  = "reading the diff"
	sendsWords = "Sending"
)

func (a *app) gateDecisionPage(ctx context.Context, ws, ref string, older sdui.Node) sdui.Node {
	b, s, cards, picked, ok := a.gateOf(ws, ref)
	if !ok || a.watches() {
		return older
	}
	id := kindGate + ":" + ref
	_, q := pageQuery(ref)
	want := q.Get("card")
	if want == "" || want == picked.ID {
		if picked.ID == "" {
			return older
		}
		r, _ := a.openGateOf(ws, picked)
		return a.gateDecisionOf(ctx, ws, id, b, s, cards, picked, r, older)
	}
	c, ok := a.store.card(ws, want)
	if !ok {
		return older
	}
	at := c
	at.Step = s.ID
	p := gateHead(b, at)
	p.Key, p.Place = "left/"+c.ID, a.onlyDecide()
	p.Heading = a.gateQuestion(ws, b, at)
	p.Left = &sdui.DecisionLeft{ID: id + "/left", Label: "#" + cardNo(c) + " left this gate", Detail: "Now at " + titleOfStep(b, c.Step), Action: actionGateCard}
	d := a.stepContent(ctx, ws, b, c, s.ID)
	return sdui.DecisionPage(older.ID, p, older, sdui.VStack(gateBody(id, c.ID, s.ID, d, false, isFinal(s), a.gateSummary(ws, id, b, c, s.ID, false))...), sdui.HStack())
}

func gateHead(b Board, c Card) sdui.DecisionProps {
	return sdui.DecisionProps{Title: "#" + cardNo(c), Count: b.Title, Icon: "checkmark.seal", Tone: "warning", Crumb: cardTitle(c)}
}

func (a *app) gateDecisionOf(ctx context.Context, ws, id string, b Board, s Step, cards []Card, c Card, r Request, older sdui.Node) sdui.Node {
	p := gateHead(b, c)
	d := a.gateDecision(ctx, ws, b, c, r)
	ask, yes := a.gateAsk(ws, b, s, c, r), a.gateYes(ws, b, s, c, r)
	p.Key, p.Place, p.Icon, p.Heading = r.ID, ask.Who, ask.Icon, ask.Question
	p.Open = &sdui.DecisionLink{ID: id + "/card", Label: labelOpenCard, Action: actionGateCard, Key: openKey}
	buttons := a.gateButtons(ws, id, b, c, r, d, yes.Button, &p)
	lines, answers := yes.Lines, a.mayAnswerHere(ws, b, r)
	switch {
	case errors.Is(answers, errNeedsMerge):
		buttons = disabled(buttons)
		lines = append([]agentsapi.DecisionLine{{Text: errNeedsMerge.Error()}}, lines...)
	case answers != nil && p.Cancel == nil:
		buttons, lines, yes = nil, nil, gateYes{}
	}
	if a.forOther() {
		p.Tone = ""
	}
	if d.End != nil {
		if text := a.endsNote(ws, id, c, a.endOf(ws, b, c)); text != "" {
			lines = append([]agentsapi.DecisionLine{{Text: text, Tone: toneWarning}}, lines...)
		}
	}
	var body []sdui.Node
	for _, note := range ask.Notes {
		body = append(body, sdui.MutedText(note))
	}
	body = append(body, a.conditionNodes(lines)...)
	if p.Cancel == nil && !p.Typing {
		body = append(body, yes.then()...)
	}
	if note := r.talkNote(); note != "" {
		body = append(body, section(agentsapi.NoteBlock("#"+cardNo(c), note)...))
	}
	if n, ok := a.gateTalk(ws, id, b, c, r, false); ok {
		body = append(body, n)
	}
	votes, opinions := a.opinionsOf(ws, id, b, c, false).split()
	body = append(body, votes...)
	summary := a.gateSummary(ws, id, b, c, s.ID, false)
	if result, ok := a.resultNodes(ctx, b, s, c); ok {
		summary = []sdui.Node{section(result...)}
	}
	body = append(body, gateBody(id, c.ID, s.ID, d, a.hasFolder(c.ID), r.merges(s), summary)...)
	body = append(body, opinions...)
	if n, ok := a.gateWaits(ws, id, b, c, false); ok {
		body = append(body, n)
	}
	askOpen := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/askOpen", agentsapi.LabelAsk, ""), actionAskOpen), sdui.VariantSecondary)
	body = append(body, a.gatePages(ws, id, b, c, r, sdui.WithShortcut(askOpen, "q"), false))
	if len(cards) > 1 {
		body = append(body, a.queueNode(ws, id, b, s, cards, gatePage(b.ID, s.ID, c.ID)))
	}
	return sdui.DecisionPage(older.ID, p, older, sdui.VStack(body...), sdui.HStack(buttons...))
}

func gateBody(id, card, step string, d agentsapi.Decision, changes, merges bool, summary []sdui.Node) []sdui.Node {
	row := func(node, label, detail, icon, action string) sdui.Node {
		return sdui.WithDetail(sdui.WithFill(sdui.WithAction(sdui.Button(id+node, label, icon), action)), detail)
	}
	rows := func(nodes ...sdui.Node) []sdui.Node {
		if len(nodes) == 0 {
			return nil
		}
		return []sdui.Node{sdui.WithGap(sdui.VStack(nodes...), 0)}
	}
	var docs, approve, review []sdui.Node
	revision := revisionOf(card, step, d.Docs)
	for i, doc := range d.Docs {
		node := stepDocNode(revision, strconv.Itoa(i))
		docs = append(docs, row(node, doc.Title, doc.Rel, "doc.richtext", actionStepDoc))
		approve = append(approve, row(node, doc.Title, joinRow(labelToApprove, doc.Rel), "doc.richtext", actionStepDoc))
	}
	if d.Review && changes {
		diff := d.Diff
		if d.DiffPending {
			diff = readsDiff
		}
		review = append(review, row("/review", labelChanges, diff, "arrow.triangle.branch", actionChanges))
	}
	var body []sdui.Node
	if d.Note != "" {
		body = append(body, sdui.Text(d.Note))
	}
	return append(body, gateMaterial(merges, rows(approve...), rows(docs...), rows(review...), summary)...)
}

func (a *app) gateButtons(ws, id string, b Board, c Card, r Request, d agentsapi.Decision, label string, p *sdui.DecisionProps) []sdui.Node {
	button := func(node, label, action, key, variant string) sdui.Node {
		return sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+node, label, ""), action), variant), key)
	}
	send := func(node, label, action string) sdui.Node {
		return sdui.WithSending(sdui.WithForm(button("/form/"+node+"/"+r.ID, label, action, sendKey, sdui.VariantPrimary)), sendsWords)
	}
	form := func(types bool, rows ...sdui.Node) []sdui.Node {
		p.Cancel = &sdui.DecisionLink{ID: id + "/form/cancel", Label: "Cancel", Action: actionCloseForm}
		if types {
			p.Typing, p.NeedsAny = true, []string{id + notesNode}
		}
		return rows
	}
	notes := func(hint string) sdui.Node {
		return sdui.WithLines(sdui.TextField(id+notesNode, "", cmp.Or(hint, "Notes")), noteLines)
	}
	f := a.form(ws, id)
	switch {
	case f.Kind == formAsk:
		return form(true, append(d.Ask.Rows(id+runsNode, ""), sdui.WithMentions(notes(d.Ask.Hint), d.Ask.Mentions), send("ask", "Ask", actionAsk))...)
	case f.Kind == formAskRun && len(d.AskRuns) > 0:
		return form(false, append(a.askRunHead(ws, b, c, f.Step), agentsapi.RunChoice(id+runsNode, d.AskRuns), send("askRun", "Ask", actionAskRun))...)
	case f.Kind == formBack && len(d.BackSteps) > 0:
		rows := a.returnRows(ws, id, b, c, r, false)
		return form(true, append(rows, append(agentsapi.NoteField(notes(holderBack), r.backNote(f)), send("send", agentsapi.SendBack, actionSendBack))...)...)
	case f.Kind == formDiscuss:
		p.Typing = true
		return form(false, append(a.talkForm(ws, id, c, r, false).Rows(), send("discuss", agentsapi.LabelDiscuss, actionDiscuss))...)
	}
	yes := sdui.WithSending(button("/approve/"+r.ID, label, actionApprove, "a", sdui.VariantPrimary), "Approving")
	out := a.approveAndTalk(ws, id, c, yes, sdui.WithShortcut)
	if len(d.BackSteps) > 0 {
		out = append(out, button("/backOpen", agentsapi.SendBack, actionBackOpen, "b", sdui.VariantSecondary))
	}
	return out
}

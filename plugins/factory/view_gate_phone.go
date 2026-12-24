package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
)

const (
	noteLines  = 6
	openKey    = "cmd+opt+o"
	onYourMac  = "on your Mac"
	openOnMac  = "now open " + onYourMac
	readsDiff  = "reading the diff…"
	sendsWords = "Sending…"
)

func (a *app) gateDecisionPage(ctx context.Context, ws, ref string, older sdui.Node) sdui.Node {
	b, s, cards, picked, ok := a.gateOf(ws, ref)
	if !ok || a.watches() || a.stoppedHere(ws, b.ID) {
		return older
	}
	id := kindGate + ":" + ref
	_, q := pageQuery(ref)
	want := cmp.Or(q.Get("card"), a.shownCard(ws, id))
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
	p.Heading = a.needQuestion(ws, b, at, nil, agentsapi.DecideGate, "")
	p.Left = &sdui.DecisionLeft{ID: id + "/left", Label: "#" + cardNo(c) + " left this gate", Detail: "Now at " + titleOfStep(b, c.Step), Action: actionGateCard}
	d := a.stepContent(ctx, ws, b, c, s.ID)
	return sdui.DecisionPage(older.ID, p, older, sdui.VStack(gateBody(a.editors.State(), id, c.ID, d)...), sdui.HStack())
}

func gateHead(b Board, c Card) sdui.DecisionProps {
	return sdui.DecisionProps{Title: "#" + cardNo(c), Count: b.Title, Icon: "checkmark.seal", Tone: "warning", Crumb: cardTitle(c)}
}

func (a *app) gateDecisionOf(ctx context.Context, ws, id string, b Board, s Step, cards []Card, c Card, r Request, older sdui.Node) sdui.Node {
	p := gateHead(b, c)
	d := a.gateDecision(ctx, ws, b, c, r)
	words := a.waitWords(ws, b, c, r)
	p.Key, p.Since, p.Place = r.ID, r.Created, words.onPage()
	if d.Timed {
		p.Place = d.Who
		if !isCommittee(r.To) {
			p.Notice = words.Badge
		}
	}
	if vote := voteLine(b, s, c); vote != "" {
		d.Why = vote
		if s.Gate.Fallback != nil && !d.Timed {
			d.Why += " " + words.Line
		}
	}
	p.Open = &sdui.DecisionLink{ID: id + "/card", Label: "Open the card", Action: actionGateCard, Key: openKey}
	p.Heading = a.needQuestion(ws, b, c, a.store.requestsOf(ws, c.ID), d.Kind, "")
	if d.End != nil {
		if text := a.endsNote(ws, id, c, a.endOf(ws, b, c)); text != "" {
			d.End.Lines = append([]agentsapi.DecisionLine{{Text: text, Tone: toneWarning}}, d.End.Lines...)
		}
	}
	result, ok := a.resultNodes(ctx, b, s, c)
	if ok {
		d.Summary = ""
	}
	votes, opinions := a.opinionsOf(ws, id, b, c, false).split()
	if n, ok := a.gateTalk(ws, id, b, c, r, false); ok {
		votes = append([]sdui.Node{n}, votes...)
	}
	if note := r.talkNote(); note != "" {
		votes = append([]sdui.Node{section(agentsapi.NoteBlock("#"+cardNo(c), note)...)}, votes...)
	}
	if r.discussed() {
		votes = append([]sdui.Node{sdui.Text(a.talkOpenLine(r))}, votes...)
	}
	body := gateBody(a.editors.State(), id, c.ID, d, votes...)
	if ok {
		body = append(body, section(result...))
	}
	if n, ok := a.gateWaits(ws, id, b, c, false); ok {
		body = append(body, n)
	}
	body = append(body, opinions...)
	if c.Text != "" {
		body = append(body, section(sdui.MutedText("The card"), foldedText(c)))
	}
	body = append(body, a.threadTail(ws, id, b, c, sdui.MutedText("Thread")))
	if len(cards) > 1 {
		body = append(body, section(sdui.MutedText(fmt.Sprintf("%d at this gate · oldest first", len(cards))), a.gateQueue(ws, id, b, s, cards, gatePage(b.ID, s.ID, c.ID))))
	}
	return sdui.DecisionPage(older.ID, p, older, sdui.VStack(body...), sdui.HStack(a.gateButtons(ws, id, b, c, r, d, &p)...))
}

func gateBody(st editorapi.State, id, card string, d agentsapi.Decision, said ...sdui.Node) []sdui.Node {
	var body []sdui.Node
	if d.Why != "" {
		body = append(body, sdui.Text(d.Why))
	}
	if d.End != nil {
		for _, l := range d.End.Lines {
			line := sdui.MutedText(l.Text)
			if l.Tone != "" {
				line = sdui.WithTone(sdui.Text(l.Text), l.Tone)
			}
			body = append(body, line)
		}
	}
	body = append(body, said...)
	var rows []sdui.Node
	row := func(node, label, detail, icon, action string) {
		rows = append(rows, sdui.WithDetail(sdui.WithFill(sdui.WithAction(sdui.Button(id+node, label, icon), action)), detail))
	}
	for i, doc := range d.Docs {
		row("/doc/"+strconv.Itoa(i), doc.Title, doc.Rel, "doc.richtext", actionStepDoc)
	}
	if label, _, ok := st.ReviewLabel("Review changes"); ok && d.Review {
		diff := d.Diff
		if d.DiffPending {
			diff = readsDiff
		}
		if diff != "" {
			diff += keySeparator
		}
		where := onYourMac
		if slices.Contains(st.ToolCards, card) {
			where = openOnMac
		}
		row("/review", label, diff+where, "arrow.triangle.branch", actionReview)
	}
	if len(rows) > 0 {
		body = append(body, sdui.WithGap(sdui.VStack(rows...), 0))
	}
	if d.Note != "" {
		body = append(body, sdui.Text(d.Note))
	}
	if d.Summary != "" {
		body = append(body, section(sdui.MutedText(d.SummaryBy), sdui.Markdown(d.Summary)))
	}
	return body
}

func (a *app) gateButtons(ws, id string, b Board, c Card, r Request, d agentsapi.Decision, p *sdui.DecisionProps) []sdui.Node {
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
		return form(true, append(d.Ask.Rows(id+runsNode, ""), notes(d.Ask.Hint), send("ask", "Ask", actionAsk))...)
	case f.Kind == formAskRun && len(d.AskRuns) > 0:
		return form(false, append(a.askRunHead(ws, b, c, f.Step), agentsapi.RunChoice(id+runsNode, d.AskRuns), send("askRun", "Ask", actionAskRun))...)
	case f.Kind == formBack && len(d.BackSteps) > 0:
		rows := a.returnRows(ws, id, b, c, r)
		return form(true, append(rows, append(agentsapi.NoteField(notes(""), f.Note), send("send", agentsapi.SendBack, actionSendBack))...)...)
	case f.Kind == formDiscuss:
		p.Typing = true
		return form(false, append(a.talkForm(ws, id, c, r, false).Rows(), send("discuss", agentsapi.LabelDiscuss, actionDiscuss))...)
	}
	approve, mark := "Approve #"+cardNo(c), ""
	if d.End != nil {
		approve, mark = cmp.Or(d.End.Approve, approve), d.End.Shown
	}
	yes := sdui.WithSending(button("/approve/"+r.ID, approve, actionApprove+agentsapi.ApproveMark(mark, r.noteRev()), "a", sdui.VariantPrimary), "Approving…")
	out := append(a.approveAndTalk(ws, id, c, yes, sdui.WithShortcut), button("/askOpen", agentsapi.LabelAsk, actionAskOpen, "q", sdui.VariantSecondary))
	if len(d.BackSteps) > 0 {
		out = append(out, button("/backOpen", agentsapi.SendBack, actionBackOpen, "b", sdui.VariantSecondary))
	}
	return out
}

package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	gateNotes = "/form/notes"
	gateSteps = "/form/steps"

	noteLines  = 6
	openKey    = "cmd+opt+o"
	askGateKey = "opt+return"
	onYourMac  = "on your Mac"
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
	return sdui.DecisionPage(older.ID, p, older, sdui.VStack(gateBody(id, d)...), sdui.HStack())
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
	body := gateBody(id, d)
	body = slices.Insert(body, min(1, len(body)), votes...)
	if ok {
		body = append(body, section(result...))
	}
	body = append(body, opinions...)
	if c.Text != "" {
		body = append(body, section(sdui.MutedText("The card"), foldedText(c)))
	}
	body = append(body, a.threadTail(ws, id, b, c, sdui.MutedText("Thread")))
	if len(cards) > 1 {
		body = append(body, section(sdui.MutedText(fmt.Sprintf("%d at this gate · oldest first", len(cards))), a.gateQueue(ws, id, b, s, cards, gatePage(b.ID, s.ID, c.ID))))
	}
	return sdui.DecisionPage(older.ID, p, older, sdui.VStack(body...), sdui.HStack(a.gateButtons(ws, id, c, r, d, voteAsk(b, s, c), &p)...))
}

func gateBody(id string, d agentsapi.Decision) []sdui.Node {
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
	var rows []sdui.Node
	row := func(node, label, detail, icon, action string) {
		rows = append(rows, sdui.WithDetail(sdui.WithFill(sdui.WithAction(sdui.Button(id+node, label, icon), action)), detail))
	}
	for i, doc := range d.Docs {
		row("/doc/"+strconv.Itoa(i), doc.Title, doc.Rel, "doc.richtext", actionStepDoc)
	}
	if d.Review {
		diff := d.Diff
		if d.DiffPending {
			diff = readsDiff
		}
		if diff != "" {
			diff += keySeparator
		}
		row("/review", "Review changes", diff+onYourMac, "arrow.triangle.branch", actionReview)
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

func (a *app) gateButtons(ws, id string, c Card, r Request, d agentsapi.Decision, against string, p *sdui.DecisionProps) []sdui.Node {
	button := func(node, label, action, key, variant string) sdui.Node {
		return sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+node, label, ""), action), variant), key)
	}
	f := a.form(ws, id)
	if f.Kind == "" || f.Kind == formBack && len(d.BackSteps) == 0 {
		approve, yes := "Approve #"+cardNo(c), actionApprove
		if d.End != nil {
			approve, yes = cmp.Or(d.End.Approve, approve), approveShown+d.End.Shown
		}
		out := []sdui.Node{
			sdui.WithSending(button("/approve/"+r.ID, approve, yes, "a", sdui.VariantPrimary), "Approving…"),
			button("/askOpen", "Ask or revise…", actionAskOpen, "q", sdui.VariantSecondary),
		}
		if len(d.BackSteps) > 0 {
			out = append(out, button("/backOpen", "Send back to…", actionBackOpen, "b", sdui.VariantSecondary))
		}
		return out
	}
	p.Typing, p.NeedsAny = true, []string{id + gateNotes}
	p.Cancel = &sdui.DecisionLink{ID: id + "/form/cancel", Label: "Cancel", Action: actionCloseForm}
	send := func(node, label, action, key, variant string) sdui.Node {
		return sdui.WithSending(sdui.WithForm(button("/form/"+node+"/"+r.ID, label, action, key, variant)), sendsWords)
	}
	notes := sdui.WithLines(sdui.TextField(id+gateNotes, "", "Notes"), noteLines)
	if f.Kind == formAsk {
		out := []sdui.Node{sdui.StrongText("Ask or revise"), notes}
		if against != "" {
			out = append(out, sdui.MutedText(against))
		}
		return append(out,
			sdui.WithDetail(send("ask", "Ask", actionAsk, askGateKey, sdui.VariantSecondary), "the gate stays open"),
			sdui.WithDetail(send("revise", "Revise", actionRevise, sendKey, sdui.VariantPrimary), "new round with your notes"),
		)
	}
	back := send("send", "Send back", actionSendBack, sendKey, sdui.VariantPrimary)
	if len(d.BackSteps) == 1 {
		return []sdui.Node{sdui.StrongText("Send back to " + d.BackSteps[0].Title), notes, back}
	}
	steps := sdui.ChoiceProps{Style: "radio", Options: make([]sdui.ChoiceOption, 0, len(d.BackSteps))}
	on := max(0, slices.IndexFunc(d.BackSteps, func(st agentsapi.DecisionStep) bool { return st.ID == f.Step }))
	for i, st := range d.BackSteps {
		steps.Options = append(steps.Options, sdui.ChoiceOption{Value: st.ID, Label: st.Title, On: i == on})
	}
	return []sdui.Node{sdui.StrongText("Send back to…"), sdui.Choice(id+gateSteps, steps), notes, back}
}

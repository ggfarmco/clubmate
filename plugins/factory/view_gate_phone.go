package main

import (
	"cmp"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	noteLines = 6
	openKey   = "cmd+opt+o"

	readsDiff  = "reading the diff"
	sendsWords = "Sending"
)

// gateButtons are the rows of the form that is open at a gate, which the phone draws in the place of the buttons.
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
	return nil
}

package main

import (
	"cmp"
	"strings"

	"clubmate/pkg/sdui"
)

const lineGap = 8

func lineNode(id string, w lineWords, mac bool) sdui.Node {
	icon := sdui.Icon(w.Icon)
	if w.Tone != "" {
		icon = sdui.WithTone(icon, w.Tone)
	}
	if !mac && w.Button != "" {
		return sdui.WithAction(sdui.List(id+"/session", []sdui.Item{{ID: "session", Label: w.Text, Icon: w.Icon, Tone: w.Tone, Caption: joinRow(w.Detail, strings.Replace(w.Button, lineShow, lineOpen, 1))}}, ""), actionAgents)
	}
	children := []sdui.Node{icon, sdui.StrongText(w.Text)}
	if w.Detail != "" {
		children = append(children, sdui.WithLines(sdui.MutedText(strings.TrimPrefix(keySeparator, " ")+w.Detail), 1))
	}
	if w.Button == "" {
		return sdui.WithGap(sdui.HStack(children...), lineGap)
	}
	button := sdui.WithHint(sdui.WithAction(sdui.Button(id+"/session", w.Button, ""), actionAgents), "cmd+b")
	if w.Primary {
		button = sdui.WithVariant(sdui.WithClientAction(button, sdui.ClientShowChat), sdui.VariantPrimary)
	} else {
		button = sdui.WithShownLabel(sdui.WithClientAction(button, sdui.ClientToggleChat), lineHide)
	}
	return sdui.WithGap(sdui.HStack(append(children, sdui.Spacer(), button)...), lineGap)
}

func withPhrase(line sdui.Node, phrase string, mac bool) sdui.Node {
	switch {
	case phrase == "":
		return line
	case mac:
		return sdui.WithGap(sdui.VStack(line, sdui.Text(phrase)), lineGap)
	}
	return sdui.WithGap(sdui.VStack(line, sdui.MutedText(phrase)), lineGap)
}

func (a *app) lineOf(ws string, b Board, c Card) lineInput {
	in := lineInput{State: c.State, Why: c.Why, Waits: c.Waits, Remote: a.watches(), Now: a.now()}
	if a.forOther() {
		in.Whom = a.whom()
	}
	if c.Where != "" && c.Where != whereLocal {
		in.Mac = c.Where
	}
	if s, ok := stuckOf(c); ok {
		in.Why = s.words(c).State
	}
	cl, claimed := a.store.claim(ws, c.ID)
	in.Parts = a.partsWords(ws, b, c)
	if claimed && c.State == stateWorking {
		in.Since = cl.At
	}
	step := c.Step
	if s, ok := a.exec.CardSession(c.ID); ok && c.State != stateParts {
		in.Session = &s
		switch past, ok := a.store.pastRun(ws, c.ID, s.Run); {
		case !s.Needs:
		case claimed && cl.Run == s.Run:
			step = cl.Step
		case ok:
			step = past.Step
		}
	}
	in.Step, in.Role = lineStep(b, step)
	if c.LimitBack != nil {
		in.Back = *c.LimitBack
	}
	if c.Landing != nil {
		in.Commit = c.Landing.Commit
	}
	if c.State == stateWontDo {
		in.Why = cmp.Or(endStates[endedWhy(c)], "Won't do")
	}
	if words, ok := a.prWords(b, c); ok {
		in.PR = &words
	}
	if r, ok := a.waitingRequest(ws, c); ok {
		in.Since, in.Closing = r.Created, r.Kind == requestClose
		if w := a.waitWords(ws, b, c, r); w.Timed || r.Kind == requestGate {
			in.Wait = w.onPage()
		}
	}
	return in
}

func lineStep(b Board, id string) (step, role string) {
	s, _ := stepOf(b, id)
	role = roleTitle(b, s)
	same := 0
	for _, other := range b.Steps {
		if other.Role == s.Role {
			same++
		}
	}
	if same > 1 {
		return cmp.Or(s.Title, role), role
	}
	return role, role
}

func (a *app) cardLineKeys(ws, page, ref string) string {
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	switch form := a.form(ws, page).Kind; {
	case form == formStop:
		return stopKeyLine
	case !ok || form != "":
		return cardKeyLine
	case c.Part != nil:
		return a.partKeyLine(ws, c)
	case mayBringBack(c):
		return closedKeyLine
	case closed(c.State):
		return endedKeyLine
	}
	switch c.State {
	case stateWaitsForApproval:
		return "↩ open to approve · Esc back"
	case stateAsksYou:
		if _, closing := a.closingOf(ws, c.ID); closing {
			return closingKeyLine
		}
		if q, ok := a.cardQuestion(ws, c.ID); ok {
			return questionKeyLine(q)
		}
	}
	b, _ := a.store.board(ws, c.Board)
	if v, ok := a.partsNode(ws, cardPage(ref), b, c, q, true); ok {
		return v.line()
	}
	return cardKeyLine
}

func questionKeyLine(q Request) string {
	v := questionView{form: q.Form, mac: true}
	switch {
	case v.typed():
		return "⌘↩ send · Esc back"
	case !q.onCard():
		return cardKeyLine
	case v.typesFirst() != "" && !v.several():
		return "⌘↩ send · Esc back"
	case v.tapped():
		return "⌥1–9 answer · Esc back"
	case v.several():
		return "⌥1–9 pick · N next · ⌘↩ send · Esc back"
	}
	return "⌥1–9 pick · ⌘↩ send · Esc back"
}

func gateHeading(b Board, c Card) string {
	s, _ := stepOf(b, c.Step)
	if isFinal(s) {
		return "Merge into " + landsIn(c, b) + "?"
	}
	return "Approve " + cmp.Or(s.Title, s.ID) + "?"
}

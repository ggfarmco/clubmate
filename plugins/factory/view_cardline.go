package main

import (
	"cmp"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	lineGap         = 8
	lineDetailLines = 6
)

func lineNode(id string, w lineWords, live string, mac bool, acts ...sdui.Node) sdui.Node {
	var nodes []sdui.Node
	icon := w.Icon
	if ring, ok := lineRing(id, w, mac); ok {
		icon = ""
		nodes = append(nodes, sdui.WithGap(sdui.HStack(ring, sdui.StrongText(w.Text)), lineGap))
	} else {
		nodes = append(nodes, sdui.StrongText(w.Text))
	}
	if w.Detail != "" {
		nodes = append(nodes, sdui.WithLines(sdui.MutedText(w.Detail), lineDetailLines))
	}
	if live != "" {
		nodes = append(nodes, sdui.MutedText(live))
	}
	if w.Primary {
		button := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/session", strings.Replace(w.Button, lineShow, lineOpen, 1), ""), actionAgents), sdui.VariantPrimary)
		if mac {
			button = sdui.WithClientAction(button, sdui.ClientShowChat)
		}
		acts = append([]sdui.Node{button}, acts...)
	}
	if len(acts) > 0 {
		row := sdui.WithGap(sdui.HStack(acts...), buttonGap)
		if len(acts) > 2 {
			row = sdui.WithWrap(row)
		}
		nodes = append(nodes, row)
	}
	return sdui.Card(w.Tone, icon, nodes...)
}

func lineRing(id string, w lineWords, mac bool) (sdui.Node, bool) {
	if w.Total <= 0 || !mac {
		return sdui.Node{}, false
	}
	return sdui.WithCountdown(sdui.Progress(id+"/ring", 0, int(w.Total.Milliseconds()), w.Tone), w.Until, w.Total), true
}

func askCard(id string, w lineWords, mac bool, node sdui.Node) sdui.Node {
	since := sdui.MutedText(joinRow(w.Text, w.Detail))
	if w.Tone != "" {
		since = sdui.WithTone(sdui.Text(joinRow(w.Text, w.Detail)), w.Tone)
	}
	if ring, ok := lineRing(id, w, mac); ok {
		since = sdui.WithGap(sdui.HStack(ring, since), lineGap)
	}
	return sdui.Card(w.Tone, "", since, node)
}

func sessionToggle(id string, w lineWords, past bool) (sdui.Node, bool) {
	if w.Button == "" || w.Primary {
		return sdui.Node{}, false
	}
	button := sdui.WithClientAction(sdui.WithAction(sdui.Button(id+"/session", w.Button, "bubble.left.and.text.bubble.right"), actionAgents), sdui.ClientToggleChat)
	if past {
		return button, true
	}
	return sdui.WithShownLabel(button, lineHide), true
}

func (a *app) lineOf(ws string, b Board, c Card) lineInput {
	in := lineInput{State: c.State, Why: shownWhy(c.Why), Waits: c.Waits, Remote: a.watches(), Now: a.now()}
	if len(c.WaitsFor) > 0 {
		in.Waits, in.Listed = pageWaits(c.WaitsFor), true
	}
	if a.forOther() {
		in.Whom = a.whom()
	}
	if c.Where != "" && c.Where != whereLocal {
		in.Mac = c.Where
	}
	if s, ok := stuckOf(c); ok {
		in.Why = s.words(c).State
	}
	asked, isAsked := a.waitingRequest(ws, c)
	in.Closing = isAsked && asked.Kind == requestClose
	step := c.Step
	if isAsked && asked.Kind == requestQuestion {
		step = a.stepOfRun(ws, c, asked.Run)
	}
	in.Step, in.Role = lineStep(b, step)
	if _, ok := a.expertAsks(ws, c); ok {
		in.State, in.Role = stateAsksYou, c.expertOf(asked.Run)
	}
	cl, claimed := a.store.claim(ws, c.ID)
	in.Parts = a.partsWords(ws, b, c)
	if claimed && c.State == stateWorking {
		in.Since = cl.At
	}
	talk, talks := a.openTalkOf(ws, c)
	if s, ok := a.exec.CardSession(c.ID); ok && c.State != stateParts {
		in.Session = &s
		in.Of.Step, in.Of.Role = lineStep(b, a.stepOfRun(ws, c, s.Run))
		if k := c.atWork(); k != nil {
			if seat := k.seatOf(s.Run); seat != nil {
				in.Of = lineOwner{Step: seat.Name(), Role: seat.Name()}
			}
		}
		in.Aside = s.Needs && s.Kind == pendingQuestion && !closed(c.State) && (in.State != stateAsksYou || in.Closing) && !(talks && talk.Discuss.Run == s.Run)
	}
	if w, run, ok := a.docOnCard(ws, c); ok {
		_, role := lineStep(b, a.stepOfRun(ws, c, run))
		in.Doc, in.Role = &w, cmp.Or(c.expertOf(run), role)
	}
	if talks {
		_, words := a.needTalk(talk)
		in.Talk = &lineTalk{Words: words, At: talk.Discuss.At, Timer: talk.Fallback != nil}
	}
	if people, asks := a.waitedPeople(ws, c), a.stepAsks(ws, c); len(people) > 0 && len(asks) > 0 {
		in.People, in.Asked = people, asks[0].Created
	}
	in.Vote = c.voteReturn()
	if !a.asksNow(ws, c) {
		in.Council = a.councilWords(b, c)
	}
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
	if in.Parts == nil || in.Parts.Tone == "" {
		in.Held = a.heldLine(ws, b, c, in.Step)
	}
	if isAsked && !asked.GivenBack {
		in.Since = asked.Created
		if w := a.waitWords(ws, b, c, asked); w.Timed || asked.Kind == requestGate {
			in.Wait = w.onPage()
		}
	}
	return in
}

func (a *app) stepOfRun(ws string, c Card, run string) string {
	if cl, ok := a.store.claim(ws, c.ID); ok && cl.Run == run {
		return cl.Step
	}
	past, _ := a.store.pastRun(ws, c.ID, run)
	return cmp.Or(past.Step, c.Step)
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

func answerKeyed(q Request) answerKeyFacts {
	v := questionView{form: q.Form, mac: true}
	out := answerKeyFacts{Doc: q.asksInDoc()}
	switch {
	case v.typed():
		out.Send = true
	case q.Form.Elsewhere, !q.takesKeys():
	case v.typesFirst() != "" && !v.several():
		out.Send = true
	default:
		out.Pick, out.Next, out.Send = true, v.several(), true
	}
	return out
}

func gateHeading(b Board, c Card) string {
	s, _ := stepOf(b, c.Step)
	if isFinal(s) {
		return "Merge into " + landsIn(c, b) + "?"
	}
	return "Approve " + cmp.Or(s.Title, s.ID) + "?"
}

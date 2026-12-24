package main

import (
	"cmp"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/factoryapi"
)

const lineGap = 8

func lineNode(id string, w lineWords, mac, past bool, acts ...sdui.Node) sdui.Node {
	if !mac && w.Stacked {
		words := []sdui.Node{sdui.StrongText(w.Text), sdui.MutedText(w.Detail)}
		if w.Button != "" {
			acts = append(slices.Clone(acts), sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/session", lineOpen, ""), actionAgents), sdui.VariantSecondary))
		}
		return sdui.Card(w.Tone, w.Icon, append(words, acts...)...)
	}
	icon := sdui.Icon(w.Icon)
	if w.Tone != "" {
		icon = sdui.WithTone(icon, w.Tone)
	}
	if !mac && (w.Button != "" || w.Detail != "") {
		row := sdui.List(id+"/session", []sdui.Item{{ID: "session", Label: w.Text, Icon: w.Icon, Tone: w.Tone, Caption: joinRow(w.Detail, strings.Replace(w.Button, lineShow, lineOpen, 1))}}, "")
		if w.Button == "" {
			return row
		}
		return sdui.WithAction(row, actionAgents)
	}
	if w.Total > 0 && mac {
		icon = sdui.WithCountdown(sdui.Progress(id+"/ring", 0, int(w.Total.Milliseconds()), w.Tone), w.Until, w.Total)
	}
	children := []sdui.Node{icon, sdui.StrongText(w.Text)}
	if w.Detail != "" {
		children = append(children, sdui.WithLines(sdui.MutedText(strings.TrimPrefix(keySeparator, " ")+w.Detail), 1))
	}
	if len(acts) > 0 {
		children = append(append(children, sdui.Spacer()), acts...)
	}
	if w.Button == "" {
		return sdui.WithGap(sdui.HStack(children...), lineGap)
	}
	if len(acts) == 0 {
		children = append(children, sdui.Spacer())
	}
	button := sdui.WithHint(sdui.WithAction(sdui.Button(id+"/session", w.Button, ""), actionAgents), "cmd+b")
	if w.Primary {
		button = sdui.WithVariant(sdui.WithClientAction(button, sdui.ClientShowChat), sdui.VariantPrimary)
	} else if past {
		button = sdui.WithClientAction(button, sdui.ClientToggleChat)
	} else {
		button = sdui.WithShownLabel(sdui.WithClientAction(button, sdui.ClientToggleChat), lineHide)
	}
	return sdui.WithGap(sdui.HStack(append(children, button)...), lineGap)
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
	if q, ok := a.expertAsks(ws, c); ok {
		in.State, in.Role = stateAsksYou, c.atWork().seatOf(q.Run).Name()
	}
	if k := c.atWork(); k != nil && in.Session != nil && in.Session.Needs {
		if s := k.seatOf(in.Session.Run); s != nil {
			in.Step, in.Role = s.Name(), s.Name()
		}
	}
	if w, run, ok := a.docOnCard(ws, c); ok {
		in.Doc = &w
		if !in.Session.blocked() {
			in.Role = cmp.Or(c.expertOf(run), in.Role)
		}
	}
	if r, ok := a.openTalkOf(ws, c); ok {
		_, words := a.needTalk(r)
		in.Talk = &lineTalk{Words: words, At: r.Discuss.At, Timer: r.Fallback != nil}
	}
	in.Council, in.Vote = a.councilWords(ws, b, c), c.voteReturn()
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
	if ok && q.Get(paramAt) != "" {
		return threadAtLine
	}
	page = factoryapi.WithSession(page, "")
	line := a.cardStateKeys(ws, page, ref)
	if !ok || a.form(ws, page).Kind != "" {
		return line
	}
	b, _ := a.store.board(ws, c.Board)
	if len(a.opinionsOf(ws, page, b, c, true).picks) > 0 || strings.Contains(line, "j k ") {
		return line
	}
	rows := a.blocksOf(ws, page, b, c, q.Get(queryAll) == allPlaces, true)
	if len(rows.stops) == 0 {
		return line
	}
	return withRowKeys(line, slices.Contains(rows.stops, rows.at), c.State == stateWaitsForApproval)
}

func (a *app) cardStateKeys(ws, page, ref string) string {
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	page = factoryapi.WithSession(page, "")
	switch form := a.waitForm(ws, page, c, q).Kind; {
	case form == formWaits || form == formWait && a.waitForm(ws, page, c, q).At != "":
		return saveKeyLine
	case form == formWait:
		return pickKeyLine
	case form == formAttach:
		return attachKeyLine
	case form == formStop:
		return stopKeyLine
	case form == formAskRun:
		return askRunKeyLine
	case form == formDiscuss:
		return discussLine
	case form == formWithout:
		return withoutLine
	case form == formReview:
		return a.talkKeys(ws, c, reviewKeyLine)
	case !ok || form != "":
		return cardKeyLine
	case c.Part != nil:
		return a.partKeyLine(ws, c)
	case mayBringBack(c):
		return closedKeyLine
	case closed(c.State):
		return endedKeyLine
	}
	b, _ := a.store.board(ws, c.Board)
	v := a.opinionsOf(ws, page, b, c, true)
	w, _, asksInDoc := a.docOnCard(ws, c)
	switch {
	case len(v.picks) > 0:
		return v.line()
	case asksInDoc:
		return docKeyLine(w.State)
	case c.State == stateWaitsForApproval:
		const approve = "↩ open to approve"
		switch r, ok := a.talkGate(ws, c); {
		case !ok:
			return approve + " · Esc back"
		case r.discussed():
			return joinRow(talkKeyWord(r), approve, cardKeyLine)
		default:
			return joinRow(approve, talkKeyWord(r), cardKeyLine)
		}
	case c.State == stateAsksYou:
		if _, closing := a.closingOf(ws, c.ID); closing {
			return closingKeyLine
		}
		if q, ok := a.cardQuestion(ws, c.ID); ok {
			return questionKeyLine(q)
		}
	}
	if v, ok := a.partsNode(ws, cardPage(ref), b, c, q, true); ok {
		return v.line()
	}
	return cardKeyLine
}

func questionKeyLine(q Request) string {
	if keys := questionKeys(q); keys != "" {
		return keys + " · Esc back"
	}
	return cardKeyLine
}

func questionKeys(q Request) string {
	keys := answerKeys(q)
	if q.asksInDoc() {
		keys = joinRow(keys, "⌥D ask in a doc")
	}
	return keys
}

func answerKeys(q Request) string {
	v := questionView{form: q.Form, mac: true}
	switch {
	case v.typed():
		return "⌘↩ send"
	case !q.onCard():
		return ""
	case v.typesFirst() != "" && !v.several():
		return "⌘↩ send"
	case v.tapped():
		return "⌥1–9 answer"
	case v.several():
		return "⌥1–9 pick · N next · ⌘↩ send"
	}
	return "⌥1–9 pick · ⌘↩ send"
}

func gateHeading(b Board, c Card) string {
	s, _ := stepOf(b, c.Step)
	if isFinal(s) {
		return "Merge into " + landsIn(c, b) + "?"
	}
	return "Approve " + cmp.Or(s.Title, s.ID) + "?"
}

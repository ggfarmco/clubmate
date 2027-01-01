package main

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionDiscussOpen = "discussOpen"
	actionDiscuss     = "discuss"
	actionTalkOpen    = "talkOpen"
	actionTalkChat    = "talkChat"

	formDiscuss = "discuss"
	aboutNode   = "/form/about"
)

func (a *app) talkGate(ws string, c Card) (Request, bool) {
	if c.State != stateWaitsForApproval {
		return Request{}, false
	}
	r, ok := a.openGateOf(ws, c)
	return r, ok && talkOpenable(c, r)
}

func (a *app) openTalkOf(ws string, c Card) (Request, bool) {
	r, ok := a.talkGate(ws, c)
	return r, ok && r.discussed()
}

func (a *app) needTalk(r Request) (agentsapi.NeedTalk, string) {
	now, _ := a.exec.Talk(r.Discuss.Run)
	state := r.Discuss.state(now)
	return agentsapi.NeedTalk{Session: now.Session, State: state, Since: cmp.Or(now.Since, r.Discuss.At)}, talkWords(r.Discuss.Agent, state)
}

func (a *app) talkCaption(r Request) string {
	talk, words := a.needTalk(r)
	return talk.Words(words, a.now())
}

func (a *app) talkOpenLine(r Request) string {
	_, words := a.needTalk(r)
	return agentsapi.TalkOpen(r.Discuss.At, a.now()) + keySeparator + words
}

func (a *app) hasTalks(ws string) bool {
	for _, r := range a.store.allRequests(ws) {
		if r.discussed() {
			return true
		}
	}
	return false
}

func (a *app) talkButton(ws, id string, c Card) (sdui.Node, bool) {
	r, ok := a.talkGate(ws, c)
	if !ok || a.form(ws, id).Kind == formDiscuss {
		return sdui.Node{}, false
	}
	label, icon, action, variant := agentsapi.LabelDiscuss, "", actionDiscussOpen, sdui.VariantSecondary
	if r.discussed() {
		label, icon, action, variant = agentsapi.LabelTalk, agentsapi.TalkIcon, actionTalkOpen, sdui.VariantPrimary
	}
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id+talkSuffix(r), label, icon), action), variant), true
}

func talkSuffix(r Request) string {
	if r.discussed() {
		return "/" + actionTalkOpen + "/" + r.ID
	}
	return "/" + actionDiscussOpen + "/" + r.ID
}

func (a *app) talkKeyed(ws string, c Card) talkKeyFacts {
	r, ok := a.talkGate(ws, c)
	if !ok {
		return talkKeyFacts{}
	}
	return talkKeyFacts{Node: talkSuffix(r), Open: r.discussed()}
}

func (a *app) approveAndTalk(ws, id string, c Card, approve sdui.Node, keyed func(sdui.Node, string) sdui.Node) []sdui.Node {
	talk, ok := a.talkButton(ws, id, c)
	if ok && keyed != nil {
		talk = keyed(talk, agentsapi.DiscussKey)
	}
	switch r, _ := a.talkGate(ws, c); {
	case !ok:
		return []sdui.Node{approve}
	case r.discussed():
		return []sdui.Node{talk, sdui.WithVariant(approve, sdui.VariantSecondary)}
	}
	return []sdui.Node{approve, talk}
}

func sideBySide(mac bool, buttons ...sdui.Node) sdui.Node {
	if mac {
		return sdui.WithGap(sdui.HStack(buttons...), buttonGap)
	}
	for i := range buttons {
		buttons[i] = sdui.HStack(sdui.WithFill(buttons[i]))
	}
	return sdui.WithGap(sdui.VStack(buttons...), buttonGap)
}

func (r Request) noteRev() int {
	if !r.discussed() {
		return 0
	}
	return r.Discuss.Rev
}

func (r Request) talkNote() string {
	if !r.discussed() {
		return ""
	}
	return r.Discuss.Note
}

func (a *app) dropTalkForm(ws, id string, c Card) {
	if a.form(ws, id).Kind != formDiscuss {
		return
	}
	r, ok := a.talkGate(ws, c)
	if ok && r.discussed() {
		_, ok = a.talks.Load(r.Discuss.Run)
	}
	if !ok {
		a.setForm(ws, id, pageForm{})
	}
}

func (a *app) backForm(ws string, b Board, c Card, request string) pageForm {
	f := pageForm{Kind: formBack}
	r, ok := a.store.request(ws, request)
	if !ok || r.noteRev() == 0 {
		return f
	}
	f.Rev = r.Discuss.Rev
	places := a.returnsOf(ws, b, c, r.Step, true)
	f.Step, f.Level = agentsapi.ReturnTo(places.Main, places.Earlier, r.Discuss.Next)
	return f
}

func (r Request) backNote(f pageForm) string {
	if f.Rev == 0 || f.Rev != r.noteRev() {
		return ""
	}
	return r.talkNote()
}

func (a *app) staleNote(ws, id string, rev, seen int) bool {
	f := a.form(ws, id)
	if f.Kind == formBack {
		seen = f.Rev
	}
	if rev == 0 || seen == rev || f.Kind != formBack && seen == 0 {
		return false
	}
	a.editForm(ws, id, func(f *pageForm) { f.Rev = rev })
	return true
}

func isTalkMark(text string) bool {
	return text == markTalkEnded || text == markTalkOver || strings.HasPrefix(text, markTalkOpened)
}

func talkEnded(e Entry) bool {
	return e.Kind == entryMark && (e.Text == markTalkEnded || e.Text == markTalkOver)
}

func (a *app) chatButton(id, run string, mac bool) (sdui.Node, bool) {
	if _, gone := a.transcriptActionFor(run, !mac); run == "" || gone != "" || a.watches() {
		return sdui.Node{}, false
	}
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/chat/"+run, "Open chat", ""), actionTalkChat), sdui.VariantGhost), true
}

func (a *app) talkBehind(ws string, c Card, back cameBack) (string, bool) {
	for _, r := range slices.Backward(a.store.requestsOf(ws, c.ID)) {
		if r.Kind == requestGate && r.Verdict != nil && r.Step == back.From {
			return r.talkRun(), r.Discuss != nil && r.Discuss.Used && r.Verdict.Kind != verdictApprove
		}
	}
	return "", false
}

type talkSpan struct {
	timePart
	Run  string
	Open bool
}

func talkSpans(c Card, entries []Entry, open string, now time.Time) []talkSpan {
	var out []talkSpan
	for i, e := range entries {
		if e.Kind != entryMark || !strings.HasPrefix(e.Text, markTalkOpened) {
			continue
		}
		span := talkSpan{timePart: timePart{Step: e.Step, From: e.At, To: later(c.Since, e.At)}, Run: e.Run, Open: e.Run == open}
		if j := slices.IndexFunc(entries[i+1:], func(n Entry) bool {
			return n.Kind == entryVerdict || n.Kind == entryMove || n.Run == e.Run && talkEnded(n)
		}); j >= 0 {
			span.To = entries[i+1+j].At
		} else if span.Open {
			span.To = now
		}
		out = append(out, span)
	}
	return out
}

func (a *app) talkRow(ws string, c Card, gate string, spend spendView, links sessionLinks) (sdui.RouteStep, bool) {
	open := ""
	if r, ok := a.openTalkOf(ws, c); ok {
		open = r.Discuss.Run
	}
	row := sdui.RouteStep{ID: agentsapi.TalkStep(gate), Label: labelTalk, State: sdui.StepDone}
	took, n := time.Duration(0), 0
	for _, s := range talkSpans(c, a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), open, a.now()) {
		if s.Step != gate {
			continue
		}
		took, n = took+s.To.Sub(s.From), n+1
		if s.Open {
			row.State, row.Note = sdui.StepHere, "open"
		}
	}
	if n == 0 {
		return sdui.RouteStep{}, false
	}
	row.Time = awayDuration(took)
	if n > 1 {
		row.Count = countNoun(n, "time")
	}
	if s, ok := spend.step(row.ID); ok {
		row.Usage, row.StepSessions = s.usage(), links.of(s.Held...)
		if s.USD > 0 {
			row.Spend, row.Share = s.money(), spend.shareOf(s.amount)
		}
		if n == 1 {
			row.Times = s.timesOf(0)
		}
	}
	return row, true
}

func (r Request) talkRun() string {
	if r.Discuss == nil {
		return ""
	}
	return r.Discuss.Run
}

func (a *app) talkForm(ws, id string, c Card, r Request, mac bool) agentpick.TalkForm {
	return agentpick.TalkForm{
		Owner: id + "/form/talk", Field: id + aboutNode, Number: "#" + cardNo(c),
		Timer: r.Fallback != nil, Catalog: a.talkAgents(ws), Pick: a.form(ws, id).Pick, Narrow: !mac,
	}
}

func (a *app) discussForm(ws, id string, c Card, r Request, mac bool) sdui.Node {
	talk := a.talkForm(ws, id, c, r, mac)
	send := formSend(id+"/form/discuss/"+r.ID, agentsapi.LabelDiscuss, actionDiscuss)
	var rows []sdui.Node
	if mac {
		cat := talk.Catalog.ForTalk()
		line := "The agent reads the card and asks you. It changes no files."
		if talk.Timer {
			line += " The timer stops while you talk."
		}
		rows = []sdui.Node{sdui.StrongText("Discuss " + talk.Number + " with a new agent"), sdui.Text(line)}
		rows = append(rows, agentpick.FormRows(cat, talk.Pick)...)
		rows = append(rows, sdui.WithLines(sdui.TextField(talk.Field, "", agentpick.TalkHint), 3))
		submit := titledEvent(actionDiscuss, agentsapi.LabelDiscuss, "start a discussion")
		submit.Value = agentpick.FormValue(cat)
		submit.Offline = sdui.OfflineRefuse
		send.On = map[string]sdui.Action{sdui.OnTap: submit}
	} else {
		rows = talk.Rows()
	}
	rows = append(rows, sdui.HStack(send, formCancel(id)))
	form := sdui.WithAction(sdui.Form(id+"/form/"+r.ID, rows...), actionDiscuss)
	if mac {
		form.On = map[string]sdui.Action{sdui.OnSubmit: send.On[sdui.OnTap]}
	}
	return form
}

func (a *app) talkAgents(ws string) agentpick.Catalog {
	if a.ui == nil {
		return agentpick.Catalog{}
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return a.ui.pages(ws).agents
}

func (a *app) forgetAgents(ws string) {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	a.ui.pages(ws).agents = agentpick.Catalog{}
}

func (a *app) warmTalk(ctx context.Context, ws, id string) {
	if a.exec == nil || a.form(ws, id).Kind != formDiscuss || len(a.talkAgents(ws).Agents) > 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, runtimeTimeout)
	defer cancel()
	cat, err := a.exec.Agents(ctx, ws)
	if err != nil {
		logUI("read the agents for a discussion", err)
		return
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	a.ui.pages(ws).agents = cat
}

func isTalkAction(action string) bool {
	return action == actionDiscussOpen || action == actionDiscuss || action == actionTalkOpen
}

func (a *app) discussAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, action string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	r, ok := a.talkGate(ws, c)
	switch {
	case !ok && action == actionDiscuss:
		return nil, errTalkGate
	case !ok:
		return nil, nil
	case r.discussed():
		return a.openChat(ctx, ev, r.Discuss.Run, mac)
	case action == actionTalkOpen:
		return nil, errTalkClosed
	case action == actionDiscussOpen:
		a.forgetAgents(ws)
		a.setForm(ws, id, pageForm{Kind: formDiscuss})
		if !mac {
			return nil, nil
		}
		return nil, a.focusNode(ctx, ws, id, aboutNode[1:])
	}
	talk := a.talkForm(ws, id, c, r, mac)
	var pick agentpick.Pick
	var about string
	if mac {
		fields := fieldsValue(ev.Value)
		var err error
		pick, err = agentpick.FormPick(fields, talk.Pick)
		if err != nil {
			return nil, err
		}
		pick.Agent = cmp.Or(pick.Agent, fields["agentShown"])
		about = fields[talk.Field]
	} else {
		pick, about = talk.Picked(anyValues(ev.Value))
	}
	out, err := a.run(ctx, ev, cmdid.FactoryDiscuss, discussArgs{Card: c.ID, Request: r.ID, Agent: pick.Agent, Model: pick.Model, Effort: pick.Effort, About: about})
	if err != nil {
		return nil, err
	}
	a.setForm(ws, id, pageForm{})
	return a.openChat(ctx, ev, out.(discussReply).Run, mac)
}

func (a *app) openChat(ctx context.Context, ev pluginsdk.UIEvent, run string, mac bool) (any, error) {
	raw, err := json.Marshal(run)
	if err != nil {
		return nil, err
	}
	ev.Action, ev.Value = actionRevealSession, raw
	return a.openSession(ctx, ev, mac)
}

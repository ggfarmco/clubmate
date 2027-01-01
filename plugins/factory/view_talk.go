package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionAskAgain = "askAgain"
	actionAskOther = "askOther"
	actionAskRun   = "askRun"
	actionAllTalk  = "allTalk"
	backLevel      = "backLevel"

	formAskRun = "askRun"

	notesNode = "/form/notes"
	stepsNode = "/form/steps"
	runsNode  = "/form/runs"
	againNode = "/askAgain/"
	otherNode = "/askOther/"

	askQuote = 60
	askRows  = 6
	phoneAsk = 4

	wordsNextGets = "The next step gets it. Use @ to ask an agent now."
	wordsOnlyAt   = "Use @ to ask an agent."

	wordsOrAgent = ", or to the agent you @"
	hintOrAgent  = ", or @ another agent"

	wordsNextNoKey = "The next step gets it. "
	wordsAtPerson  = "Use @ to ask a person. "
)

var errNoPlace = errors.New("choose the step to send the card back to")

func goesBack(b Board, s Step) bool {
	places, _ := returnIDs(b, s, true, nil)
	return len(places) > 0
}

func (a *app) returnList(ws, id string, b Board, c Card, step string) agentsapi.ReturnList {
	places, f := a.returnsOf(ws, b, c, step, true), a.form(ws, id)
	return agentsapi.ReturnList{ID: id + stepsNode, Places: places.Main, Earlier: places.Earlier, Level: min(max(f.Level, 0), agentsapi.ReturnAll), Picked: f.Step}
}

// askOf is the form Ask in thread. With no other agent to call it says nothing of @.
func (a *app) askOf(ws string, b Board, c Card, r Request) agentsapi.DecisionAsk {
	ask := a.askAny(ws, b, c, r)
	if len(ask.Mentions) == 0 {
		ask.Line, ask.Hint = strings.Replace(ask.Line, wordsOrAgent, "", 1), strings.TrimSuffix(ask.Hint, hintOrAgent)
	}
	return ask
}

func (a *app) askAny(ws string, b Board, c Card, r Request) agentsapi.DecisionAsk {
	at, _ := stepOf(b, c.Step)
	if !a.wakes() {
		return agentsapi.DecisionAsk{Line: contract.TeamKeyRefusal(asksAgent) + " #" + cardNo(c) + " stays at " + titleOf(at) + "."}
	}
	stays := " #" + cardNo(c) + " stays at " + titleOf(at) + "."
	if to, ok := a.senderOf(ws, c, r); ok {
		name := a.whoName(ws, to.agent)
		return agentsapi.DecisionAsk{Line: "Goes to " + name + wordsOrAgent + "." + stays, Hint: "Ask " + name + hintOrAgent, Mentions: a.agentMentions(ws, b, c, nil)}
	}
	if runs := a.askRuns(ws, b, c); len(runs) > 0 {
		return agentsapi.DecisionAsk{Line: "Choose who answers." + stays, Pick: runs}
	}
	return agentsapi.DecisionAsk{Line: "No agent has worked on this card, so nobody gets it." + stays}
}

func formNotes(id, hint string) sdui.Node {
	return sdui.WithLines(sdui.TextField(id+notesNode, "", cmp.Or(hint, "Notes")), 4)
}

func formButtons(id string, send sdui.Node) sdui.Node {
	return sdui.HStack(formCancel(id), sdui.Spacer(), send)
}

func noteForm(id, request, action string, rows ...sdui.Node) sdui.Node {
	return sdui.WithNeedsAny(sdui.WithAction(sdui.Form(id+"/form/"+request, rows...), action), []string{id + notesNode})
}

func formCancel(id string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm), sdui.VariantGhost)
}

func formSend(id, label, action string) sdui.Node {
	return sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id, label, ""), action), sdui.VariantPrimary), "cmd+return"))
}

func (a *app) gateForm(ws, id string, b Board, c Card, r Request, f pageForm, mac bool) sdui.Node {
	switch f.Kind {
	case formAsk:
		ask := a.askOf(ws, b, c, r)
		return noteForm(id, r.ID, actionAsk, append(ask.Rows(id+runsNode, ""), sdui.WithMentions(formNotes(id, ask.Hint), ask.Mentions), formButtons(id, formSend(id+"/form/ask/"+r.ID, "Ask", actionAsk)))...)
	case formAskRun:
		return a.askRunForm(ws, id, b, c, f.Step, "/"+r.ID, mac)
	case formDiscuss:
		return a.discussForm(ws, id, c, r, mac)
	}
	rows, send := a.returnRows(ws, id, b, c, r, mac), actionSendBack
	return noteForm(id, r.ID, send, append(rows, append(agentsapi.NoteField(formNotes(id, holderBack), r.backNote(f)), formButtons(id, formSend(id+"/form/send/"+r.ID, agentsapi.SendBack, send)))...)...)
}

func (a *app) returnRows(ws, id string, b Board, c Card, r Request, mac bool) []sdui.Node {
	choices := a.returnList(ws, id, b, c, r.Step)
	if mac {
		a.cardStateDefault(backLevel, "number", choices.Level)
	}
	at, _ := stepOf(b, r.Step)
	return backRows(choices, r.Step, voteAsk(b, at, c), mac)
}

func backRows(choices agentsapi.ReturnList, step, line string, mac bool) []sdui.Node {
	rows := []sdui.Node{sdui.StrongText(agentsapi.SendBackTo)}
	first := choices.Level
	for {
		level := choices.Level
		if !mac {
			level = agentsapi.ReturnAll
		}
		list, picked, more := choices.LocalNode(level)
		group := []sdui.Node{list}
		if more != "" {
			button := sdui.WithShortcut(sdui.Button(list.ID+"/more", more, ""), agentsapi.OptionKey(len(list.Props["options"].([]sdui.ChoiceOption))))
			button.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoSet, State: backLevel, Value: level + 1}}
			group = append(group, button)
		}
		if line != "" {
			note := sdui.MutedText(line)
			if list.Type == "choice" && mac {
				note.ShowIf = fieldIs(list.ID, step)
			}
			if picked.ID == step || note.ShowIf != "" {
				group = append(group, note)
			}
		}
		if level == first && more == "" || !mac {
			return append(rows, group...)
		}
		block := sdui.VStack(group...)
		block.ShowIf = sdui.Expr(backLevel + " == " + strconv.Itoa(level))
		if level == first {
			block.ShowIf = sdui.Expr(backLevel + " <= " + strconv.Itoa(level))
		}
		rows = append(rows, block)
		if more == "" {
			return rows
		}
		choices.Level++
	}
}

func (a *app) askRunForm(ws, id string, b Board, c Card, post, request string, mac bool) sdui.Node {
	rows := a.askRunHead(ws, b, c, post)
	runs := a.askRuns(ws, b, c)
	list := agentsapi.RunChoice(id+runsNode, runs)
	most := phoneAsk
	if mac {
		most = askRows
	}
	if len(runs) > most {
		list = sdui.FitScroll(list)
	}
	rows = append(rows, list, formButtons(id, formSend(id+"/form/askRun"+request, "Ask", actionAskRun)))
	return sdui.WithAction(sdui.Form(id+"/form"+request, rows...), actionAskRun)
}

func (a *app) askRunHead(ws string, b Board, c Card, post string) []sdui.Node {
	asked, _ := a.askedPost(ws, b, c, post)
	rows := []sdui.Node{agentsapi.AskTitle(asked.Again)}
	if e, ok := a.postOf(ws, c.ID, post); ok {
		rows = append(rows, sdui.MutedText("About your comment “"+clip(strings.Join(strings.Fields(plain(e.Text)), " "), askQuote)+"”"))
	}
	return rows
}

func askLook(id, post, request string) agentsapi.AskLook {
	return agentsapi.AskLook{
		Again: agentsapi.AskButton{ID: id + againNode + post + request, Action: actionAskAgain},
		Other: agentsapi.AskButton{ID: id + otherNode + post + request, Action: actionAskOther},
		Key:   sdui.WithHint,
	}
}

func (a *app) gateTalk(ws, id string, b Board, c Card, r Request, mac bool) (sdui.Node, bool) {
	talk := a.decisionTalk(ws, b, c, r)
	if len(talk) == 0 || a.watches() {
		return sdui.Node{}, false
	}
	return agentsapi.TalkBlock(talk, agentsapi.TalkLook{
		Narrow: !mac,
		Whole:  a.form(ws, id+entryKey+actionAllTalk).Step == r.ID,
		At:     func(at time.Time) string { return whenText(at, a.now()) },
		All: func(i int) sdui.Node {
			return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/all/"+strconv.Itoa(i), "Show all", ""), actionAllTalk), sdui.VariantGhost)
		},
		Ask: func(post string) agentsapi.AskLook { return askLook(id, post, "/"+r.ID) },
	}), true
}

// postNoKey is the note under the message field of a person who may not start an agent: it promises them none.
func (a *app) postNoKey(b Board, c Card) string {
	note := contract.TeamKeyRefusal(asksAgent)
	if _, more := mainNext(b, c.Step); more {
		note = wordsNextNoKey + note
	}
	return note
}

type postLines struct {
	app    *app
	ws     string
	have   map[string]delivery
	see    deliverySight
	last   string
	opened string
	gate   string
	asks   map[string]Request
	apart  map[string]bool
}

func (a *app) postLines(ws, id string, b Board, c Card) postLines {
	p := postLines{app: a, ws: ws, have: a.store.deliveriesOf(ws, c.ID), opened: a.form(ws, id+entryKey).Step}
	if kind, _ := pageOf(id); kind == kindGate {
		if r, ok := a.openGateOf(ws, c); ok {
			p.gate = "/" + r.ID
		}
	}
	p.asks, p.apart = map[string]Request{}, map[string]bool{}
	for _, r := range a.store.personAsks(ws, c.ID) {
		p.asks[r.Person.Post] = r
	}
	if len(p.have) == 0 {
		return p
	}
	p.see = a.sightOf(ws, b, c)
	for _, e := range slices.Backward(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))) {
		if _, asks := p.asks[e.ID]; asks {
			continue
		}
		if _, ok := p.of(e); ok {
			p.last = e.ID
			break
		}
	}
	return p
}

func (p postLines) of(e Entry) (deliveryText, bool) {
	if e.NoWake != "" {
		return deliveryText{Text: e.NoWake}, true
	}
	d, ok := p.have[e.ID]
	if !ok || e.Kind != entryPost || !isHuman(e.By) {
		return deliveryText{}, false
	}
	return p.app.deliveryText(p.ws, p.see, d), true
}

// questionOf gives the post that asked, when this post is the answer of a person.
func (p postLines) questionOf(answer string) string {
	for post, r := range p.asks {
		if r.answerPost().ID == answer {
			return post
		}
	}
	return ""
}

func (p postLines) waits(e Entry, t deliveryText) bool {
	if r, ok := p.asks[e.ID]; ok {
		return r.Person.open() && !p.apart[e.ID]
	}
	return t.Ask && (e.ID == p.last || e.ID == p.opened)
}

func (p postLines) buttons(id string, e Entry, t deliveryText) (sdui.Node, bool) {
	if p.app.watches() || !p.waits(e, t) {
		return sdui.Node{}, false
	}
	return sdui.WithInset(sdui.WithGap(sdui.HStack(askLook(id, e.ID, p.gate).Buttons(t.Again)...), buttonGap), sdui.InsetEvent), true
}

func (t deliveryText) under(row sdui.Item) sdui.Item {
	row.Excerpt, row.ExcerptTone = t.Text, t.Tone
	if t.Tone == "" {
		row.ExcerptTone = "neutral"
	}
	return row
}

func (a *app) postHolder(ws string, b Board, c Card) string {
	if !a.wakes() && !closed(c.State) {
		return a.postNoKey(b, c)
	}
	if r, ok := a.userGate(ws, c); ok {
		if ask := a.askAny(ws, b, c, r); len(ask.Pick) == 0 {
			return ask.Line
		}
		return wordsOnlyAt
	}
	if _, more := mainNext(b, c.Step); more && !closed(c.State) {
		return wordsNextGets
	}
	if closed(c.State) {
		return "This card is closed, so no agent gets it."
	}
	return wordsOnlyAt
}

func (a *app) askedPost(ws string, b Board, c Card, post string) (deliveryText, bool) {
	d, ok := a.store.deliveriesOf(ws, c.ID)[post]
	if !ok {
		return deliveryText{}, false
	}
	return a.deliveryText(ws, a.sightOf(ws, b, c), d), true
}

func (a *app) askAct(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, c Card, request string) (any, error) {
	ws := ev.WorkspaceID
	ask := func(post, run string) (any, error) {
		_, err := a.run(ctx, ev, cmdid.FactoryThreadAsk, threadAskArgs{Card: c.ID, Post: post, Run: run, Request: request})
		return nil, a.closeAfter(ws, id, err)
	}
	switch ev.Action {
	case actionAskAgain:
		post, _, _ := strings.Cut(strings.TrimPrefix(ev.NodeID, id+againNode), "/")
		t, ok := a.askedPost(ws, b, c, post)
		if !ok || t.Again == "" {
			return nil, errAskNoRun
		}
		return ask(post, t.Again)
	case actionAskOther:
		post, _, _ := strings.Cut(strings.TrimPrefix(ev.NodeID, id+otherNode), "/")
		a.setForm(ws, id, pageForm{Kind: formAskRun, Step: post})
		return nil, nil
	}
	f := a.form(ws, id)
	if f.Kind != formAskRun {
		return nil, errAskNoPost
	}
	return ask(f.Step, fieldsValue(ev.Value)[id+runsNode])
}

func (a *app) askKey(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, c Card, request string) (any, error) {
	lines := a.postLines(ev.WorkspaceID, id, b, c)
	for _, post := range []string{lines.opened, lines.last} {
		t, ok := a.askedPost(ev.WorkspaceID, b, c, post)
		if !ok || !t.Ask {
			continue
		}
		ev.Action, ev.NodeID = actionAskAgain, id+againNode+post
		if t.Again == "" {
			ev.Action, ev.NodeID = actionAskOther, id+otherNode+post
		}
		return a.askAct(ctx, ev, id, b, c, request)
	}
	return nil, nil
}

func anyValues(raw json.RawMessage) map[string]any {
	var values map[string]any
	_ = json.Unmarshal(raw, &values)
	return values
}

type cameBack struct {
	By    Address
	Entry Entry
	From  string
	Note  string
	Again bool
}

func returnOf(entries []Entry, step string) (cameBack, bool) {
	for i, e := range slices.Backward(entries) {
		switch {
		case e.Kind == entryVerdict && e.Text == verdictRevise && e.Step == step && (e.To == "" || e.To == step):
			return cameBack{By: e.By, Entry: e, From: step, Note: e.Why, Again: true}, true
		case e.Kind != entryMove || e.To != step:
			continue
		case !e.Back:
			return cameBack{}, false
		}
		out := cameBack{By: e.By, Entry: e, From: e.From, Note: e.Why}
		if i > 0 {
			switch before := entries[i-1]; {
			case before.By != e.By:
			case before.Kind == entryVerdict && before.Why != "":
				out.Note = before.Why
			case before.Kind == entryPost && isHuman(e.By) && strings.HasPrefix(before.Text, reviewLead):
				out.Note = before.Text
			}
		}
		return out, true
	}
	return cameBack{}, false
}

func returnPair(before, e Entry) bool {
	return e.Kind == entryMove && e.Back && before.Kind == entryVerdict && before.By == e.By && before.To == e.To && before.Text != verdictApprove
}

func (a *app) returnNode(ws, id string, b Board, c Card, mac bool) (sdui.Node, bool) {
	back, ok := returnOf(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), c.Step)
	if !ok {
		return sdui.Node{}, false
	}
	if g := c.YesGone; g != nil && g.To == c.Step && back.From == g.From && slices.Contains(back.Entry.Cards, g.Card) {
		return a.yesGoneNode(ws, b, *g, back.Entry.At), true
	}
	head := "Why it is here · " + back.Entry.At.In(time.Local).Format(entryLayout)
	if n, limit := roundsInto(b, c, c.Step); n > 0 && limit > 0 {
		head += fmt.Sprintf(" · round %d of %d", n, limit)
	}
	line := fmt.Sprintf("**%s sent it back from %s**", a.entryWho(ws, back.Entry), placeName(b, back.From))
	if back.Again {
		line = fmt.Sprintf("**%s asked for another pass**", a.entryWho(ws, back.Entry))
	}
	if note := strings.TrimSpace(back.Note); note != "" {
		line += "\n\n" + note
	}
	nodes := []sdui.Node{sdui.MutedText(head), sdui.Markdown(line)}
	if run, ok := a.talkBehind(ws, c, back); ok {
		if chat, ok := a.chatButton(id, run, mac); ok {
			nodes = append(nodes, sdui.WithGap(sdui.HStack(sdui.MutedText("From a discussion ·"), chat), buttonGap))
		}
	}
	return sdui.Card("", "", nodes...), true
}

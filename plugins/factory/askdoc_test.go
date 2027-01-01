package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func (e *pullEnv) askEv(c Card, run, kind, state string, since time.Time) {
	ev := ExecEvent{Kind: kind, Workspace: testWS, Card: c.ID, Run: run}
	if state != "" {
		ev.Doc = &agentsapi.AskWait{State: state, Request: "ask-1", Title: "Shop", Questions: 3, Since: since}
	}
	if kind == execAsks {
		ev.Request, ev.Text = "ask-1", "3 questions · Shop"
	}
	e.fx.Push(ev)
}

func TestCardWaitsForItsQuestionDoc(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, Fallbacks: &[]string{"question=model:claude/opus"}}
	_, err := agentWriteCommand(e.a, t.Context(), userCmd(dev), dev)
	require.NoError(t, err)
	c := e.card(b, "dev", "Shop", time.Now())
	require.NoError(t, e.a.pullOnce(t.Context(), testWS))
	run := e.starts(1)[0].Run
	since := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	state := func(want string) Card {
		var got Card
		testutil.Eventually(t, func() bool { got, _ = e.a.store.card(testWS, c.ID); return got.State == want }, waitFor)
		return got
	}
	need := func(want bool, held bool) Need {
		var got []Need
		require.True(t, testutil.Poll(func() bool {
			got, _ = e.fx.NeedsOf(testWS)
			return len(got) == 1 == want && (!want || got[0].Held == held)
		}, waitFor), "%+v", got)
		if want {
			return got[0]
		}
		return Need{}
	}
	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: "el-1", Text: "Which store?"})
	state(stateAsksYou)
	el, _ := openQuestion(e.a.store.requestsOf(testWS, c.ID), run)
	assert.NotNil(t, el.Fallback)
	e.askEv(c, run, execAnswered, agentsapi.AskWaitWriting, since)
	state(stateWorking)
	need(false, false)
	e.askEv(c, run, execAsks, agentsapi.AskWaitWaits, since)
	state(stateAsksYou)
	n := need(true, false)
	assert.Equal(t, []string{"waits", "ask-1"}, []string{n.Doc, n.Request})
	assert.Equal(t, since, n.Since.UTC())
	q, _ := openQuestion(e.a.store.requestsOf(testWS, c.ID), run)
	assert.Nil(t, q.Fallback)
	due, err := e.a.dueRequestsBy(t.Context(), testWS, time.Now().Add(100*time.Hour), func(Address) bool { return false }, nil)
	require.NoError(t, err)
	assert.Empty(t, due)

	e.askEv(c, run, execAsks, agentsapi.AskWaitHeld, since)
	state(stateWorking)
	need(true, true)
	assert.Empty(t, e.a.needList(testWS))
	e.askEv(c, run, execAsks, agentsapi.AskWaitHeld, since)
	e.askEv(c, run, execAsks, agentsapi.AskWaitWaits, since)
	state(stateAsksYou)
	again, _ := openQuestion(e.a.store.requestsOf(testWS, c.ID), run)
	assert.Equal(t, q.ID, again.ID)
	assert.Equal(t, n.Since, need(true, false).Since)
	e.askEv(c, run, execAsks, agentsapi.AskWaitHeld, since)
	state(stateWorking)
	e.askEv(c, run, execAnswered, "", since)
	need(false, false)

	e.askEv(c, run, execAsks, agentsapi.AskWaitWaits, since)
	state(stateAsksYou)
	args := stepDoneArgs{Card: c.ID, Next: "qa", Notes: "Built it.", briefArgs: briefArgs{Now: "The step is done."}}
	cmd := agentCmd(args)
	cmd.Caller = "agt_" + run
	_, err = stepDoneCommand(e.a, t.Context(), cmd, args)
	require.NoError(t, err)
	e.askEv(c, run, execAsks, agentsapi.AskWaitNone, since)
	testutil.Eventually(t, func() bool { return slices.Equal(e.fx.Closed(), []string{run}) }, waitFor)
	need(false, false)
}

func TestAskDocOnTheCardPage(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.developer("Dev")
	c := e.card(b, "dev", "Shop", time.Now())
	require.NoError(t, e.a.pullOnce(t.Context(), testWS))
	run := e.starts(1)[0].Run
	e.fx.Links = map[string]Link{run: {Session: "agt_1"}}
	page := cardPage(c.ID)
	var nav *sdui.Nav
	press := func(on, slot, node, action, value string, agent bool) (any, error) {
		ev := pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Slot: slot, NodeID: node, Action: action, Agent: agent, RequestID: "rq_1234567890abcdef"}
		at, ok := e.a.routeOf(testWS, on)
		require.True(t, ok)
		ev.Route, ev.Params = at.Route, at.Params
		if slot == "" {
			ev.NodeID = touchPrefix + node
		}
		if value != "" {
			ev.Value = json.RawMessage(value)
		}
		res, err := e.a.cardPress(t.Context(), ev)
		nav = res.Nav
		return res.Value, err
	}
	form := &Question{Text: "Two things", AskDoc: &AskDocButton{Key: "opt+d"}, Fields: []QuestionField{
		{Key: "a", Kind: questionChoice, Title: "A", Options: []QuestionOption{{Value: "x", Label: "X"}, {Value: "y", Label: "Y"}}, Other: "a_custom"},
		{Key: "b", Kind: questionChoice, Title: "B", Options: []QuestionOption{{Value: "z", Label: "Z"}}},
	}}
	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: "el-1", Text: "Two things", Form: form})
	testutil.Eventually(t, func() bool { got, _ := e.a.store.card(testWS, c.ID); return got.State == stateAsksYou }, waitFor)
	check := func(id string) sdui.Node {
		at, ok := e.a.routeOf(testWS, id)
		require.True(t, ok)
		sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: at.Route, Params: at.Params})
		require.NoError(t, err)
		_, err = internalsdui.CompileScreen(sc, nil, nil)
		require.NoError(t, err)
		mac := sc.Tree
		if at.Route != screenDoc {
			mac = sc.Tree.Children[0]
		}
		return mac
	}
	asks := findNodes(check(page), func(n sdui.Node) bool { return n.Props["headerAction"] != nil })
	require.Len(t, asks, 1)
	e.a.setForm(testWS, page, pageForm{Kind: formMove})
	check(page)
	e.a.setForm(testWS, page, pageForm{})
	_, err := press(page, viewSlot(page), asks[0].ID, actionAskInDoc, `{"`+answerField(asks[0].ID, 0)+`":"x"}`, true)
	assert.Error(t, err)
	_, err = press(page, viewSlot(page), asks[0].ID, actionAskInDoc, `{"`+answerField(asks[0].ID, 0)+`":"x"}`, false)
	require.NoError(t, err)
	assert.Equal(t, []AskPress{{Run: run, Request: "el-1", Action: askPressDoc, Answers: []FieldAnswer{{Key: "a", Value: "x"}}}}, e.fx.Presses)

	for _, st := range []string{agentsapi.AskWaitWriting, agentsapi.AskWaitWaits, agentsapi.AskWaitHeld, agentsapi.AskWaitWhy, agentsapi.AskWaitNone} {
		w := &agentsapi.AskWait{State: st, Request: "ask-1", Title: "Shop", Questions: 3, Answered: 2, Carried: 1, Since: time.Now(), HoldUntil: time.Now().Add(4 * time.Second), HoldMs: 5000, Words: agentsapi.AskWaitWords{Line: "Asked for a doc"}}
		e.fx.Waits = map[string]*agentsapi.AskWait{run: w}
		kind := execAsks
		if st == agentsapi.AskWaitWriting {
			kind = execAnswered
		}
		e.askEv(c, run, kind, st, time.Now())
		testutil.Eventually(t, func() bool {
			w, _, ok := e.a.askWaitOf(testWS, c)
			q, open := e.a.cardQuestion(testWS, c.ID)
			return ok && w.State == st && (!open || q.Doc.State == st)
		}, waitFor)
		mac := check(page)
		check(pageNeeds)
		for _, act := range []string{actionDocOpen, actionDocAgain, actionDocHere, actionDocUndo, actionDocSendNow, actionDocWhy, actionDocReopen} {
			for _, btn := range findNodes(mac, func(n sdui.Node) bool { return n.Props["action"] == act }) {
				_, err := press(page, viewSlot(page), btn.ID, act, "", true)
				assert.Error(t, err, act)
				_, err = press(page, viewSlot(page), btn.ID, act, "", false)
				assert.NoError(t, err, act)
				if act == actionDocOpen {
					phone, err := press(page, "", btn.ID, act, "", false)
					require.NoError(t, err)
					assert.Equal(t, map[string]any{"open": map[string]any{"session": "agt_1", "askDoc": map[string]string{"request": "ask-1"}}}, phone)
				}
			}
		}
	}
	assert.Equal(t, []string{askPressAgain, askPressHere}, []string{e.fx.Presses[1].Action, e.fx.Presses[2].Action})
	assert.Equal(t, []string{`ask-1 {"op":"undo"}`, `ask-1 {"op":"sendNow"}`, `ask-1 {"op":"reopen"}`}, e.fx.AskEvents)

	doc := agentsapi.AskDocPage(c.ID, run, "ask-1")
	e.fx.AskPages = map[string]AskDocPage{"ask-1": {Title: "Shop", Path: "/tmp/x.html", HTML: "<p>x</p>", State: json.RawMessage(`{"questions":[]}`)}}
	e.a.prepare(t.Context(), testWS, doc)
	at, _ := e.a.routeOf(testWS, doc)
	sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: at.Route, Params: at.Params})
	require.NoError(t, err)
	raw, err := sdui.CompileScreen(sc, sdui.AnyRoute, nil)
	require.NoError(t, err)
	live, err := sdui.ReadLive(raw)
	require.NoError(t, err)
	docs := findNodes(check(doc), func(n sdui.Node) bool { return n.Type == "document" })
	require.Len(t, docs, 1)
	for _, key := range []string{sdui.OnTap, sdui.OnSubmit} {
		event := docs[0].On[key]
		require.Equal(t, sdui.OfflineQueue, event.Offline)
		_, bound := live.Tree.Action(doc, event.Action)
		require.True(t, bound)
		value, _ := json.Marshal(`{"op":"` + event.Action + `","b":"b1","q":"question-0","text":"remember"}`)
		_, err = press(doc, viewSlot(doc), doc, event.Action, string(value), false)
		require.NoError(t, err)
		_, err = press(doc, viewSlot(doc), doc, event.Action, `"{\"op\":\"send\"}"`, false)
		require.Error(t, err)
	}
	_, err = press(doc, viewSlot(doc), doc, actionAsk, `"{\"op\":\"pick\"}"`, true)
	assert.Error(t, err)
	_, err = press(doc, viewSlot(doc), doc, actionAsk, `"{\"op\":\"send\"}"`, false)
	assert.NoError(t, err)
	require.NotNil(t, nav)
	require.NotNil(t, nav.Replace)
	assert.Equal(t, c.ID, nav.Replace.Params[paramCard])
}

func TestExpertAsksInADoc(t *testing.T) {
	e := newCouncilEnv(t, "architect", withExperts)
	c := e.card(e.b, "architect", "Shop", time.Now())
	seats := e.seats(c.ID, 3)
	k := e.get(c.ID).council
	run, since := seats[1].Run, time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	e.fx.Links = map[string]Link{run: {Session: "agt_1"}}
	step := func(kind, state, tile string, need Need) {
		t.Helper()
		e.fx.SetWait(run, state)
		e.askEv(c, run, kind, state, since)
		var got Need
		var line string
		require.True(t, testutil.Poll(func() bool {
			needs, _ := e.fx.NeedsOf(testWS)
			got = Need{}
			if len(needs) == 1 {
				got = Need{Run: needs[0].Run, Request: needs[0].Request, Doc: needs[0].Doc, Held: needs[0].Held}
			}
			line, _ = e.a.stateLine(testWS, e.b, e.get(c.ID))
			return assert.ObjectsAreEqual(need, got) && line == tile
		}, waitFor), "%s: %+v %q", state, got, line)
		assert.Equal(t, need.Request != "" && !need.Held, e.a.asksNow(testWS, e.get(c.ID)))
		sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenCard, Params: sdui.Params{paramCard: c.ID}})
		require.NoError(t, err)
		raw, err := sdui.CompileScreen(sc, sdui.AnyRoute, nil)
		require.NoError(t, err)
		live, err := sdui.ReadLive(raw)
		require.NoError(t, err)
		mac := sdui.ForEnv(live.Tree, sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}, nil).JSON()
		assert.Equal(t, state != "", strings.Contains(string(mac), "/doc/ask-1/") || strings.Contains(string(mac), "Asked for a doc"), state)
	}
	step(execAsks, agentsapi.AskWaitWaits, "ops · asks in a doc", Need{Run: run, Request: "ask-1", Doc: agentsapi.AskWaitWaits})
	step(execAsks, agentsapi.AskWaitHeld, "ops · sending answers", Need{Run: run, Request: "ask-1", Doc: agentsapi.AskWaitHeld, Held: true})
	step(execAnswered, "", "0 of 3 experts done", Need{})
	step(execAnswered, agentsapi.AskWaitWriting, "ops · writing the doc", Need{})

	_, err := e.say(c, k, seats[1], wordAgree, "fine")
	require.NoError(t, err)
	late := func(turn int) {
		e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: "ask-2", Text: "1 question", Turn: turn, Doc: &agentsapi.AskWait{State: agentsapi.AskWaitWaits, Request: "ask-2", Questions: 1}})
	}
	late(3)
	testutil.Eventually(t, func() bool { return slices.Equal(e.fx.Closed(), []string{run}) }, waitFor)
	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: run})
	testutil.Eventually(t, func() bool { p, _ := e.a.store.pastRun(testWS, c.ID, run); return p.Ended }, waitFor)
	_, asks := e.a.cardQuestion(testWS, c.ID)
	assert.False(t, asks)
	assert.Equal(t, seatIn, e.get(c.ID).council.Seats[1].State)
	assert.Len(t, e.startsOf("ops"), 1)

	late(4)
	testutil.Eventually(t, func() bool { q, _ := e.a.cardQuestion(testWS, c.ID); return q.ExecRequest == "ask-2" }, waitFor)
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

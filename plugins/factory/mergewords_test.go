package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestWaitWords(t *testing.T) {
	now := time.Date(2026, 12, 22, 5, 0, 0, 0, time.UTC)
	a := newTestAppOn(t, newMemKV(), func() time.Time { return now })
	in := func(d time.Duration) *time.Time { return new(now.Add(d)) }
	clock := func(d time.Duration) string { return now.Add(d).In(time.Local).Format("15:04") }
	opus := &Fallback{After: time.Hour, To: opusModel}
	past := func(kind string) *PastDecision {
		return &PastDecision{By: opusModel, At: now.Add(-time.Hour), Kind: kind}
	}
	rules := []RiskRule{{Path: "plugins/secrets/", Label: "secrets"}, {Path: "client/Companion/", Label: "phone"}, {Path: "db/", Label: "data"}}
	scan := func(err string, marks ...RiskMark) *CardRisk {
		return &CardRisk{Rules: rulesHash(rules), Err: err, Marks: marks}
	}
	secrets, phone := RiskMark{Label: "secrets", Path: keychainFile}, RiskMark{Label: "phone", Path: "client/Companion/App.swift"}
	timer := Request{Kind: requestGate, Fallback: opus, Deadline: in(73 * time.Minute)}
	line := "If you don't answer by "

	for name, tt := range map[string]struct {
		r     Request
		risk  *CardRisk
		conds []string
		want  waitWords
	}{
		"nobody": {Request{Kind: requestGate}, scan(""), nil, waitWords{"Only you", "Only you decide. The card waits until you answer."}},
		"timer":  {timer, scan(""), nil, waitWords{"Opus decides " + clock(73*time.Minute), line + clock(73*time.Minute) + ", Opus approves the card or sends it back."}},
		"a time more than a day away": {Request{Kind: requestGate, Fallback: opus, Deadline: in(30 * time.Hour)}, scan(""), nil,
			waitWords{"Opus decides Dec 23, " + clock(30*time.Hour), line + "Dec 23, " + clock(30*time.Hour) + ", Opus approves the card or sends it back."}},
		"a question with a time": {Request{Kind: requestQuestion, Fallback: opus, Deadline: in(time.Hour)}, scan(""), nil,
			waitWords{"Opus decides " + clock(time.Hour), line + clock(time.Hour) + ", Opus answers for you."}},
		"a question for the user": {Request{Kind: requestQuestion, Step: "dev"}, scan(""), nil, waitWords{"Developer asks you", "Only you decide. The card waits until you answer."}},
		"paused": {Request{Kind: requestGate, Fallback: opus, Paused: true, PausedLeft: 68 * time.Minute}, scan(""), nil,
			waitWords{"Paused · 1 h 8 min left", "Opus waits until your question is answered. Then you have 1 h 8 min left."}},
		"limit": {Request{Kind: requestGate, Fallback: opus, WaitsForLimit: true, LimitBack: in(2 * time.Hour)}, scan(""), nil,
			waitWords{"Opus decides " + clock(2*time.Hour), "If you don't answer, Opus decides after " + clock(2*time.Hour) + ", when its usage limit resets."}},
		"limit with no known end": {Request{Kind: requestGate, Fallback: opus, WaitsForLimit: true}, scan(""), nil,
			waitWords{"Opus decides after its limit", "If you don't answer, Opus decides when its usage limit resets."}},
		"deciding": {Request{Kind: requestGate, To: opusModel, Fallback: opus}, scan("", secrets), nil, waitWords{"Opus is deciding", "Opus is deciding now."}},
		"label": {timer, scan("", secrets), nil,
			waitWords{"Only you · secrets", "Only you decide. It changes " + keychainFile + ", and your Merge rule “secrets” leaves such cards to you."}},
		"two labels and a mark of an agent": {timer, scan("", secrets, phone), []string{"data"},
			waitWords{"Only you · secrets, phone, data", "Only you decide. It changes " + keychainFile + " (rule “secrets”) and client/Companion/App.swift (rule “phone”). Your Merge rules leave such cards to you. An agent marked it “data”."}},
		"reading": {timer, nil, nil, waitWords{"Only you · reading files", "Only you decide until Clubmate has read which files the card changes."}},
		"unread":  {timer, scan(unreadGone), nil, waitWords{"Only you · files not read", "Only you decide. Clubmate can't read which files the card changes: its worktree is gone."}},
		"taken back": {Request{Kind: requestGate, NoFallback: noFallbackTakenBack, Past: past(verdictApprove)}, scan(""), nil,
			waitWords{"Only you · taken back", "Only you decide. Opus approved the card at " + clock(-time.Hour) + " and you took it back."}},
		"failed": {Request{Kind: requestGate, NoFallback: noFallbackFailed, Past: past("")}, scan(""), nil,
			waitWords{"Only you · Opus failed", "Only you decide. Opus could not decide; the thread says why."}},
		"stopped by a new label": {Request{Kind: requestGate, Fallback: opus, Deadline: in(time.Hour), Past: past(verdictApprove)}, scan("", secrets), nil,
			waitWords{"Only you · secrets", "Only you decide. Opus approved the card, then a fix changed " + keychainFile + ". Your Merge rule “secrets” leaves such cards to you."}},
	} {
		t.Run(name, func(t *testing.T) {
			b := developmentBoard()
			b.Risk = rules
			if tt.r.To == "" {
				tt.r.To = userLocal
			}

			assert.Equal(t, tt.want, a.waitWords(testWS, b, Card{Step: "merge", Risk: tt.risk, Conditions: tt.conds}, tt.r))
		})
	}
}

func newMergeScreens(t *testing.T) (*screenEnv, *syncClock) {
	clk := &syncClock{at: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)}
	e := newScreenEnvAt(t, clk.now)
	e.a.stopWork()
	return e, clk
}

func TestTheSameWordsOnEveryScreen(t *testing.T) {
	e, _ := newMergeScreens(t)
	b := e.mergeGate(time.Hour, opusModel)
	e.setRisk(b, secretsRule)
	c := e.toMerge(b, "Ship")
	e.fx.changes(c.ID, "tip1", keychainFile)
	e.tick()
	want, _ := e.a.cardWords(testWS, e.cardNow(c.ID))
	require.Equal(t, "Only you · secrets", want.Badge)

	for _, id := range []string{gatePage(b.ID, "merge", c.ID), cardPage(c.ID), pageNeeds} {
		for _, mac := range []bool{true, false} {
			page := e.a.pageTreeFor(t.Context(), testWS, id, mac)

			text := treeJSON(t, page)
			if id == pageNeeds && !mac {
				assert.Contains(t, text, want.Badge)
			} else {
				assert.Contains(t, text, want.Line, id)
			}
			assert.NotContains(t, text, "no fallback", id)
			assert.NotContains(t, text, " → Opus", id)
		}
	}
	for _, card := range columnCards(t, boardColumns(t, e.a.pageTree(t.Context(), testWS, boardPage(b.ID)), b.ID)["needsYou"]) {
		assert.Equal(t, &sdui.BoardFallback{Who: want.Badge}, card.Fallback)
	}
}

func (e *screenEnv) landIt(card string) {
	require.NoError(e.t, e.a.landed(e.t.Context(), ExecEvent{Workspace: testWS, Card: card, Run: "fs_dev", Commit: "abc123def4567890"}))
}

func TestCardPageTakesItBack(t *testing.T) {
	e, _ := newMergeScreens(t)
	b := e.mergeGate(time.Hour, opusModel)
	c := e.toMerge(b, "Ship")
	id := cardPage(c.ID)
	ids := func() []string {
		var out []string
		for _, n := range findNodes(e.a.pageTree(t.Context(), testWS, id), func(n sdui.Node) bool { return n.ID == id+"/takeBack" || n.ID == id+"/revert" || n.ID == id+"/toGate" }) {
			out = append(out, n.ID)
		}
		return out
	}
	assert.Equal(t, []string{id + "/toGate"}, ids())

	e.fallbackSays(c, verdictApprove, "")
	assert.Equal(t, []string{id + "/takeBack"}, ids())
	assert.Contains(t, e.a.keyLine(testWS, id), takeBackKey)
	_, err := e.event(id, actionKey, "g")
	require.NoError(t, err)

	assert.Equal(t, stateWaitsForApproval, e.cardNow(c.ID).State)
	assert.Contains(t, treeJSON(t, e.a.pageTree(t.Context(), testWS, id)), "The landing stopped. Only you decide now.")
	assert.Equal(t, []string{id + "/toGate"}, ids())

	_, err = e.a.answer(t, c.ID, verdictApprove, "", "")
	require.NoError(t, err)
	assert.Empty(t, ids())

	stopped := e.toMerge(b, "Ship with a fix")
	e.fallbackSays(stopped, verdictApprove, "")
	e.setRisk(b, secretsRule)
	e.mayLand(mayLandArgs{Card: stopped.ID, Into: "main", Files: []string{keychainFile}})
	text := treeJSON(t, e.a.pageTree(t.Context(), testWS, cardPage(stopped.ID)))
	assert.Contains(t, text, "**The landing stopped.** After Opus approved, a fix changed `"+keychainFile+"`, and your Merge rule “secrets” leaves such cards to you.")
	assert.NotContains(t, text, e.a.lineOnly())
	e.setRisk(b, nil)

	other := e.toMerge(b, "Ship two")
	e.fallbackSays(other, verdictApprove, "")
	e.landIt(other.ID)
	id = cardPage(other.ID)
	assert.Equal(t, []string{id + "/revert"}, ids())
	assert.NotContains(t, e.a.keyLine(testWS, id), takeBackKey)
}

func TestMorningTakesItBack(t *testing.T) {
	e, _ := newMergeScreens(t)
	b := e.mergeGate(time.Hour, opusModel)
	back, landed := e.toMerge(b, "Take back"), e.toMerge(b, "Landed")
	for _, c := range []Card{back, landed} {
		e.fallbackSays(c, verdictApprove, "")
	}
	e.landIt(landed.ID)
	act := func(action, value string) {
		_, err := e.event(pageMorning, action, value)
		require.NoError(t, err)
	}
	picked := func(c Card) string {
		act(actionMorningRow, groupSettled+"/"+c.ID)
		return treeJSON(t, e.a.pageTreeFor(t.Context(), testWS, pageMorning, true))
	}

	page := picked(landed)
	assert.NotContains(t, page, labelTakeBack)
	assert.Contains(t, page, "Open to revert")
	act(actionKey, "g")
	assert.Equal(t, stateDone, e.cardNow(landed.ID).State)

	page = picked(back)
	assert.Contains(t, page, labelTakeBack)
	assert.Contains(t, page, "Opus approved the merge · waits to land")
	act(actionKey, "g")
	assert.Equal(t, stateWaitsForApproval, e.cardNow(back.ID).State)
}

package main_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

const fixesNote = "echo y > note.md"

func (d doneSetup) cardAtCap(t *testing.T) string {
	t.Helper()
	require.NoError(t, d.verdict(t, d.reviewer(t), "changes", "note.md:1 — says x"))
	testutil.Eventually(t, func() bool { h := d.held(t); return h != nil && h.Request != "" }, wait)
	return d.held(t).Request
}

func TestQueuedGatePromptKeepsTheHoldAcrossARestart(t *testing.T) {
	t.Parallel()
	d := startDone(t, nil, map[string]any{"resume": true, "prompt": []map[string]any{{"match": "From the gate", "run": fixesNote}}}, nil)
	raw, _, err := d.f.h.KV.Get(t.Context(), "agents", "session/"+d.workspace+"/"+d.session)
	require.NoError(t, err)
	var rec map[string]any
	require.NoError(t, json.Unmarshal(raw, &rec))
	h, _ := rec["held"].(map[string]any)
	require.NotNil(t, h)
	h["last"], h["findings"] = "changes", []string{"note.md:1 — says x"}
	text := "[Clubmate] From the gate · " + filepath.Base(d.repo) + " · Done · any turn · round 1 of 2 · changes\n- note.md:1 — says x"
	rec["queue"] = []map[string]any{{"id": "q1", "text": text, "gate": true}}
	rec["updatedAt"] = time.Now().Add(time.Hour).UTC()
	raw, err = json.Marshal(rec)
	require.NoError(t, err)
	require.NoError(t, d.f.h.KV.Set(t.Context(), "agents", "session/"+d.session, raw))

	d.f.restartPlugin(t, d.workspace)

	testutil.Eventually(t, func() bool { h := d.held(t); return h != nil && h.Round == 2 }, wait)
	prompts := d.gatePrompts(t)
	require.Len(t, prompts, 1)
	assert.Equal(t, 1, strings.Count(prompts[0], "From the gate"))
}

func TestDocsQueuedByACutOffTurnShowAfterRestart(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))
	testutil.Eventually(t, func() bool { return g.queued(t) }, wait)

	g.restartPlugin(t, g.ws)

	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") }, wait)
}

func TestDocsStayQueuedAcrossALimitWait(t *testing.T) {
	t.Parallel()
	g := gatedDocs{hold: filepath.Join(t.TempDir(), "hold")}
	script := []map[string]any{{"run": writesNote}, {"wait": g.hold}, {"fail": limitError()}}
	g.fixture = start(t, map[string]any{"resume": true, "prompt": script},
		testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"))
	repo := newRepo(t)
	g.spec = filepath.Join(repo, "spec.md")
	write(t, g.spec, "# Spec\n")
	g.ws = g.workspace(t, repo)
	g.gate = g.doneGate(t, g.ws, repo, nil)
	g.sid = g.newSession(t, g.ws)
	g.prompt(t, g.ws, g.sid, "write")
	testutil.Eventually(t, func() bool { return len(g.calls(t, "run")) > 0 }, wait)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))

	write(t, g.hold, "")

	g.waitRecord(t, g.ws, g.sid, "a scheduled wait", func(r record) bool { return r.LimitWait != nil && r.LimitWait.Job != "" })
	testutil.Never(t, func() bool { return g.shown(t, "docs.opened") }, quiet)
}

func (f *fixture) toolCard(t *testing.T, workspace, session string, holds int) record {
	t.Helper()
	return f.waitRecord(t, workspace, session, "the card", func(r record) bool {
		return len(r.Calls) == holds && !slices.ContainsFunc(r.Calls, func(c callRow) bool { return c.Request == "" || c.Request != r.Calls[0].Request })
	})
}

func (f *fixture) cardNote(t *testing.T, request string) {
	t.Helper()
	testutil.WaitEvents(t, f.h.Bus, "notify.posted", func(events []bus.Event) bool {
		return slices.ContainsFunc(events, func(e bus.Event) bool {
			var p struct{ Kind, Request string }
			require.NoError(t, json.Unmarshal(e.Payload, &p))
			return p == struct{ Kind, Request string }{"needs-input", request}
		})
	})
}

func resolvedRequests(t *testing.T, events []bus.Event, session string) []string {
	var out []string
	for _, e := range events {
		var c struct{ Session, Kind, Request, RequestKind string }
		require.NoError(t, json.Unmarshal(e.Payload, &c))
		if c.Session == session && c.Kind == "resolved" && c.RequestKind == "gate" {
			out = append(out, c.Request)
		}
	}
	return out
}

func (f *fixture) gateVerdicts(t *testing.T, workspace, gate string) [][2]string {
	t.Helper()
	var h gateHistory
	require.NoError(t, f.run(t, workspace, "agents.gate-verdicts", map[string]any{"id": gate}, &h))
	out := make([][2]string, 0, len(h.Verdicts))
	for _, v := range h.Verdicts {
		out = append(out, [2]string{v.Outcome, v.By})
	}
	return out
}

func TestToolGateCardAtCap(t *testing.T) {
	t.Parallel()
	f := start(t, callScript(bashSteps("alpha", "a1", "git push", false)))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	gate := f.addPushGate(t, workspace, repo).ID
	f.gateRounds(t, workspace, gate, 1)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "alpha")
	f.waitHeldCall(t, workspace, session, 1)

	f.callChanges(t, workspace, f.callReviewer(t, workspace, session, gate, ""), "main.go:1 — breaks")

	req := f.toolCard(t, workspace, session, 1).Calls[0].Request
	rec := f.session(t, workspace, session)
	assert.Equal(t, []any{"running", true, []string{req}, []string{req}, true}, []any{rec.Status, rec.NeedsYou, rec.Pending, rec.CardRequests, rec.Calls[0].Held})
	card := f.phoneTranscript(t, workspace, session).Request.Props
	require.NotNil(t, rec.PendingSummary)
	assert.Equal(t, card["title"], rec.PendingSummary.Text)
	assert.True(t, strings.HasSuffix(card["title"].(string), " still asks for changes after 1 round"), card["title"])
	assert.True(t, strings.HasPrefix(card["caption"].(string), filepath.Base(repo)+" · Tool call · git push · held since "), card["caption"])
	assert.Equal(t, []any{"git push\n\n- main.go:1 — breaks", "Run it without another review?"}, []any{card["detail"], card["question"]})
	options, _ := card["options"].([]any)
	var got [][3]string
	for _, o := range options {
		m, _ := o.(map[string]any)
		got = append(got, [3]string{m["id"].(string), m["label"].(string), m["shortcut"].(string)})
	}
	assert.Equal(t, [][3]string{{"merge", "Run anyway", "opt+1"}, {"more", "One more round", "opt+2"}, {"leave", "Stop", "opt+3"}}, got)
	assert.Equal(t, "danger", options[2].(map[string]any)["tone"])
	testutil.Eventually(t, func() bool { return f.sidebarItem(t, workspace, session).Detail == "↑ asks" }, wait)
	f.cardNote(t, req)
	require.Error(t, f.runAs(t, workspace, session, "agents.gate-answer", map[string]any{"request": req, "action": "accept"}, nil))
}

func TestCardResolveNamesItsRequest(t *testing.T) {
	t.Parallel()
	f := start(t, pairScript())
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	gates := f.heldPair(t, workspace, repo)
	for _, g := range gates {
		f.gateRounds(t, workspace, g, 1)
	}
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "push")
	f.waitHeldCall(t, workspace, session, 2)
	f.callChanges(t, workspace, f.callReviewer(t, workspace, session, gates[0], ""), "x")
	f.callChanges(t, workspace, f.callReviewer(t, workspace, session, gates[1], ""), "y")
	got := f.waitRecord(t, workspace, session, "two cards", func(r record) bool { return len(r.Pending) == 2 })
	push := got.Calls[slices.IndexFunc(got.Calls, func(c callRow) bool { return c.Gate == gates[0] })].Request
	other := got.Calls[slices.IndexFunc(got.Calls, func(c callRow) bool { return c.Gate == gates[1] })].Request
	f.cardNote(t, push)
	f.cardNote(t, other)

	require.NoError(t, f.run(t, workspace, "agents.gate-answer", map[string]any{"request": push, "action": "accept"}, nil))

	testutil.WaitEvents(t, f.h.Bus, "agents.changed", func(events []bus.Event) bool {
		return slices.Contains(resolvedRequests(t, events, session), push)
	})
	assert.Equal(t, []string{other}, f.session(t, workspace, session).Pending)
	testutil.Never(t, func() bool {
		return slices.Contains(resolvedRequests(t, testutil.WaitEvents(t, f.h.Bus, "agents.changed", func([]bus.Event) bool { return true }), session), other)
	}, quiet)
}

func TestRunAnywayWithNobodyWaitingServesTheRetry(t *testing.T) {
	t.Parallel()
	first, w := withdrawn(t, "alpha", "a1", "git push")
	f := start(t, callScript(first, bashSteps("beta", "b1", "git push", false)))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	gate := f.addPushGate(t, workspace, repo).ID
	f.gateRounds(t, workspace, gate, 1)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "alpha")
	f.waitHeldCall(t, workspace, session, 1)
	f.callChanges(t, workspace, f.callReviewer(t, workspace, session, gate, ""), "x")
	card := f.toolCard(t, workspace, session, 1)
	write(t, w, "")
	f.waitRecord(t, workspace, session, "the card without its call", func(r record) bool { return len(r.Calls) == 1 && !r.Calls[0].Held })

	require.NoError(t, f.run(t, workspace, "agents.gate-answer", map[string]any{"request": card.Calls[0].Request, "action": "accept"}, nil))

	f.waitRecord(t, workspace, session, "no hold", func(r record) bool { return len(r.Calls) == 0 && len(r.Pending) == 0 })
	assert.Equal(t, 0, f.allowed(t))
	f.agentPrompt(t, workspace, session, "beta")
	testutil.Eventually(t, func() bool { return f.allowed(t) == 1 }, wait)
	assert.Len(t, f.reviewPrompts(t), 1)
}

func TestStopCancelsTheCallAndEndsTheTurn(t *testing.T) {
	t.Parallel()
	f := start(t, callScript(bashSteps("alpha", "a1", "git push", false)))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	gate := f.addPushGate(t, workspace, repo).ID
	f.gateRounds(t, workspace, gate, 1)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "alpha")
	f.waitHeldCall(t, workspace, session, 1)
	f.callChanges(t, workspace, f.callReviewer(t, workspace, session, gate, ""), "x")
	card := f.toolCard(t, workspace, session, 1)
	assert.Equal(t, "needs-you", f.session(t, workspace, session).Gate)

	require.NoError(t, f.run(t, workspace, "agents.gate-answer", map[string]any{"request": card.Calls[0].Request, "action": "stop"}, nil))

	f.answered(t, "cancelled", 1)
	f.waitCall(t, "session/cancel", func(fakeCall) bool { return true })
	got := f.waitRecord(t, workspace, session, "the turn ended", func(r record) bool { return r.Status != "running" })
	assert.Empty(t, got.Calls)
	assert.Empty(t, got.Pending)
	assert.Equal(t, 0, f.allowed(t))
	assert.Equal(t, [2]string{"stopped", "user"}, f.gateVerdicts(t, workspace, gate)[0])
}

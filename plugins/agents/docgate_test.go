package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

type gatedDocs struct {
	*fixture
	ws, sid, gate, spec, hold string
}

func startGatedDocs(t *testing.T, sessions []string, steps ...map[string]any) gatedDocs {
	t.Helper()
	g := gatedDocs{hold: filepath.Join(t.TempDir(), "hold")}
	script := append(append([]map[string]any{{"run": writesNote}}, steps...), map[string]any{"wait": g.hold})
	g.fixture = start(t, map[string]any{"resume": true, "prompt": script}, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	repo := newRepo(t)
	g.spec = filepath.Join(repo, "spec.md")
	write(t, g.spec, "# Spec\n")
	g.ws = g.workspace(t, repo)
	g.gate = g.doneGate(t, g.ws, repo, map[string]any{"sessions": sessions})
	g.sid = g.newSession(t, g.ws)
	g.keys(t, g.ws, g.sid, false)
	g.prompt(t, g.ws, g.sid, "write")
	testutil.Eventually(t, func() bool { return len(g.calls(t, "run")) > 0 }, wait)
	return g
}

func (g gatedDocs) agentDoc(t *testing.T, command string) string {
	t.Helper()
	var res struct {
		Note string `json:"note"`
	}
	require.NoError(t, g.runAs(t, g.ws, g.sid, command, map[string]any{"path": g.spec}, &res))
	return res.Note
}

func (g gatedDocs) shown(t *testing.T, topic string) bool {
	t.Helper()
	return g.shownAt(t, topic, g.spec)
}

func (g gatedDocs) shownAt(t *testing.T, topic, path string) bool {
	t.Helper()
	return slices.ContainsFunc(testutil.WaitEvents(t, g.h.Bus, topic, func([]bus.Event) bool { return true }), func(e bus.Event) bool {
		var p struct {
			Path string `json:"path"`
		}
		require.NoError(t, json.Unmarshal(e.Payload, &p))
		return p.Path == path
	})
}

func (g gatedDocs) queued(t *testing.T) bool {
	t.Helper()
	raw, _, err := g.h.KV.Get(t.Context(), "agents", "session/"+g.ws+"/"+g.sid)
	require.NoError(t, err)
	return strings.Contains(string(raw), `"gatedDocs"`)
}

const queuedNote = "queued: shown when this turn is reviewed"

func (f *fixture) keys(t *testing.T, ws, sid string, typing bool) {
	t.Helper()
	item := "session:" + sid
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": ws, "onScreen": []string{item}, "keys": item, "typing": typing}, nil))
}

func TestDocOpenWaitsForRelease(t *testing.T) {
	t.Parallel()
	reply := map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Done."}}}
	g := startGatedDocs(t, nil, reply)

	assert.Equal(t, []string{queuedNote, queuedNote}, []string{g.agentDoc(t, "docs.open"), g.agentDoc(t, "docs.present")})
	write(t, g.hold, "")
	g.waitHeld(t, g.ws, g.sid)
	g.restartPlugin(t, g.ws)
	g.waitHeld(t, g.ws, g.sid)
	cards := func() []sdui.DocCard {
		agent := ofKind(g.transcript(t, g.ws, g.sid).Entries, "agent")
		require.Len(t, agent, 1)
		return agent[0].DocCards
	}
	testutil.Never(t, func() bool { return len(cards()) > 0 || g.shown(t, "docs.opened") || g.shown(t, "docs.presented") }, quiet)

	g.deleteGate(t, g.ws, g.gate)

	testutil.Eventually(t, func() bool { c := cards(); return g.shown(t, "docs.opened") && len(c) == 1 && c[0].Presented }, wait)
}

func TestDocOpenFlushedWhenTurnNotHeld(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))

	require.NoError(t, g.run(t, g.ws, "agents.cancel", map[string]any{"session": g.sid}, nil))

	g.waitStatus(t, g.ws, g.sid, "done")
	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") }, wait)
}

func TestDocOpenWithoutDoneGateOpensAtOnce(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})

	assert.Empty(t, g.agentDoc(t, "docs.open"))

	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") && g.session(t, g.ws, g.sid).Status == "running" }, wait)
	write(t, g.hold, "")
}

func TestClosingSessionDropsQueuedDocs(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))

	require.NoError(t, g.run(t, g.ws, "agents.close", map[string]any{"session": g.sid}, nil))

	g.waitStatus(t, g.ws, g.sid, "closed")
	testutil.Never(t, func() bool { return g.shown(t, "docs.opened") }, quiet)
}

func TestQueuedDocWaitsForTheDocsPlugin(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))
	require.NoError(t, g.h.Sup.SetEnabled(t.Context(), "docs", false))
	require.NoError(t, g.run(t, g.ws, "agents.cancel", map[string]any{"session": g.sid}, nil))
	g.waitStatus(t, g.ws, g.sid, "done")
	testutil.Never(t, func() bool { return !g.queued(t) }, quiet)

	require.NoError(t, g.h.Sup.SetEnabled(t.Context(), "docs", true))

	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") && !g.queued(t) }, wait)
}

func TestDocQueuedWhenGitFails(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	write(t, filepath.Join(filepath.Dir(g.spec), ".git", "HEAD"), "garbage\n")

	assert.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))
}

func TestQueuedDocShowsWhenTheAgentAsks(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		step  map[string]any
		shown bool
	}{
		"question":   {map[string]any{"elicitation": askScript(false)}, true},
		"permission": {map[string]any{"permission": permissionScript()}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ask := filepath.Join(t.TempDir(), "ask")
			g := startGatedDocs(t, nil, map[string]any{"wait": ask}, tc.step)
			require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))

			write(t, ask, "")

			g.waitStatus(t, g.ws, g.sid, "waiting")
			if tc.shown {
				testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") }, wait)
			} else {
				testutil.Never(t, func() bool { return g.shown(t, "docs.opened") }, quiet)
			}
		})
	}
}

func TestReplayedDocCardStaysOnItsTurn(t *testing.T) {
	t.Parallel()
	reply := map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Done."}}}
	g := startGatedDocs(t, nil, reply)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.present"))
	g.prompt(t, g.ws, g.sid, "again")
	g.deleteGate(t, g.ws, g.gate)

	write(t, g.hold, "")

	onFirstTurn := func() bool {
		agent := ofKind(g.transcript(t, g.ws, g.sid).Entries, "agent")
		return len(agent) == 2 && len(agent[0].DocCards) == 1 && agent[0].DocCards[0].Presented && len(agent[1].DocCards) == 0
	}
	testutil.Eventually(t, onFirstTurn, wait)
	g.restartPlugin(t, g.ws)
	testutil.Eventually(t, onFirstTurn, wait)
}

func TestDocOfAnAFKParentsChildOpensAtOnce(t *testing.T) {
	t.Parallel()
	hold := filepath.Join(t.TempDir(), "hold")
	f := start(t, map[string]any{"prompt": []map[string]any{{"wait": hold}}}, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	t.Cleanup(func() { write(t, hold, "") })
	repo := newRepo(t)
	spec := filepath.Join(repo, "spec.md")
	write(t, spec, "# Spec\n")
	ws := f.workspace(t, repo)
	f.doneGate(t, ws, repo, map[string]any{"sessions": []string{"child"}})
	parent := f.newSession(t, ws)
	require.NoError(t, f.run(t, ws, "agents.afk", map[string]any{"session": parent, "on": true}, nil))
	kid := f.newChild(t, ws, parent, map[string]any{"title": "Kid", "prompt": "work"}).Session
	f.waitStatus(t, ws, kid, "running")
	f.h.Event(t, ws, "agents.sidebar", "sessions", "select", kid)
	f.keys(t, ws, kid, false)
	var res struct {
		Note string `json:"note"`
	}

	require.NoError(t, f.runAs(t, ws, kid, "docs.open", map[string]any{"path": spec}, &res))

	assert.Empty(t, res.Note)
}

const unseenNote = "queued: opens when the user selects your session"

func TestDocOpensAtOnceOnlyForKeysHolder(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	require.NoError(t, g.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": g.ws, "onScreen": []string{"session:" + g.sid}, "keys": "sidebar:agents"}, nil))
	assert.Equal(t, unseenNote, g.agentDoc(t, "docs.open"))
	g.keys(t, g.ws, g.sid, true)
	assert.Equal(t, unseenNote, g.agentDoc(t, "docs.open"))
	testutil.Never(t, func() bool { return g.shown(t, "docs.opened") }, quiet)

	g.keys(t, g.ws, g.sid, false)

	assert.Empty(t, g.agentDoc(t, "docs.open"))
	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") }, wait)
	write(t, g.hold, "")
}

func TestDocOpenOfAnUnselectedSessionOpensOnSelect(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	g.keys(t, g.ws, g.newSession(t, g.ws), false)

	assert.Equal(t, []string{unseenNote, ""}, []string{g.agentDoc(t, "docs.open"), g.agentDoc(t, "docs.present")})
	testutil.Eventually(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 1 }, wait)
	g.restartPlugin(t, g.ws)
	testutil.Never(t, func() bool { return g.shown(t, "docs.opened") }, quiet)

	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)

	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") && len(g.session(t, g.ws, g.sid).DocsWaiting) == 0 }, wait)
	write(t, g.hold, "")
}

func laterDocs(t *testing.T, n sdui.Node) *sdui.HeaderDocs {
	t.Helper()
	headers := cardsOf(n, "header")
	if len(headers) == 0 || headers[0].Props["docs"] == nil {
		return nil
	}
	raw, err := json.Marshal(headers[0].Props["docs"])
	require.NoError(t, err)
	var docs sdui.HeaderDocs
	require.NoError(t, json.Unmarshal(raw, &docs))
	return &docs
}

func TestNewestKeptDocOpensAndOlderWaitInTheHeaderChip(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	g.keys(t, g.ws, g.newSession(t, g.ws), false)
	notes := filepath.Join(filepath.Dir(g.spec), "notes.md")
	write(t, notes, "# Notes\n")
	for _, path := range []string{g.spec, notes} {
		require.NoError(t, g.runAs(t, g.ws, g.sid, "docs.open", map[string]any{"path": path}, nil))
	}
	testutil.Eventually(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 2 }, wait)

	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	testutil.Eventually(t, func() bool {
		return g.shownAt(t, "docs.opened", notes) && len(g.session(t, g.ws, g.sid).DocsWaiting) == 0
	}, wait)
	testutil.Never(t, func() bool { return g.shownAt(t, "docs.opened", g.spec) }, quiet)
	g.restartPlugin(t, g.ws)
	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	main := g.h.WaitSlot(t, g.ws, "agents.main", func(n sdui.Node) bool { return laterDocs(t, n) != nil })
	chip := laterDocs(t, main)
	assert.Equal(t, "notes.md +1", chip.Label)
	assert.Equal(t, []sdui.HeaderDoc{{Label: "spec.md", Value: g.sid + "|" + g.spec, Help: g.spec}}, chip.Items)

	g.h.Event(t, g.ws, "agents.main", chip.ID, chip.Action, chip.Items[0].Value)

	testutil.Eventually(t, func() bool { return g.shownAt(t, "docs.opened", g.spec) }, wait)
	g.h.WaitSlot(t, g.ws, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "header")) > 0 && laterDocs(t, n) == nil })
	write(t, g.hold, "")
}

func TestDocOpenedByAnotherSessionStopsWaiting(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	other := g.newSession(t, g.ws)
	g.keys(t, g.ws, other, false)
	dir := filepath.Dir(g.spec)
	notes, plan := filepath.Join(dir, "notes.md"), filepath.Join(dir, "plan.md")
	write(t, notes, "# Notes\n")
	write(t, plan, "# Plan\n")
	for _, path := range []string{g.spec, notes, plan} {
		require.NoError(t, g.runAs(t, g.ws, g.sid, "docs.open", map[string]any{"path": path}, nil))
	}
	waiting := func() []string {
		var out []string
		for _, d := range g.session(t, g.ws, g.sid).DocsWaiting {
			out = append(out, filepath.Base(d.Path))
		}
		return out
	}
	testutil.Eventually(t, func() bool { return len(waiting()) == 3 }, wait)

	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", other)
	g.keys(t, g.ws, other, false)
	require.NoError(t, g.runAs(t, g.ws, other, "docs.open", map[string]any{"path": plan}, nil))
	testutil.Eventually(t, func() bool { return slices.Equal(waiting(), []string{"notes.md", "spec.md"}) }, wait)

	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	main := g.h.WaitSlot(t, g.ws, "agents.main", func(n sdui.Node) bool { return laterDocs(t, n) != nil })
	assert.Equal(t, "notes.md +1", laterDocs(t, main).Label)

	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", other)
	g.keys(t, g.ws, other, false)
	require.NoError(t, g.runAs(t, g.ws, other, "docs.open", map[string]any{"path": g.spec + "#top"}, nil))
	g.restartPlugin(t, g.ws)
	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	g.h.WaitSlot(t, g.ws, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "header")) > 0 && laterDocs(t, n) == nil })
	assert.Empty(t, waiting())
	write(t, g.hold, "")
}

func TestDocKeptForAnotherSessionOpensAndStopsItsOwnCopy(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	other := g.newSession(t, g.ws)
	third := g.newSession(t, g.ws)
	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", third)
	g.keys(t, g.ws, third, false)
	require.NoError(t, g.runAs(t, g.ws, other, "docs.open", map[string]any{"path": g.spec}, nil))
	require.NoError(t, g.runAs(t, g.ws, g.sid, "docs.open", map[string]any{"path": g.spec, "session": other}, nil))
	testutil.Eventually(t, func() bool {
		return len(g.session(t, g.ws, g.sid).DocsWaiting) == 1 && len(g.session(t, g.ws, other).DocsWaiting) == 1
	}, wait)

	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)

	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") && len(g.session(t, g.ws, other).DocsWaiting) == 0 }, wait)
	write(t, g.hold, "")
}

func (g gatedDocs) askDocs(t *testing.T) []sdui.DocCard {
	t.Helper()
	asks := ofKind(g.transcript(t, g.ws, g.sid).Entries, "elicitation")
	if len(asks) == 0 {
		return nil
	}
	return asks[0].AskDocs
}

func TestQuestionCardCarriesTheDocsItsSessionKeeps(t *testing.T) {
	t.Parallel()
	ask := filepath.Join(t.TempDir(), "ask")
	g := startGatedDocs(t, []string{"child"}, map[string]any{"wait": ask}, map[string]any{"elicitation": askScript(false)})
	g.keys(t, g.ws, g.newSession(t, g.ws), false)
	require.Equal(t, unseenNote, g.agentDoc(t, "docs.open"))
	write(t, ask, "")
	g.waitStatus(t, g.ws, g.sid, "waiting")
	spec, err := filepath.EvalSymlinks(g.spec)
	require.NoError(t, err)
	want := []sdui.DocCard{{Path: spec, Kind: "markdown", Title: "Spec", Rel: "spec.md"}}
	testutil.Eventually(t, func() bool { return slices.Equal(g.askDocs(t), want) }, wait)

	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") && len(g.session(t, g.ws, g.sid).DocsWaiting) == 0 }, wait)
	testutil.Eventually(t, func() bool { return slices.Equal(g.askDocs(t), want) }, wait)
	form := elicitationForm(t, g.fixture, g.ws)
	buttons := slices.DeleteFunc(cardsOf(form, "button"), func(b sdui.Node) bool { return b.Props["action"] != "elicitationDoc" })
	require.Len(t, buttons, 1)
	assert.Equal(t, "Open Spec", buttons[0].Props["label"])

	showsSpec := func(n sdui.Node) bool { return strings.Contains(string(rawTree(t, n)), "spec.md") }
	g.h.WaitSlot(t, g.ws, "docs.popup", showsSpec)
	g.h.Event(t, g.ws, "docs.popup", "", "close", nil)
	g.h.WaitSlot(t, g.ws, "docs.popup", func(n sdui.Node) bool { return !showsSpec(n) })

	g.h.Event(t, g.ws, "agents.main", buttons[0].ID, "elicitationDoc", nil)

	g.h.WaitSlot(t, g.ws, "docs.popup", showsSpec)
	testutil.Never(t, func() bool { return len(g.calls(t, "elicitation_response")) > 0 }, quiet)
	write(t, g.hold, "")
}

func TestReleasedDocOfAnUnselectedSessionWaitsForSelect(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))
	g.keys(t, g.ws, g.newSession(t, g.ws), false)

	require.NoError(t, g.run(t, g.ws, "agents.cancel", map[string]any{"session": g.sid}, nil))

	testutil.Eventually(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 1 }, wait)
	testutil.Never(t, func() bool { return g.shown(t, "docs.opened") }, quiet)
	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") }, wait)
}

func TestClosingSessionDropsItsUnseenDocs(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	g.keys(t, g.ws, g.newSession(t, g.ws), false)
	require.Equal(t, unseenNote, g.agentDoc(t, "docs.open"))

	require.NoError(t, g.run(t, g.ws, "agents.close", map[string]any{"session": g.sid}, nil))

	testutil.Eventually(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 0 }, wait)
	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	testutil.Never(t, func() bool { return g.shown(t, "docs.opened") }, quiet)
}

func TestUnseenDocOpensWhenTheDocsPluginIsBack(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	g.keys(t, g.ws, g.newSession(t, g.ws), false)
	require.Equal(t, unseenNote, g.agentDoc(t, "docs.open"))
	require.NoError(t, g.h.Sup.SetEnabled(t.Context(), "docs", false))
	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	testutil.Never(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 0 }, quiet)

	require.NoError(t, g.h.Sup.SetEnabled(t.Context(), "docs", true))

	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") && len(g.session(t, g.ws, g.sid).DocsWaiting) == 0 }, wait)
	write(t, g.hold, "")
}

func TestDocSeenOnThePhoneClearsAKeptDoc(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	other := g.newSession(t, g.ws)
	g.keys(t, g.ws, other, false)
	require.Equal(t, unseenNote, g.agentDoc(t, "docs.open"))
	testutil.Eventually(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 1 }, wait)
	args := map[string]any{"session": g.sid, "path": g.spec + "#top"}

	require.Error(t, g.runAs(t, g.ws, other, "agents.doc-seen", args, nil))
	assert.Len(t, g.session(t, g.ws, g.sid).DocsWaiting, 1)
	require.ErrorContains(t, g.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.doc-seen", "workspaceId": g.ws, "args": args, "caller": other}, nil), "only the user marks a doc as seen")
	assert.Len(t, g.session(t, g.ws, g.sid).DocsWaiting, 1)
	require.NoError(t, g.run(t, g.ws, "agents.doc-seen", args, nil))

	testutil.Eventually(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 0 }, wait)
	g.restartPlugin(t, g.ws)
	assert.Empty(t, g.session(t, g.ws, g.sid).DocsWaiting)
	g.h.Event(t, g.ws, "agents.sidebar", "sessions", "select", g.sid)
	testutil.Never(t, func() bool { return g.shown(t, "docs.opened") }, quiet)
	write(t, g.hold, "")
}

func TestKeptDocWhoseFileIsGoneIsDropped(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, []string{"child"})
	g.keys(t, g.ws, g.newSession(t, g.ws), false)
	require.Equal(t, unseenNote, g.agentDoc(t, "docs.open"))
	testutil.Eventually(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 1 }, wait)
	require.NoError(t, os.Remove(g.spec))

	testutil.Eventually(t, func() bool { return len(g.session(t, g.ws, g.sid).DocsWaiting) == 0 }, wait)
	g.restartPlugin(t, g.ws)
	assert.Empty(t, g.session(t, g.ws, g.sid).DocsWaiting)
	write(t, g.hold, "")
}

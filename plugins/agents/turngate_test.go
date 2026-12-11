package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

func (f *fixture) gateSince(t *testing.T, workspace, session string) string {
	t.Helper()
	var list []struct {
		GateSince string `json:"gateSince"`
	}
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": session}, &list))
	require.Len(t, list, 1)
	return list[0].GateSince
}

const writesNote = "echo x > note.md"

type heldTurn struct {
	Gate    string `json:"gate"`
	Key     string `json:"key"`
	Run     string `json:"run"`
	Round   int    `json:"round"`
	Last    string `json:"last"`
	Request string `json:"request"`
	Wait    string `json:"wait"`
}

func (f *fixture) held(t *testing.T, workspace, session string) *heldTurn {
	t.Helper()
	var list []struct {
		Held *heldTurn `json:"held"`
	}
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": session}, &list))
	require.Len(t, list, 1)
	return list[0].Held
}

func (f *fixture) doneGate(t *testing.T, workspace, repo string, args map[string]any) string {
	t.Helper()
	var g gateListed
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo, "point": "turn", "sessions": args["sessions"], "wrote": args["wrote"], "rounds": args["rounds"], "graph": args["graph"]}, &g))
	return g.ID
}

func (f *fixture) waitHeld(t *testing.T, workspace, session string) {
	t.Helper()
	testutil.Eventually(t, func() bool { return f.held(t, workspace, session) != nil }, wait)
	assert.Equal(t, "running", f.session(t, workspace, session).Status)
}

func (f *fixture) pauseGate(t *testing.T, workspace, id string) {
	t.Helper()
	require.NoError(t, f.run(t, workspace, "agents.gate-update", map[string]any{"id": id, "paused": true}, nil))
}

func (f *fixture) deleteGate(t *testing.T, workspace, id string) {
	t.Helper()
	require.NoError(t, f.run(t, workspace, "agents.gate-delete", map[string]any{"id": id}, nil))
}

func doneTurns(t *testing.T, events []bus.Event, session string) int {
	t.Helper()
	n := 0
	for _, e := range events {
		var p struct {
			Session string `json:"session"`
			Status  string `json:"status"`
		}
		require.NoError(t, json.Unmarshal(e.Payload, &p))
		if p.Session == session && p.Status == "done" {
			n++
		}
	}
	return n
}

func TestHeldTurnSurvivesRestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{
		{"match": "work", "run": writesNote},
		{"match": "work", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Plan ready"}}},
	}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	gate := f.doneGate(t, workspace, repo, map[string]any{"sessions": []string{"child"}})
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "plan")
	parentID := f.waitStatus(t, workspace, parent, "done").AgentSessionID
	kid := f.newChild(t, workspace, parent, map[string]any{"title": "Kid", "prompt": "work"}).Session
	kidID := f.agentID(t, workspace, kid)
	f.waitHeld(t, workspace, kid)

	f.restartPlugin(t, workspace)
	f.waitHeld(t, workspace, kid)
	f.deleteGate(t, workspace, gate)

	f.waitStatus(t, workspace, kid, "done")
	testutil.Eventually(t, func() bool { return len(f.promptsTo(t, parentID, "[Clubmate] Child")) == 1 }, wait)
	assert.Empty(t, f.promptsTo(t, kidID, cutOffText))
	type turnEvent struct {
		Session string `json:"session"`
		Turn    int    `json:"turn"`
		Status  string `json:"status"`
		Reply   string `json:"reply"`
	}
	want := turnEvent{Session: kid, Turn: 1, Status: "done", Reply: "Plan ready"}
	testutil.WaitEvents(t, f.h.Bus, "agents.turn", func(events []bus.Event) bool {
		return slices.ContainsFunc(events, func(e bus.Event) bool {
			var got turnEvent
			return json.Unmarshal(e.Payload, &got) == nil && got == want
		})
	})
}

func TestPromptThenNoPlanStillGated(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "plan", "run": "mkdir -p docs/plans && echo x > docs/plans/a.md"}}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.doneGate(t, workspace, repo, map[string]any{"wrote": []string{"**/plans/*.md"}})
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "plan")
	f.waitHeld(t, workspace, session)
	since := f.gateSince(t, workspace, session)

	f.prompt(t, workspace, session, "talk")

	testutil.Eventually(t, func() bool {
		turns := f.transcript(t, workspace, session).Turns
		return len(turns) == 2 && turns[1].StopReason != "" && f.held(t, workspace, session) != nil
	}, wait)
	assert.Equal(t, "running", f.session(t, workspace, session).Status)
	assert.Equal(t, since, f.gateSince(t, workspace, session))
}

func TestBackgroundSettleIsGated(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "gate")
	f := start(t, map[string]any{
		"prompt": []map[string]any{{"run": writesNote}, backgroundCall("b1"), {"shell": "sleep 30; :"}},
		"after":  followUp(gate),
	})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.doneGate(t, workspace, repo, nil)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "watch CI")
	require.Equal(t, "running", endedTurn(t, f, workspace, session).Status)
	require.Nil(t, f.held(t, workspace, session))
	write(t, gate, "")

	f.waitHeld(t, workspace, session)
	testutil.Never(t, func() bool { return f.session(t, workspace, session).Status != "running" }, quiet)
}

func TestStopDropsHoldWithoutRelease(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"run": writesNote}}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.doneGate(t, workspace, repo, nil)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "write")
	f.waitHeld(t, workspace, session)

	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session, "turn": 1}, nil))

	f.waitStatus(t, workspace, session, "idle")
	assert.Nil(t, f.held(t, workspace, session))
	assert.NotEmpty(t, f.gateSince(t, workspace, session))
	assert.Zero(t, doneTurns(t, testutil.WaitEvents(t, f.h.Bus, "agents.turn", func([]bus.Event) bool { return true }), session))
}

func TestCloseDropsHold(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"run": writesNote}}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.doneGate(t, workspace, repo, nil)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "write")
	f.waitHeld(t, workspace, session)

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": session}, nil))

	f.waitStatus(t, workspace, session, "closed")
	assert.Nil(t, f.held(t, workspace, session))
}

func TestHeldSessionThatErrorsStaysErrorAfterRestart(t *testing.T) {
	t.Parallel()
	exit := filepath.Join(t.TempDir(), "exit")
	f := start(t, map[string]any{
		"prompt": []map[string]any{{"run": writesNote}},
		"after":  []map[string]any{{"wait": exit}, {"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "more"}}}, {"exit": 1}},
	})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.doneGate(t, workspace, repo, nil)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "write")
	f.waitHeld(t, workspace, session)
	write(t, exit, "")
	f.waitStatus(t, workspace, session, "error")
	testutil.Eventually(t, func() bool {
		raw, _, err := f.h.KV.Get(t.Context(), "agents", "session/"+workspace+"/"+session)
		require.NoError(t, err)
		return strings.Contains(string(raw), `"status":"error"`) && !strings.Contains(string(raw), `"held"`)
	}, wait)

	f.restartPlugin(t, workspace)

	testutil.Never(t, func() bool { return f.session(t, workspace, session).Status != "error" }, quiet)
	assert.Nil(t, f.held(t, workspace, session))
}

func TestStopAfterAPermissionOutlivedItsTurnIsNotHeld(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"run": writesNote}}, "after": []map[string]any{{"permission": permissionScript()}}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.doneGate(t, workspace, repo, nil)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "write")
	testutil.Eventually(t, func() bool {
		turns := f.transcript(t, workspace, session).Turns
		return len(turns) == 1 && turns[0].StopReason != "" && f.session(t, workspace, session).Status == "waiting"
	}, wait)

	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session}, nil))

	f.waitStatus(t, workspace, session, "done")
	testutil.Never(t, func() bool { return f.held(t, workspace, session) != nil }, quiet)
}

const doneReview = "Clubmate Done review"

type doneSetup struct {
	f         *fixture
	repo      string
	workspace string
	session   string
	gate      string
}

func startDone(t *testing.T, gate map[string]any, script map[string]any, review map[string]any) doneSetup {
	t.Helper()
	return startDoneIn(t, nil, "", gate, script, review)
}

func startDoneIn(t *testing.T, env []string, graph string, gate map[string]any, script map[string]any, review map[string]any) doneSetup {
	t.Helper()
	if review == nil {
		review = map[string]any{"match": doneReview, "wait": filepath.Join(t.TempDir(), "never")}
	}
	steps := []map[string]any{review, {"match": "WORK", "run": writesNote}}
	if extra, ok := script["prompt"].([]map[string]any); ok {
		steps = append(steps, extra...)
	}
	script["prompt"] = steps
	f := startEnv(t, env, script, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	if graph != "" {
		writeGraph(t, repo, "held", graph)
		git(t, repo, "add", ".")
		git(t, repo, "commit", "-qm", "graph held")
		gate["graph"] = "held"
	}
	workspace := f.workspace(t, repo)
	d := doneSetup{f: f, repo: repo, workspace: workspace, gate: f.doneGate(t, workspace, repo, gate)}
	var res struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"title": "Planner"}, &res))
	d.session = res.Session
	f.prompt(t, workspace, d.session, "WORK")
	f.waitHeld(t, workspace, d.session)
	return d
}

func (d doneSetup) reviewer(t *testing.T) record {
	t.Helper()
	var found record
	testutil.Eventually(t, func() bool {
		var list []record
		require.NoError(t, d.f.run(t, d.workspace, "agents.sessions", map[string]any{}, &list))
		i := slices.IndexFunc(list, func(r record) bool {
			return r.GateFor != nil && r.GateFor.Lander == d.session && r.GateFor.Verdict && !r.GateFor.Done && r.Status != "closed"
		})
		if i >= 0 {
			found = list[i]
		}
		return i >= 0
	}, wait)
	return found
}

func (d doneSetup) verdict(t *testing.T, r record, outcome string, findings ...string) error {
	t.Helper()
	return d.f.runAs(t, d.workspace, r.ID, "agents.land-verdict", map[string]any{"key": r.GateFor.Key, "outcome": outcome, "findings": findings}, nil)
}

func (d doneSetup) held(t *testing.T) *heldTurn {
	t.Helper()
	return d.f.held(t, d.workspace, d.session)
}

func (d doneSetup) gatePrompts(t *testing.T) []string {
	t.Helper()
	return d.f.promptsTo(t, d.f.agentID(t, d.workspace, d.session), "[Clubmate] From the gate · ")
}

func TestDoneGateApprovedReleases(t *testing.T) {
	t.Parallel()
	d := startDone(t, nil, map[string]any{}, nil)
	r := d.reviewer(t)

	require.NoError(t, d.verdict(t, r, "approved"))

	d.f.waitStatus(t, d.workspace, d.session, "done")
	d.f.waitStatus(t, d.workspace, r.ID, "closed")
	assert.Nil(t, d.held(t))
	testutil.WaitEvents(t, d.f.h.Bus, "agents.turn", func(events []bus.Event) bool { return doneTurns(t, events, d.session) == 1 })
}

func laterCycle(release string) map[string]any {
	return map[string]any{"after": []map[string]any{
		{"match": "WORK", "run": "while [ ! -e " + release + " ]; do sleep 0.05; done; echo later > later.md"},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "CI is green"}}},
		{"match": "WORK", "sleep": 1500},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 10, "cost": map[string]any{"amount": 1, "currency": "USD"}}},
	}}
}

func approveThenCycle(t *testing.T, gate map[string]any) (doneSetup, string) {
	t.Helper()
	cycle := filepath.Join(t.TempDir(), "cycle")
	d := startDone(t, gate, laterCycle(cycle), nil)
	require.NoError(t, d.verdict(t, d.reviewer(t), "approved"))
	d.f.waitStatus(t, d.workspace, d.session, "done")
	reviewed := d.f.gateSince(t, d.workspace, d.session)
	write(t, cycle, "")
	d.f.waitHeld(t, d.workspace, d.session)
	return d, reviewed
}

func TestCycleAfterAReviewedDoneIsHeldByAWroteGate(t *testing.T) {
	t.Parallel()
	d, reviewed := approveThenCycle(t, map[string]any{"wrote": []string{"**/*.md"}})

	assert.Equal(t, d.gate, d.held(t).Gate)
	assert.Equal(t, reviewed, d.f.gateSince(t, d.workspace, d.session))
	assert.Equal(t, git(t, d.repo, "rev-parse", "refs/clubmate/cp/"+d.session+"/reviewed"), reviewed)
}

func TestWorktreeMovedWhileHeldReruns(t *testing.T) {
	t.Parallel()
	d := startDone(t, nil, map[string]any{}, nil)
	r := d.reviewer(t)
	write(t, filepath.Join(d.repo, "note.md"), "moved\n")

	err := d.verdict(t, r, "approved")

	assert.ErrorContains(t, err, "changed")
	moved := d.held(t)
	require.NotNil(t, moved)
	assert.NotEqual(t, r.GateFor.Key, moved.Key)
	next := d.reviewer(t)
	assert.Equal(t, []string{r.ID, r.GateFor.Run, moved.Key}, []string{next.ID, next.GateFor.Run, next.GateFor.Key})
}

func TestDeleteGateReleasesHeldTurn(t *testing.T) {
	t.Parallel()
	d := startDone(t, nil, map[string]any{}, nil)
	r := d.reviewer(t)

	require.NoError(t, d.f.run(t, d.workspace, "agents.gate-delete", map[string]any{"id": d.gate}, nil))

	d.f.waitStatus(t, d.workspace, d.session, "done")
	d.f.waitStatus(t, d.workspace, r.ID, "closed")
	assert.Equal(t, "stopped", gateSetup{f: d.f, workspace: d.workspace}.runStatus(t, r.GateFor.Run))
}

func TestHeldCycleRecomputesKey(t *testing.T) {
	t.Parallel()
	cycle := filepath.Join(t.TempDir(), "cycle")
	d := startDone(t, nil, map[string]any{"after": []map[string]any{
		{"match": "WORK", "wait": cycle},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "one more thing"}}},
		{"match": "WORK", "run": "echo z > note.md"},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 10, "cost": map[string]any{"amount": 1, "currency": "USD"}}},
	}}, nil)
	r := d.reviewer(t)

	write(t, cycle, "")

	testutil.Eventually(t, func() bool {
		h := d.held(t)
		return h != nil && h.Key != r.GateFor.Key && d.reviewer(t).GateFor.Key == h.Key
	}, wait)
	assert.Equal(t, r.GateFor.Run, d.held(t).Run)
}

func TestDeleteWhileHeldCycleRunsReleasesAfterIt(t *testing.T) {
	t.Parallel()
	cycle, settle := filepath.Join(t.TempDir(), "cycle"), filepath.Join(t.TempDir(), "settle")
	d := startDone(t, nil, map[string]any{"after": []map[string]any{
		{"match": "WORK", "wait": cycle},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "one more thing"}}},
		{"match": "WORK", "wait": settle},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 10, "cost": map[string]any{"amount": 1, "currency": "USD"}}},
	}}, nil)
	write(t, cycle, "")
	testutil.Eventually(t, func() bool {
		return slices.ContainsFunc(d.f.transcript(t, d.workspace, d.session).Entries, func(e entry) bool { return e.Text == "one more thing" })
	}, wait)

	d.f.deleteGate(t, d.workspace, d.gate)
	testutil.Never(t, func() bool { return d.f.session(t, d.workspace, d.session).Status != "running" }, quiet)
	write(t, settle, "")

	d.f.waitStatus(t, d.workspace, d.session, "done")
	assert.Nil(t, d.held(t))
}

func TestGateEditReholdsUnderAnotherMatchingGate(t *testing.T) {
	t.Parallel()
	d := startDone(t, map[string]any{"wrote": []string{"**/*.md"}}, map[string]any{}, nil)
	other := d.f.doneGate(t, d.workspace, d.repo, nil)
	require.Equal(t, d.gate, d.held(t).Gate)

	require.NoError(t, d.f.run(t, d.workspace, "agents.gate-update", map[string]any{"id": d.gate, "wrote": []string{"**/plans/*.md"}}, nil))

	testutil.Eventually(t, func() bool { h := d.held(t); return h != nil && h.Gate == other }, wait)
	assert.Equal(t, "running", d.f.session(t, d.workspace, d.session).Status)
}

func TestReviewerTurnEndedThroughBackgroundIsNudged(t *testing.T) {
	t.Parallel()
	follow := filepath.Join(t.TempDir(), "follow")
	review := backgroundCall("b1")
	review["match"] = doneReview
	d := startDone(t, nil, map[string]any{
		"prompt": []map[string]any{{"match": doneReview, "shell": "sleep 30; :"}},
		"after": []map[string]any{
			{"match": doneReview, "wait": follow},
			{"match": doneReview, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "tests pass"}}},
			{"match": doneReview, "update": map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 10, "cost": map[string]any{"amount": 1, "currency": "USD"}}},
		},
	}, review)
	r := d.reviewer(t)
	require.Equal(t, "running", endedTurn(t, d.f, d.workspace, r.ID).Status)

	write(t, follow, "")

	testutil.Eventually(t, func() bool {
		return len(d.f.promptsTo(t, d.f.agentID(t, d.workspace, r.ID), "Done review ended without a verdict")) == 1
	}, wait)
}

func TestStopHeldMidCycleThenPermissionSettlesIdle(t *testing.T) {
	t.Parallel()
	cycle, after := filepath.Join(t.TempDir(), "cycle"), filepath.Join(t.TempDir(), "after")
	d := startDone(t, nil, map[string]any{"after": []map[string]any{
		{"match": "WORK", "wait": cycle},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "one more thing"}}},
		{"match": "WORK", "wait": after},
		{"match": "WORK", "permission": permissionScript()},
	}}, nil)
	write(t, cycle, "")
	testutil.Eventually(t, func() bool {
		return slices.ContainsFunc(d.f.transcript(t, d.workspace, d.session).Entries, func(e entry) bool { return e.Text == "one more thing" })
	}, wait)
	require.NoError(t, d.f.run(t, d.workspace, "agents.cancel", map[string]any{"session": d.session}, nil))
	write(t, after, "")

	waiting := d.f.waitStatus(t, d.workspace, d.session, "waiting")
	d.f.answerPermission(t, d.workspace, d.session, waiting.Pending[0])

	d.f.waitStatus(t, d.workspace, d.session, "idle")
	testutil.Never(t, func() bool { return d.f.session(t, d.workspace, d.session).Status != "idle" }, quiet)
}

const heldChecked = `{"nodes":[{"id":"lint","prompt":"Lint. {{input}}","start":true},{"id":"check","run":"cat note.md"},{"id":"review","prompt":"Review. {{input}}","outcomes":["approved","changes"]}],"edges":[{"from":"lint","to":"check"},{"from":"check","to":"review"}]}`

func TestDoneVerdictOnlyFromDecidingNode(t *testing.T) {
	t.Parallel()
	d := startDoneIn(t, nil, gateWhere, map[string]any{}, map[string]any{}, nil)
	var lint record
	testutil.Eventually(t, func() bool {
		nodes := gateSetup{f: d.f, workspace: d.workspace, lander: d.session}.nodes(t)
		i := slices.IndexFunc(nodes, func(r record) bool { return !r.GateFor.Verdict })
		if i >= 0 {
			lint = nodes[i]
		}
		return i >= 0
	}, wait)

	err := d.f.runAs(t, d.workspace, lint.ID, "agents.land-verdict", map[string]any{"key": "wrong", "outcome": "approved"}, nil)

	require.ErrorContains(t, err, "only a deciding node")
	assert.NotContains(t, err.Error(), lint.GateFor.Key)
	require.NoError(t, d.verdict(t, d.reviewer(t), "approved"))
	d.f.waitStatus(t, d.workspace, d.session, "done")
}

func TestDoneGateStepRunsOnHeldTree(t *testing.T) {
	t.Parallel()
	d := startDoneIn(t, allowHome(t, "Bash(cat note.md)"), heldChecked, map[string]any{}, map[string]any{}, map[string]any{"match": "Review.", "wait": filepath.Join(t.TempDir(), "never")})
	g := gateSetup{f: d.f, repo: d.repo, workspace: d.workspace, gate: d.gate}
	testutil.Eventually(t, func() bool { return d.held(t).Run != "" }, wait)

	assert.Equal(t, "x\n", g.stepOutput(t, d.held(t).Run, "check"))
	require.Len(t, g.gateTrees(t), 1)
	require.NoError(t, d.verdict(t, d.reviewer(t), "approved"))

	d.f.waitStatus(t, d.workspace, d.session, "done")
	testutil.Eventually(t, func() bool { return len(g.gateTrees(t)) == 0 }, wait)
}

func TestPausedDoneGateFollowUpCycleStaysHeld(t *testing.T) {
	t.Parallel()
	settle := filepath.Join(t.TempDir(), "settle")
	d := startDone(t, nil, map[string]any{"after": []map[string]any{
		{"match": "WORK", "wait": settle},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "one more thing"}}},
		{"match": "WORK", "run": "echo z > note.md"},
		{"match": "WORK", "update": map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 10, "cost": map[string]any{"amount": 1, "currency": "USD"}}},
	}}, nil)
	key := d.held(t).Key
	d.f.pauseGate(t, d.workspace, d.gate)

	write(t, settle, "")

	testutil.Eventually(t, func() bool {
		h := d.held(t)
		return h != nil && h.Key != key && d.f.session(t, d.workspace, d.session).Status == "running"
	}, wait)
}

func TestPromptToAHeldTurnOnAPausedGateIsHeldAgain(t *testing.T) {
	t.Parallel()
	d := startDone(t, nil, map[string]any{"prompt": []map[string]any{{"match": "again", "run": "echo b > other.md"}}}, nil)
	key := d.held(t).Key
	d.f.pauseGate(t, d.workspace, d.gate)

	d.f.prompt(t, d.workspace, d.session, "again")

	testutil.Eventually(t, func() bool {
		h := d.held(t)
		return h != nil && h.Gate == d.gate && h.Key != key && d.f.session(t, d.workspace, d.session).Status == "running"
	}, wait)
}

func TestPausedDoneGateWaitingForTrustStaysHeld(t *testing.T) {
	t.Parallel()
	d := startDoneIn(t, nil, heldReviewOnly, map[string]any{}, map[string]any{"prompt": []map[string]any{{"match": "WORK", "run": "sed -i '' 's/Review\\./Check./' .clubmate/graphs/held.json"}}}, nil)
	testutil.Eventually(t, func() bool {
		h := d.held(t)
		return h != nil && h.Run == "" && d.f.gates(t, d.workspace)[0].State == "trust"
	}, wait)

	d.f.pauseGate(t, d.workspace, d.gate)
	testutil.Never(t, func() bool { h := d.held(t); return h == nil || h.Run != "" }, quiet)
	require.NoError(t, d.f.run(t, d.workspace, "agents.gate-update", map[string]any{"id": d.gate, "trust": d.f.gates(t, d.workspace)[0].Hash}, nil))

	testutil.Eventually(t, func() bool { h := d.held(t); return h != nil && h.Run != "" }, wait)
}

func TestCancelledReviewerSettlingStopsItsRun(t *testing.T) {
	t.Parallel()
	review := backgroundCall("b1")
	review["match"] = doneReview
	d := startDone(t, nil, map[string]any{"prompt": []map[string]any{{"match": doneReview, "shell": "sleep 30; :"}}}, review)
	r := d.reviewer(t)
	require.Equal(t, "running", endedTurn(t, d.f, d.workspace, r.ID).Status)

	require.NoError(t, d.f.run(t, d.workspace, "agents.cancel", map[string]any{"session": r.ID}, nil))

	testutil.Eventually(t, func() bool { return gateSetup{f: d.f, workspace: d.workspace}.runStatus(t, r.GateFor.Run) == "stopped" }, wait)
	assert.Empty(t, d.f.promptsTo(t, d.f.agentID(t, d.workspace, r.ID), "Done review ended without a verdict"))
}

const heldReviewOnly = `{"nodes":[{"id":"review","prompt":"Review. {{input}}","start":true,"outcomes":["approved","changes"]}]}`

func TestNewGraphStartsAHoldWaitingForTrust(t *testing.T) {
	t.Parallel()
	d := startDoneIn(t, nil, heldReviewOnly, map[string]any{}, map[string]any{"prompt": []map[string]any{{"match": "WORK", "run": "sed -i '' 's/Review\\./Check./' .clubmate/graphs/held.json"}}}, nil)
	var waiting struct {
		Held *struct {
			Wait string `json:"wait"`
			Run  string `json:"run"`
		} `json:"held"`
		Landing *struct {
			Words string `json:"words"`
		} `json:"landing"`
	}
	testutil.Eventually(t, func() bool {
		var list []json.RawMessage
		require.NoError(t, d.f.run(t, d.workspace, "agents.sessions", map[string]any{"session": d.session}, &list))
		require.NoError(t, json.Unmarshal(list[0], &waiting))
		return waiting.Held != nil && waiting.Held.Wait != "" && waiting.Landing != nil && waiting.Landing.Words == "trust"
	}, wait)

	require.NoError(t, d.f.run(t, d.workspace, "agents.gate-update", map[string]any{"id": d.gate, "graph": "fable-review"}, nil))

	testutil.Eventually(t, func() bool { h := d.held(t); return h != nil && h.Run != "" }, wait)
}

func TestRestartWithAGateWaitingForTrustPostsNoSecondNotification(t *testing.T) {
	t.Parallel()
	d := startDoneIn(t, nil, heldReviewOnly, map[string]any{}, map[string]any{"prompt": []map[string]any{{"match": "WORK", "run": "sed -i '' 's/Review\\./Check./' .clubmate/graphs/held.json"}}}, nil)
	d.f.waitNotes(t, func(n []notePost) bool { return len(notesOf(n, d.gate)) == 1 })

	d.f.restartPlugin(t, d.workspace)

	d.f.postItems(t, d.workspace, d.session, decision("Lists"))
	testutil.Eventually(t, func() bool { return d.f.session(t, d.workspace, d.session).OpenCount == 1 }, wait)
	testutil.Never(t, func() bool { return len(notesOf(d.f.notes(t), d.gate)) > 1 }, quiet)
}

func TestReheldTurnDoesNotReplayTheOldGatesVerdict(t *testing.T) {
	t.Parallel()
	d := startDone(t, map[string]any{"wrote": []string{"**/*.md"}, "rounds": 1}, map[string]any{}, nil)
	other := d.f.doneGate(t, d.workspace, d.repo, nil)
	require.NoError(t, d.verdict(t, d.reviewer(t), "changes", "note.md:1 — says x"))
	testutil.Eventually(t, func() bool { h := d.held(t); return h != nil && h.Request != "" }, wait)
	write(t, filepath.Join(d.repo, "fresh.txt"), "new\n")
	objects := filepath.Join(d.repo, ".git", "objects")
	t.Cleanup(func() { _ = exec.Command("chmod", "-R", "u+w", objects).Run() })
	require.NoError(t, exec.Command("chmod", "-R", "a-w", objects).Run())

	d.f.deleteGate(t, d.workspace, d.gate)
	require.NoError(t, exec.Command("chmod", "-R", "u+w", objects).Run())

	testutil.Eventually(t, func() bool { h := d.held(t); return h != nil && h.Gate == other && h.Run != "" }, wait)
	assert.Empty(t, d.held(t).Last)
	assert.Empty(t, d.gatePrompts(t))
}

func TestRunEndingAfterAStoredChangesVerdictSendsItsFindings(t *testing.T) {
	t.Parallel()
	d := startDone(t, nil, map[string]any{}, nil)
	r := d.reviewer(t)
	seedRow(t, d.f.h, "agents", "turn-verdict/"+d.gate+"/"+r.GateFor.Key, map[string]any{"tree": r.GateFor.Key, "outcome": "changes", "by": "reviewer", "findings": []string{"note.md:1 — says x"}})

	require.NoError(t, d.f.run(t, d.workspace, "agents.graph-stop", map[string]any{"id": r.GateFor.Run}, nil))

	testutil.Eventually(t, func() bool {
		prompts := d.gatePrompts(t)
		return len(prompts) == 1 && strings.Contains(prompts[0], "note.md:1 — says x")
	}, wait)
}

func TestDeleteGateDropsItsTurnVerdicts(t *testing.T) {
	t.Parallel()
	d := startDone(t, nil, map[string]any{}, nil)
	require.NoError(t, d.verdict(t, d.reviewer(t), "approved"))
	d.f.waitStatus(t, d.workspace, d.session, "done")
	verdicts := func() []string {
		keys, err := d.f.h.KV.List(t.Context(), "agents", "turn-verdict/"+d.gate+"/")
		require.NoError(t, err)
		return keys
	}
	require.Len(t, verdicts(), 1)

	require.NoError(t, d.f.run(t, d.workspace, "agents.gate-delete", map[string]any{"id": d.gate}, nil))

	testutil.Eventually(t, func() bool { return len(verdicts()) == 0 }, wait)
}

type unreadSetup struct {
	f         *fixture
	repo      string
	workspace string
	session   string
	gate      string
	extra     []string
	head      string
}

func startUnread(t *testing.T, every time.Duration, extra ...map[string]any) unreadSetup {
	t.Helper()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_RECHECK=" + every.String()}, map[string]any{"prompt": []map[string]any{{"match": doneReview, "wait": filepath.Join(t.TempDir(), "never")}, {"match": "BREAK", "run": writesNote + "; mv .git/HEAD .git/HEAD-away"}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	u := unreadSetup{f: f, repo: newRepo(t)}
	u.workspace = f.workspace(t, u.repo)
	u.gate = f.doneGate(t, u.workspace, u.repo, nil)
	for _, g := range extra {
		u.extra = append(u.extra, f.doneGate(t, u.workspace, u.repo, g))
	}
	u.session = f.newSession(t, u.workspace)
	u.head = filepath.Join(u.repo, ".git", "HEAD")
	t.Cleanup(func() { _ = os.Rename(u.head+"-away", u.head) })
	f.prompt(t, u.workspace, u.session, "BREAK")
	return u
}

func (u unreadSetup) mend(t *testing.T) {
	t.Helper()
	require.NoError(t, os.Rename(u.head+"-away", u.head))
}

func (u unreadSetup) waitReview(t *testing.T) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		h := u.f.held(t, u.workspace, u.session)
		return h != nil && h.Gate == u.gate && h.Run != ""
	}, wait)
}

func (f *fixture) landingWords(t *testing.T, workspace, session string) string {
	t.Helper()
	var list []struct {
		Landing *struct {
			Words string `json:"words"`
		} `json:"landing"`
	}
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": session}, &list))
	if len(list) == 0 || list[0].Landing == nil {
		return ""
	}
	return list[0].Landing.Words
}

func TestUnreadGatesHoldOnlyTheGatedRepoAndShowAfterARestart(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_RECHECK=1h"}, map[string]any{"prompt": []map[string]any{{"match": doneReview, "wait": filepath.Join(t.TempDir(), "never")}, {"match": "WORK", "run": writesNote}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	gated, other := newRepo(t), newRepo(t)
	workspace, elsewhere := f.workspace(t, gated), f.workspace(t, other)
	gate := f.doneGate(t, workspace, gated, nil)
	held, done := f.newSession(t, workspace), f.newSession(t, elsewhere)
	f.h.FailKVReads(t, "agents", "land-gates")
	f.restartPlugin(t, workspace)

	f.prompt(t, workspace, held, "WORK")
	f.prompt(t, elsewhere, done, "WORK")

	f.waitStatus(t, elsewhere, done, "done")
	unread := func() bool {
		h := f.held(t, workspace, held)
		return h != nil && h.Gate == gate && f.landingWords(t, workspace, held) == "held · checking again"
	}
	testutil.Eventually(t, unread, wait)
	f.restartPlugin(t, workspace)
	testutil.Eventually(t, unread, wait)
}

func TestGatePausedWhileATurnEndsDoesNotHoldIt(t *testing.T) {
	t.Parallel()
	f := startEnv(t, nil, map[string]any{"prompt": []map[string]any{{"match": doneReview, "wait": filepath.Join(t.TempDir(), "never")}, {"match": "WORK", "run": writesNote}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	gate := f.doneGate(t, workspace, repo, nil)
	session := f.newSession(t, workspace)
	var planning atomic.Bool
	release := make(chan struct{})
	var once sync.Once
	resume := func() { once.Do(func() { close(release) }) }
	t.Cleanup(resume)
	f.h.OnKVRead(t, "agents", "turn-verdict/"+gate+"/", func() error {
		if planning.CompareAndSwap(false, true) {
			<-release
		}
		return nil
	})

	f.prompt(t, workspace, session, "WORK")
	testutil.Eventually(t, planning.Load, wait)
	f.pauseGate(t, workspace, gate)
	resume()

	testutil.Eventually(t, func() bool {
		return f.session(t, workspace, session).Status == "done" && f.held(t, workspace, session) == nil
	}, wait)
}

func TestHoldIsAskedAboutWhenTheGraphEngineFailsToStart(t *testing.T) {
	t.Parallel()
	d := startDone(t, map[string]any{}, map[string]any{}, nil)
	d.reviewer(t)
	d.f.h.FailKVReads(t, "agents", "graph/")

	d.f.restartPlugin(t, d.workspace)

	testutil.Eventually(t, func() bool {
		h := d.f.held(t, d.workspace, d.session)
		return h != nil && h.Request != ""
	}, wait)
}

func TestUnreadableRepoIsCheckedAgainUntilItReads(t *testing.T) {
	t.Parallel()
	u := startUnread(t, testutil.Timeout(2*time.Second))
	testutil.Eventually(t, func() bool {
		var list []struct {
			NeedsYou bool `json:"needsYou"`
			Landing  *struct {
				Words string `json:"words"`
				Badge string `json:"badge"`
				Line  string `json:"line"`
			} `json:"landing"`
		}
		require.NoError(t, u.f.run(t, u.workspace, "agents.sessions", map[string]any{"session": u.session}, &list))
		l := list[0].Landing
		return !list[0].NeedsYou && l != nil && l.Words == "held · checking again" && l.Badge == l.Words && l.Line == "Held · checking the gates again…"
	}, wait)

	u.mend(t)

	u.waitReview(t)
}

func TestDeletingTheGateReleasesAnUnreadHoldWithItsCardOpen(t *testing.T) {
	t.Parallel()
	u := startUnread(t, 10*time.Millisecond)
	testutil.Eventually(t, func() bool {
		h := u.f.held(t, u.workspace, u.session)
		return h != nil && h.Request != ""
	}, wait)

	u.f.deleteGate(t, u.workspace, u.gate)

	u.f.waitStatus(t, u.workspace, u.session, "done")
	assert.Nil(t, u.f.held(t, u.workspace, u.session))
}

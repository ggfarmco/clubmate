package main_test

import (
	"cmp"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/proc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
)

type slotAnswer struct {
	State   string `json:"state"`
	Request string `json:"request"`
	Kind    string `json:"kind"`
	Place   int    `json:"place"`
	Of      int    `json:"of"`
	Why     string `json:"why"`
	Text    string `json:"text"`
}

type slotsView struct {
	Enabled bool `json:"enabled"`
	Paused  *struct {
		Label string `json:"label"`
	} `json:"paused"`
	Kinds []struct {
		ID      string `json:"id"`
		InUse   int    `json:"inUse"`
		Line    string `json:"line"`
		Holders []struct {
			ID      string `json:"id"`
			Session string `json:"session"`
			PID     int    `json:"pid"`
		} `json:"holders"`
		Waiters []struct {
			Request string `json:"request"`
			Session string `json:"session"`
			Place   int    `json:"place"`
		} `json:"waiters"`
	} `json:"kinds"`
}

var slotTags = []string{"tagone", "tagtwo", "tagthree"}

func slotScript(dir string) map[string]any {
	var steps []map[string]any
	for _, tag := range slotTags {
		call := tag + "-call"
		steps = append(steps,
			map[string]any{"match": tag, "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": call, "title": "make test", "kind": "execute", "status": "pending", "rawInput": map[string]any{"command": "make test"}}},
			map[string]any{"match": tag, "wait": filepath.Join(dir, tag)},
			map[string]any{"match": tag, "update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": call, "status": "completed"}},
		)
	}
	steps = append(steps, map[string]any{"wait": filepath.Join(dir, "end")})
	return map[string]any{"prompt": steps}
}

func slotEnv(t *testing.T, extra ...string) ([]string, string) {
	t.Helper()
	host := filepath.Join(t.TempDir(), "host.json")
	write(t, host, `{"cpu": 10, "memFreeGB": 32}`)
	return append([]string{"CLUBMATE_AGENTS_SLOT_POLL=300ms", "CLUBMATE_AGENTS_SLOT_SILENT=2s", "CLUBMATE_AGENTS_SLOT_TICK=100ms", "CLUBMATE_AGENTS_SLOT_HOST=" + host}, extra...), host
}

func testKind(max int) map[string]any {
	return map[string]any{"id": "test", "label": "Tests", "max": max, "cpu": 0, "memFreeGB": 0, "settle": 0, "count": "processes", "patterns": []string{`\bmake\s+test\b`, `\bgo\s+test\b`}}
}

func simKind(max int) map[string]any {
	return map[string]any{"id": "sim", "label": "Simulators", "max": max, "cpu": 0, "memFreeGB": 0, "settle": 0, "count": "simulators", "patterns": []string{`\bsim\.sh\s+up\b`}}
}

func (f *fixture) setSlots(t *testing.T, workspace string, enabled bool, kinds ...map[string]any) {
	t.Helper()
	require.NoError(t, f.run(t, workspace, "agents.slot-config", map[string]any{"enabled": enabled, "maxWait": 480, "kinds": kinds}, nil))
}

func (f *fixture) acquire(t *testing.T, workspace, session, call, command, request string) slotAnswer {
	t.Helper()
	var out slotAnswer
	require.NoError(t, f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.slot-acquire", "workspaceId": workspace, "caller": session, "args": map[string]any{"call": call, "command": command, "request": request}}, &out))
	return out
}

func (f *fixture) slots(t *testing.T, workspace string) slotsView {
	t.Helper()
	var out slotsView
	require.NoError(t, f.run(t, workspace, "agents.slots", map[string]any{}, &out))
	return out
}

func (f *fixture) runningSlotSession(t *testing.T, workspace, tag, title string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"title": title}, &out))
	f.prompt(t, workspace, out.Session, tag)
	f.waitStatus(t, workspace, out.Session, "running")
	return out.Session
}

func (f *fixture) acquireUntil(t *testing.T, workspace, session, call, command, request, state string) slotAnswer {
	t.Helper()
	var got slotAnswer
	reached := testutil.Poll(func() bool {
		got = f.acquire(t, workspace, session, call, command, request)
		request = cmp.Or(request, got.Request)
		return got.State == state
	}, wait)
	require.True(t, reached, "slot request %s never reached %s: %+v", request, state, got)
	return got
}

func TestSlotAcquireWaitsAndGrantsInOrder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(dir))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(2))
	one := f.runningSlotSession(t, workspace, "tagone", "One")
	two := f.runningSlotSession(t, workspace, "tagtwo", "Two")
	three := f.runningSlotSession(t, workspace, "tagthree", "Three")

	assert.Equal(t, "none", f.acquire(t, workspace, one, "x", "ls -la", "").State)
	assert.Equal(t, "granted", f.acquire(t, workspace, one, "tagone-call", "make test ./...", "").State)
	assert.Equal(t, "granted", f.acquire(t, workspace, two, "tagtwo-call", "go test ./...", "").State)
	waiting := f.acquire(t, workspace, three, "tagthree-call", "make test", "")
	assert.Equal(t, slotAnswer{State: "wait", Request: waiting.Request, Kind: "test", Place: 1, Of: 1, Why: "2 of 2 in use"}, waiting)

	write(t, filepath.Join(dir, "tagone"), "")
	got := f.acquireUntil(t, workspace, three, "tagthree-call", "make test", waiting.Request, "granted")
	assert.Equal(t, waiting.Request, got.Request)
}

func TestSlotTwoKindsTakenInIDOrder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(dir))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1), simKind(1))
	one := f.runningSlotSession(t, workspace, "tagone", "One")
	two := f.runningSlotSession(t, workspace, "tagtwo", "Two")
	three := f.runningSlotSession(t, workspace, "tagthree", "Three")

	require.Equal(t, "granted", f.acquire(t, workspace, one, "tagone-call", "go test ./...", "").State)
	both := f.acquire(t, workspace, two, "tagtwo-call", "scripts/sim.sh up cm-x && go test ./...", "")
	assert.Equal(t, "test", both.Kind)
	simOnly := f.acquire(t, workspace, three, "tagthree-call", "scripts/sim.sh up cm-y", "")
	assert.Equal(t, slotAnswer{State: "wait", Request: simOnly.Request, Kind: "sim", Place: 1, Of: 1, Why: "1 of 1 in use"}, simOnly)

	write(t, filepath.Join(dir, "tagone"), "")
	f.acquireUntil(t, workspace, two, "tagtwo-call", "scripts/sim.sh up cm-x && go test ./...", both.Request, "granted")
	write(t, filepath.Join(dir, "tagtwo"), "")
	f.acquireUntil(t, workspace, three, "tagthree-call", "scripts/sim.sh up cm-y", simOnly.Request, "granted")
}

func TestSlotSilentWaiterLeavesAndItsSlotsAreFreed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(dir))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1), simKind(1))
	one := f.runningSlotSession(t, workspace, "tagone", "One")
	two := f.runningSlotSession(t, workspace, "tagtwo", "Two")
	require.Equal(t, "granted", f.acquire(t, workspace, one, "tagone-call", "go test ./...", "").State)
	require.Equal(t, "wait", f.acquire(t, workspace, two, "tagtwo-call", "scripts/sim.sh up cm-x && go test ./...", "").State)

	testutil.Eventually(t, func() bool {
		v := f.slots(t, workspace)
		return len(v.Kinds) == 2 && v.Kinds[0].InUse == 0 && len(v.Kinds[1].Waiters) == 0 && v.Kinds[1].InUse == 1
	}, wait)
}

func TestSlotBackgroundCallHoldsUntilTaskEnds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env, _ := slotEnv(t)
	f := startEnv(t, env, map[string]any{
		"prompt": []map[string]any{
			{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "bg", "title": "make test", "kind": "execute", "status": "pending", "rawInput": map[string]any{"command": "make test", "run_in_background": true}}},
			{"wait": filepath.Join(dir, "go")},
			{"update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "bg", "status": "completed", "_meta": map[string]any{"claudeCode": map[string]any{"toolResponse": map[string]any{"backgroundTaskId": "b1"}}}}},
			{"shell": "sleep 30; :"},
		},
		"after": followUp(filepath.Join(dir, "end")),
	})
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "running")
	f.acquireUntil(t, workspace, session, "bg", "make test", "", "granted")

	write(t, filepath.Join(dir, "go"), "")
	endedTurn(t, f, workspace, session)
	testutil.Never(t, func() bool { return f.slots(t, workspace).Kinds[0].InUse == 0 }, time.Second)
	write(t, filepath.Join(dir, "end"), "")
	testutil.Eventually(t, func() bool { return f.slots(t, workspace).Kinds[0].InUse == 0 }, wait)
}

func TestSlotHoldersOfOneRequestAreDroppedWhenItsCommandEnds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stop := filepath.Join(dir, "stop")
	env, _ := slotEnv(t)
	f := startEnv(t, env, map[string]any{
		"prompt": []map[string]any{
			{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "bg", "title": "make test", "kind": "execute", "status": "pending", "rawInput": map[string]any{"command": "make test"}}},
			{"shell": "while [ ! -e " + stop + " ]; do sleep 0.05; done; : make test"},
			{"wait": filepath.Join(dir, "end")},
		},
	})
	workspace := f.workspace(t, newRepo(t))
	second := testKind(1)
	second["id"], second["patterns"] = "build", []string{`\bmake\b`}
	f.setSlots(t, workspace, true, testKind(1), second)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "running")
	require.Equal(t, "granted", f.acquire(t, workspace, session, "bg", "make test", "").State)

	testutil.Eventually(t, func() bool {
		v := f.slots(t, workspace)
		return len(v.Kinds[0].Holders) == 1 && v.Kinds[0].Holders[0].PID != 0 && len(v.Kinds[1].Holders) == 1 && v.Kinds[1].Holders[0].PID != 0
	}, wait)

	write(t, stop, "")
	testutil.Eventually(t, func() bool {
		v := f.slots(t, workspace)
		return v.Kinds[0].InUse == 0 && v.Kinds[1].InUse == 0
	}, wait)
}

func TestStoredStepHolderKeepsItsSlotAcrossRestart(t *testing.T) {
	t.Parallel()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(t.TempDir()))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1))
	step := exec.Command("sleep", "600")
	require.NoError(t, step.Start())
	done := false
	t.Cleanup(func() {
		if !done {
			_ = step.Process.Kill()
			_ = step.Wait()
		}
	})
	start, err := proc.StartTime(step.Process.Pid)
	require.NoError(t, err)
	state, err := json.Marshal(map[string]any{"holders": []map[string]any{{"id": "ss_1:test", "request": "ss_1", "kind": "test", "step": true, "label": "make test", "pid": step.Process.Pid, "pidStart": start, "since": time.Now()}}, "waiters": []any{}})
	require.NoError(t, err)

	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	require.NoError(t, f.h.KV.Set(t.Context(), "agents", "slots.state", state))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.slots", map[string]any{}, nil) == nil }, restartWait)

	testutil.Never(t, func() bool { return f.slots(t, workspace).Kinds[0].InUse != 1 }, time.Second)
	require.NoError(t, step.Process.Kill())
	_ = step.Wait()
	done = true
	testutil.Eventually(t, func() bool { return f.slots(t, workspace).Kinds[0].InUse == 0 }, wait)
}

func TestUndecodableSlotStateStartsEmptyAndGrants(t *testing.T) {
	t.Parallel()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(t.TempDir()))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1))

	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	require.NoError(t, f.h.KV.Set(t.Context(), "agents", "slots.state", []byte(`"not a state"`)))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.slots", map[string]any{}, nil) == nil }, restartWait)
	session := f.runningSlotSession(t, workspace, "tagone", "One")

	assert.Equal(t, "granted", f.acquireUntil(t, workspace, session, "c1", "make test", "", "granted").State)
}

func TestSlotsOffGrantsWaiters(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env, _ := slotEnv(t, "CLUBMATE_AGENTS_SLOT_POLL=1m")
	f := startEnv(t, env, slotScript(dir))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1))
	one := f.runningSlotSession(t, workspace, "tagone", "One")
	two := f.runningSlotSession(t, workspace, "tagtwo", "Two")
	require.Equal(t, "granted", f.acquire(t, workspace, one, "tagone-call", "make test", "").State)

	done := make(chan slotAnswer, 1)
	go func() {
		var out slotAnswer
		_ = f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.slot-acquire", "workspaceId": workspace, "caller": two, "args": map[string]any{"call": "tagtwo-call", "command": "make test"}}, &out)
		done <- out
	}()
	testutil.Eventually(t, func() bool { return len(f.slots(t, workspace).Kinds[0].Waiters) == 1 }, wait)
	f.setSlots(t, workspace, false, testKind(1))
	var got slotAnswer
	testutil.Eventually(t, func() bool {
		select {
		case got = <-done:
			return true
		default:
			return false
		}
	}, wait)
	assert.Equal(t, "granted", got.State)
}

func (f *fixture) runCaller(t *testing.T, workspace, caller, command string, args, out any) error {
	t.Helper()
	return f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": workspace, "caller": caller, "args": args}, out)
}

func TestSlotSettingsRefuseBadInputAndAgentWrites(t *testing.T) {
	t.Parallel()
	env, _ := slotEnv(t)
	f := startEnv(t, env, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(2))
	session := f.newSession(t, workspace)
	bad := testKind(2)
	bad["patterns"] = []string{"("}
	zero := testKind(0)

	assert.ErrorContains(t, f.run(t, workspace, "agents.slot-config", map[string]any{"kinds": []map[string]any{bad}}, nil), "missing closing )")
	assert.ErrorContains(t, f.run(t, workspace, "agents.slot-config", map[string]any{"kinds": []map[string]any{zero}}, nil), "max is 1 or more")
	assert.ErrorContains(t, f.runCaller(t, workspace, session, "agents.slot-config", map[string]any{"enabled": false}, nil), "only the user")
	assert.ErrorContains(t, f.runCaller(t, workspace, session, "agents.slot-release", map[string]any{"id": "x"}, nil), "only the user")
	var cfg struct {
		Enabled bool `json:"enabled"`
		Kinds   []struct {
			Max int `json:"max"`
		} `json:"kinds"`
	}
	require.NoError(t, f.run(t, workspace, "agents.slot-config", map[string]any{}, &cfg))
	assert.True(t, cfg.Enabled)
	require.Len(t, cfg.Kinds, 1)
	assert.Equal(t, 2, cfg.Kinds[0].Max)
}

func TestSlotWaiterOfAnEarlierAgentIsNotGrantedAfterRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env, _ := slotEnv(t, "CLUBMATE_AGENTS_SLOT_SILENT=1m")
	script := slotScript(dir)
	script["resume"] = true
	f := startEnv(t, env, script)
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1))
	one := f.runningSlotSession(t, workspace, "tagone", "One")
	two := f.runningSlotSession(t, workspace, "tagtwo", "Two")
	agentID := f.agentID(t, workspace, two)
	testutil.Eventually(t, func() bool { return len(f.promptsTo(t, agentID, "tagtwo")) > 0 }, wait)
	require.Equal(t, "granted", f.acquire(t, workspace, one, "tagone-call", "make test", "").State)
	old := f.acquire(t, workspace, two, "tagtwo-call", "make test", "")
	require.Equal(t, "wait", old.State)

	f.restartPlugin(t, workspace)
	testutil.Eventually(t, func() bool { return len(f.promptsTo(t, agentID, cutOffText)) > 0 }, wait)
	testutil.Never(t, func() bool { return f.slots(t, workspace).Kinds[0].InUse > 0 }, time.Second)
	assert.Equal(t, "denied", f.acquire(t, workspace, two, "tagtwo-call", "make test", old.Request).State)
	assert.Empty(t, f.slots(t, workspace).Kinds[0].Waiters)
	assert.Equal(t, "granted", f.acquire(t, workspace, two, "tagtwo-again", "make test", "").State)
	assert.Equal(t, "wait", f.acquire(t, workspace, one, "tagone-again", "make test", "sr_neverseen").State)
}

func TestStoredLongKindIDKeepsWorkingAndSettingsRefusesOnlyANewLongID(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env, _ := slotEnv(t, "CLUBMATE_AGENTS_SLOT_SILENT=1m")
	f := startEnv(t, env, slotScript(dir))
	workspace := f.workspace(t, newRepo(t))
	long := testKind(1)
	long["id"], long["label"] = "integration", "Integration"
	stored, err := json.Marshal(map[string]any{"enabled": true, "maxWait": 480, "kinds": []any{long}})
	require.NoError(t, err)
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	require.NoError(t, f.h.KV.Set(t.Context(), "agents", "slots.config", stored))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.slots", map[string]any{}, nil) == nil }, restartWait)
	require.Equal(t, "integration", f.slots(t, workspace).Kinds[0].ID)

	one := f.runningSlotSession(t, workspace, "tagone", "One")
	two := f.runningSlotSession(t, workspace, "tagtwo", "Two")
	require.Equal(t, "granted", f.acquire(t, workspace, one, "tagone-call", "make test", "").State)
	require.Equal(t, "wait", f.acquire(t, workspace, two, "tagtwo-call", "make test", "").State)
	testutil.Eventually(t, func() bool {
		var list []struct {
			ID      string `json:"id"`
			Landing *struct {
				Words string `json:"words"`
			} `json:"landing"`
		}
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
		return slices.ContainsFunc(list, func(r struct {
			ID      string `json:"id"`
			Landing *struct {
				Words string `json:"words"`
			} `json:"landing"`
		}) bool {
			return r.ID == two && r.Landing != nil && r.Landing.Words == "integration"
		})
	}, wait)

	event := func(node, action string, value any) {
		require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": "", "slot": "agents.settings", "nodeId": node, "action": action, "value": value}, nil))
	}
	var cfg struct {
		Kinds []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"kinds"`
	}
	event("slots-edit/integration", "slots-edit", nil)
	event("slots-sheet/label", "slots-label", "Integration tests")
	event("slots-sheet/save", "slots-save", nil)
	require.NoError(t, f.run(t, workspace, "agents.slot-config", map[string]any{}, &cfg))
	assert.Equal(t, []string{"integration", "Integration tests"}, []string{cfg.Kinds[0].ID, cfg.Kinds[0].Label})

	event("slots-edit/integration", "slots-edit", nil)
	event("slots-sheet/id", "slots-id", "integrations")
	event("slots-sheet/save", "slots-save", nil)
	require.NoError(t, f.run(t, workspace, "agents.slot-config", map[string]any{}, &cfg))
	assert.Equal(t, "integration", cfg.Kinds[0].ID)
	var views []internalsdui.SlotView
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.get", map[string]string{"workspaceId": ""}, &views))
	i := slices.IndexFunc(views, func(v internalsdui.SlotView) bool { return v.Slot == "agents.settings" })
	require.GreaterOrEqual(t, i, 0)
	assert.Contains(t, string(views[i].Tree), "Rename it to 9 characters or fewer.")
}

func TestTestSlotIsHeldForTheGitPluginUntilReleased(t *testing.T) {
	t.Parallel()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(t.TempDir()))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1))
	call := func(args map[string]any, out any) error {
		return f.h.PluginCallResult(t, "git", "command.run", map[string]any{"id": "agents.test-slot", "workspaceId": workspace, "args": args}, out)
	}

	require.ErrorContains(t, f.run(t, workspace, "agents.test-slot", map[string]any{"label": "git_test /w"}, nil), "only the git plugin")
	var held struct {
		Request string `json:"request"`
	}
	require.NoError(t, call(map[string]any{"label": "git_test /w"}, &held))
	require.NotEmpty(t, held.Request)
	assert.Equal(t, 1, f.slots(t, workspace).Kinds[0].InUse)

	require.NoError(t, call(map[string]any{"request": held.Request, "release": true}, nil))
	testutil.Eventually(t, func() bool { return f.slots(t, workspace).Kinds[0].InUse == 0 }, wait)
}

func (f *fixture) pauseSlots(t *testing.T, workspace string) func() {
	t.Helper()
	release := exec.Command("sleep", "600")
	require.NoError(t, release.Start())
	end := sync.OnceFunc(func() {
		_ = release.Process.Kill()
		_ = release.Wait()
	})
	t.Cleanup(end)
	require.NoError(t, f.run(t, workspace, "agents.slot-pause", map[string]any{"label": "release v1.2.3", "pid": release.Process.Pid}, nil))
	return end
}

func TestSlotPauseHoldsNewCommandsWhileItsProcessRuns(t *testing.T) {
	t.Parallel()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(t.TempDir()))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(2))
	one := f.runningSlotSession(t, workspace, "tagone", "One")
	two := f.runningSlotSession(t, workspace, "tagtwo", "Two")
	f.acquireUntil(t, workspace, one, "tagone-call", "make test", "", "granted")
	require.ErrorContains(t, f.runCaller(t, workspace, one, "agents.slot-pause", map[string]any{"label": "x", "pid": os.Getpid()}, nil), "only the user")

	end := f.pauseSlots(t, workspace)
	waiting := f.acquireUntil(t, workspace, two, "tagtwo-call", "make test", "", "wait")
	assert.Equal(t, slotAnswer{State: "wait", Request: waiting.Request, Kind: "test", Place: 1, Of: 1, Why: "release v1.2.3 runs"}, waiting)
	assert.Equal(t, 1, f.slots(t, workspace).Kinds[0].InUse)

	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.slots", map[string]any{}, nil) == nil }, restartWait)
	three := f.runningSlotSession(t, workspace, "tagthree", "Three")
	waiting = f.acquireUntil(t, workspace, three, "tagthree-call", "make test", "", "wait")
	require.Equal(t, "release v1.2.3 runs", waiting.Why)

	end()
	f.acquireUntil(t, workspace, three, "tagthree-call", "make test", waiting.Request, "granted")
	assert.Nil(t, f.slots(t, workspace).Paused)
}

func TestSlotPauseLongerThanTheMaxWaitTellsTheCallerToAskAgain(t *testing.T) {
	t.Parallel()
	env, _ := slotEnv(t, "CLUBMATE_AGENTS_SLOT_MAXWAIT=500ms")
	f := startEnv(t, env, slotScript(t.TempDir()))
	workspace := f.workspace(t, newRepo(t))
	f.setSlots(t, workspace, true, testKind(1))
	one := f.runningSlotSession(t, workspace, "tagone", "One")
	f.pauseSlots(t, workspace)

	denied := f.acquireUntil(t, workspace, one, "tagone-call", "make test", "", "denied")
	assert.Equal(t, "[Clubmate slots] no test slot in 500ms: release v1.2.3 runs on this Mac, so new heavy commands wait until it ends. Run the command again: it waits on.", denied.Text)
	var reply struct {
		Request string `json:"request"`
		Paused  string `json:"paused"`
	}
	require.NoError(t, f.h.PluginCallResult(t, "git", "command.run", map[string]any{"id": "agents.test-slot", "workspaceId": workspace, "args": map[string]any{"label": "git_test /w"}}, &reply))
	assert.Equal(t, "release v1.2.3", reply.Paused)
	assert.Empty(t, reply.Request)
	assert.Empty(t, f.slots(t, workspace).Kinds[0].Waiters)
}

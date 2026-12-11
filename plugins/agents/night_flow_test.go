package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const nightEnv = "CLUBMATE_AGENTS_NIGHT_TEST=1"

var nightModes = map[string]any{"currentModeId": "auto", "availableModes": []map[string]string{{"id": "auto", "name": "Auto"}, {"id": "default", "name": "Manual"}}}

var nightDefaultModes = map[string]any{"currentModeId": "default", "availableModes": []map[string]string{{"id": "auto", "name": "Auto"}, {"id": "default", "name": "Manual"}}}

var nightEcho = []map[string]any{{"echo": true}}

func startNight(t *testing.T, env []string, steps []map[string]any, dirs ...string) *fixture {
	t.Helper()
	return startEnv(t, append(env, nightEnv), map[string]any{"modes": nightModes, "prompt": steps}, dirs...)
}

func (f *fixture) nightSession(t *testing.T, workspace, dir string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.night-spawn", map[string]any{"dir": dir, "kind": "improve"}, &out))
	require.NotEmpty(t, out.Session)
	return out.Session
}

func rowIDs(raw json.RawMessage) []string {
	var list []struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &list)
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

const improveMatch = "digest/ holds"

type nightRig struct {
	*fixture
	workspace, home, improveGate string
}

func startRig(t *testing.T, env []string, steps ...map[string]any) *nightRig {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	r := &nightRig{home: home, improveGate: filepath.Join(home, "improve-gate")}
	script := slices.Concat(steps, []map[string]any{{"match": improveMatch, "wait": r.improveGate}}, nightEcho)
	r.fixture = startNight(t, append(env, "HOME="+home), script)
	r.workspace = r.fixture.workspace(t, newRepo(t))
	selfRepo(t, r.fixture)
	return r
}

func (r *nightRig) enable(t *testing.T) {
	t.Helper()
	r.selfEvent(t, "self-enabled", true)
}

func (r *nightRig) day(t *testing.T, workspace string) {
	t.Helper()
	session := r.newSession(t, workspace)
	r.prompt(t, workspace, session, "work")
	r.waitStatus(t, workspace, session, "done")
}

func (r *nightRig) runNight(t *testing.T) {
	t.Helper()
	testutil.Eventually(t, func() bool { return r.run(t, r.workspace, "agents.night-run", nil, nil) == nil }, wait)
}

func (r *nightRig) nights(t *testing.T, workspace string) []record {
	t.Helper()
	var list []record
	require.NoError(t, r.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	return slices.DeleteFunc(list, func(rec record) bool { return rec.Night != "improve" })
}

func (r *nightRig) improveIn(t *testing.T, workspace string) record {
	t.Helper()
	var got record
	testutil.Eventually(t, func() bool {
		list := r.nights(t, workspace)
		if len(list) == 0 {
			return false
		}
		got = list[len(list)-1]
		return true
	}, wait)
	return got
}

func (r *nightRig) improve(t *testing.T) record {
	t.Helper()
	return r.improveIn(t, r.workspace)
}

func (r *nightRig) declare(t *testing.T, rec record, summary string) {
	t.Helper()
	require.NoError(t, r.runAs(t, rec.Workspace, rec.ID, "agents.self-declare", map[string]any{"summary": summary, "why": "the user asked twice"}, nil))
}

func (r *nightRig) brief(t *testing.T, improve record) {
	t.Helper()
	write(t, filepath.Join(improve.Worktree, "prompt.md"), "be brief")
	r.declare(t, improve, "shorter replies")
}

func (r *nightRig) open(t *testing.T) {
	t.Helper()
	write(t, r.improveGate, "")
}

func (r *nightRig) reviewed(t *testing.T, count int) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		return len(r.reviews(t)) == count
	}, wait)
}

func (r *nightRig) fullNight(t *testing.T) record {
	t.Helper()
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	improve := r.improve(t)
	r.brief(t, improve)
	r.open(t)
	r.reviewed(t, 1)
	return improve
}

func (r *nightRig) reviews(t *testing.T) []notePost {
	t.Helper()
	return slices.DeleteFunc(r.notes(t), func(n notePost) bool { return n.Title != "Night review" })
}

func (r *nightRig) gone(t *testing.T, dir string) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(dir)
		return errors.Is(err, os.ErrNotExist)
	}, wait)
}

func (r *nightRig) selfFile(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join(r.h.Dirs.PluginState("agents"), "self", name))
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestDeclareRefusedOnceTheNightApplied(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	improve := r.fullNight(t)
	write(t, filepath.Join(improve.Worktree, "prompt.md"), "later")

	err := r.runAs(t, r.workspace, improve.ID, "agents.self-declare", map[string]any{"summary": "too late"}, nil)

	assert.ErrorContains(t, err, "this night's changes are already applied")
}

func TestRestartMidNight(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	improve := r.improve(t)
	r.brief(t, improve)
	r.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(promptText(t, c), improveMatch) })
	prompts := len(r.calls(t, "session/prompt"))

	r.restartPlugin(t, r.workspace)

	r.waitStatus(t, r.workspace, improve.ID, "closed")
	r.gone(t, improve.Worktree)
	r.gone(t, improve.Worktree+".git")
	r.reviewed(t, 1)
	assert.Equal(t, notePost{Workspace: r.workspace, Title: "Night review", Message: "Stopped: Clubmate restarted during the night", Kind: "done"}, r.reviews(t)[0])
	assert.Empty(t, r.selfFile(t, "prompt.md"))
	testutil.Never(t, func() bool { return len(r.calls(t, "session/prompt")) > prompts }, time.Second)

	r.day(t, r.workspace)
	r.runNight(t)
	testutil.Eventually(t, func() bool { return r.improve(t).ID != improve.ID }, wait)
}

func TestFailedNightLosesNoDay(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	stopped := r.improve(t)
	r.restartPlugin(t, r.workspace)
	r.reviewed(t, 1)

	r.runNight(t)

	var improve record
	testutil.Eventually(t, func() bool {
		improve = r.improve(t)
		return improve.ID != stopped.ID
	}, wait)
	assert.Contains(t, readFile(t, filepath.Join(improve.Worktree, "digest", "demo.md")), "work")
	r.open(t)
}

func TestNightLimitEndsTheNight(t *testing.T) {
	t.Parallel()
	r := startRig(t, []string{"CLUBMATE_AGENTS_NIGHT_LIMIT=5s"})
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	improve := r.improve(t)

	r.waitStatus(t, r.workspace, improve.ID, "closed")

	r.reviewed(t, 1)
	assert.Equal(t, "Stopped: the night reached its time limit", r.reviews(t)[0].Message)
}

func TestNightPermissionIsRejectedAtOnce(t *testing.T) {
	t.Parallel()
	f := startNight(t, nil, []map[string]any{{"permission": map[string]any{
		"toolCall": map[string]any{"toolCallId": "t1", "title": "Write /outside"},
		"options":  []map[string]any{{"optionId": "yes", "name": "Yes", "kind": "allow_once"}, {"optionId": "no", "name": "No", "kind": "reject_once"}},
	}}})
	workspace := f.workspace(t, newRepo(t))
	night := f.nightSession(t, workspace, t.TempDir())

	f.waitStatus(t, workspace, night, "done")

	got := f.waitCall(t, "permission_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"outcome":{"outcome":"selected","optionId":"no"}}`, string(got.Params))
	assert.NotContains(t, f.logText(t, night), "session/request_permission")
}

func TestNightElicitationIsDeclinedAtOnce(t *testing.T) {
	t.Parallel()
	f := startNight(t, nil, []map[string]any{{"elicitation": askScript(false)}})
	workspace := f.workspace(t, newRepo(t))
	night := f.nightSession(t, workspace, t.TempDir())

	f.waitStatus(t, workspace, night, "done")

	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"action":"decline"}`, string(got.Params))
	assert.NotContains(t, f.logText(t, night), "elicitation/create")
}

func TestNightSessionHiddenFromAgents(t *testing.T) {
	t.Parallel()
	f := startNight(t, nil, nightEcho)
	workspace := f.workspace(t, newRepo(t))
	other := f.newSession(t, workspace)
	night := f.nightSession(t, workspace, t.TempDir())
	f.waitStatus(t, workspace, night, "done")

	args := map[string]any{"session": night}
	assert.Error(t, f.runAs(t, workspace, other, "agents.transcript", args, nil))
	assert.Error(t, f.runAs(t, workspace, other, "agents.export", map[string]any{"session": night, "dir": filepath.Join(t.TempDir(), "x")}, nil))
	assert.Error(t, f.runAs(t, workspace, other, "agents.wait", map[string]any{"sessions": []string{night}, "timeout": 1}, nil))

	var list json.RawMessage
	require.NoError(t, f.runAs(t, workspace, other, "agents.sessions", map[string]any{}, &list))
	assert.Contains(t, rowIDs(list), other)
	assert.NotContains(t, rowIDs(list), night)
	var page struct {
		Sessions json.RawMessage `json:"sessions"`
	}
	require.NoError(t, f.runAs(t, workspace, other, "agents.sessions", map[string]any{"since": ""}, &page))
	assert.NotContains(t, rowIDs(page.Sessions), night)
	var hits []struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.runAs(t, workspace, other, "agents.search", map[string]any{"query": "Night"}, &hits))
	assert.Empty(t, hits)

	require.NoError(t, f.runAs(t, workspace, night, "agents.transcript", args, nil))
	require.NoError(t, f.run(t, workspace, "agents.transcript", args, nil))
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	assert.Contains(t, rowIDs(list), night)
	require.NoError(t, f.run(t, workspace, "agents.search", map[string]any{"query": "Night"}, &hits))
	assert.Len(t, hits, 1)
}

func TestNightWithoutDefaultModeNeverPrompts(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{nightEnv}, map[string]any{
		"modes":  map[string]any{"currentModeId": "auto", "availableModes": []map[string]string{{"id": "auto", "name": "Auto"}}},
		"prompt": nightEcho,
	})
	workspace := f.workspace(t, newRepo(t))
	night := f.nightSession(t, workspace, t.TempDir())
	f.waitStatus(t, workspace, night, "error")

	f.prompt(t, workspace, night, "again")

	testutil.Never(t, func() bool { return len(f.calls(t, "session/prompt")) > 0 }, time.Second)
	assert.Equal(t, "error", f.session(t, workspace, night).Status)
}

func (f *fixture) suspendedNight(t *testing.T) (string, string) {
	t.Helper()
	workspace := f.workspace(t, newRepo(t))
	night := f.nightSession(t, workspace, t.TempDir())
	f.waitStatus(t, workspace, night, "done")
	testutil.Eventually(t, func() bool { return f.session(t, workspace, night).Suspended }, wait)
	return workspace, night
}

func (f *fixture) sequence(t *testing.T, methods ...string) []string {
	t.Helper()
	data, err := os.ReadFile(f.fakeLog)
	require.NoError(t, err)
	var out []string
	for line := range strings.Lines(string(data)) {
		if !strings.HasSuffix(line, "\n") {
			break
		}
		var c fakeCall
		require.NoError(t, json.Unmarshal([]byte(line), &c))
		if slices.Contains(methods, c.Method) {
			out = append(out, c.Method)
		}
	}
	return out
}

func TestNightSessionStaysInItsMode(t *testing.T) {
	t.Parallel()
	f := startNight(t, nil, nightEcho)
	workspace := f.workspace(t, newRepo(t))
	night := f.nightSession(t, workspace, t.TempDir())
	f.waitStatus(t, workspace, night, "done")

	assert.ErrorContains(t, f.run(t, workspace, "agents.mode", map[string]any{"session": night, "mode": "auto"}, nil), "only in default mode")
	assert.ErrorContains(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": night, "note": "go on"}, nil), "can't be handed off")
	assert.ErrorContains(t, f.run(t, workspace, "agents.config", map[string]any{"session": night, "id": "advisor", "value": "opus"}, nil), "settings don't change")
	assert.Empty(t, f.calls(t, "session/set_mode")[1:])
}

func TestNightResumeSetsDefaultBeforePrompt(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{nightEnv, "CLUBMATE_AGENTS_SUSPEND_AFTER=" + suspendAfter.String()}, map[string]any{
		"resume": true,
		"modes":  nightDefaultModes,
		"prompt": []map[string]any{
			{"match": "two", "permission": map[string]any{
				"toolCall": map[string]any{"toolCallId": "t1", "title": "Write /outside"},
				"options":  []map[string]any{{"optionId": "no", "name": "No", "kind": "reject_once"}},
			}},
			{"echo": true},
		},
	})
	workspace, night := f.suspendedNight(t)

	f.prompt(t, workspace, night, "two")

	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "two" })
	assert.Equal(t, []string{"session/prompt", "session/resume", "session/set_mode", "session/prompt"}, f.sequence(t, "session/prompt", "session/resume", "session/set_mode"))
	resumed := string(f.calls(t, "session/resume")[0].Params)
	assert.Contains(t, resumed, `"tools":["Read","Grep","Glob","Edit","Write"]`)
	assert.Contains(t, resumed, `"permissions":{"allow":`)
	got := f.waitCall(t, "permission_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"outcome":{"outcome":"selected","optionId":"no"}}`, string(got.Params))
}

func TestNightResumeWithoutDefaultNeverPrompts(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{nightEnv, "CLUBMATE_AGENTS_SUSPEND_AFTER=" + suspendAfter.String()}, map[string]any{"resume": true, "failSetMode": true, "modes": nightDefaultModes, "prompt": nightEcho})
	workspace, night := f.suspendedNight(t)

	f.prompt(t, workspace, night, "two")
	f.waitStatus(t, workspace, night, "error")
	f.prompt(t, workspace, night, "three")

	testutil.Never(t, func() bool { return len(f.calls(t, "session/prompt")) > 1 }, time.Second)
	assert.Equal(t, "error", f.session(t, workspace, night).Status)
}

func TestNightOfferRefusesTheBacklog(t *testing.T) {
	t.Parallel()
	f := startNight(t, nil, nightEcho, backlogDir(t))
	workspace := f.workspace(t, newRepo(t))
	night := f.nightSession(t, workspace, t.TempDir())
	f.waitStatus(t, workspace, night, "done")
	f.postItems(t, workspace, night, offer("undo it"))

	err := f.run(t, workspace, "agents.open-backlog", map[string]any{"session": night}, nil)

	assert.ErrorContains(t, err, "backlog")
	assert.Equal(t, 1, f.session(t, workspace, night).OpenCount)
}

func TestNightSessionRunsNoGitInItsSandbox(t *testing.T) {
	t.Parallel()
	real, err := exec.LookPath("git")
	require.NoError(t, err)
	bin, calls := t.TempDir(), filepath.Join(t.TempDir(), "git.log")
	script := fmt.Sprintf("#!/bin/sh\necho \"$PWD $*\" >> %q\nexec %q \"$@\"\n", calls, real)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700))
	sandbox := t.TempDir()
	git(t, sandbox, "init", "-q")
	f := startNight(t, []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, []map[string]any{
		{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Edit", "kind": "edit", "status": "completed"}},
	})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	night := f.nightSession(t, workspace, sandbox)
	f.waitStatus(t, workspace, night, "done")
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), "Service")
	})

	require.NoError(t, f.run(t, workspace, "agents.export", map[string]any{"session": night, "dir": filepath.Join(t.TempDir(), "x")}, nil))
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": night}, nil))

	ordinary := f.newSession(t, workspace)
	f.prompt(t, workspace, ordinary, "control")
	f.waitStatus(t, workspace, ordinary, "done")
	var log string
	testutil.Eventually(t, func() bool {
		data, err := os.ReadFile(calls)
		log = string(data)
		return err == nil && strings.Contains(log, repo)
	}, wait)

	assert.NotContains(t, log, sandbox)
	assert.Empty(t, git(t, sandbox, "for-each-ref", "refs/clubmate"))
}

func TestNightSpawnNeedsTheTestSwitch(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": nightEcho})
	workspace := f.workspace(t, newRepo(t))

	err := f.run(t, workspace, "agents.night-spawn", map[string]any{"dir": t.TempDir(), "kind": "improve"}, nil)

	require.Error(t, err)
	assert.Empty(t, f.calls(t, "session/new"))
}

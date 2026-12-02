package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

var nonWord = regexp.MustCompile(`[^a-zA-Z0-9]`)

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

func lastAgentText(entries []entry) string {
	for _, en := range slices.Backward(entries) {
		if en.Kind == "agent" {
			return en.Text
		}
	}
	return ""
}

func TestNightRunsImprove(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	r.enable(t)
	r.day(t, r.workspace)

	r.runNight(t)

	improve := r.improve(t)
	assert.Contains(t, readFile(t, filepath.Join(improve.Worktree, "digest", "demo.md")), "work")
	assert.NoFileExists(t, filepath.Join(improve.Worktree, ".git"))
	assert.NoDirExists(t, filepath.Join(improve.Worktree, "memory-patches"))
	r.brief(t, improve)
	r.open(t)

	r.reviewed(t, 1)
	assert.Len(t, r.calls(t, "session/new"), 2)
	assert.Equal(t, "be brief", r.selfFile(t, "prompt.md"))
	report := lastAgentText(r.transcript(t, r.workspace, improve.ID).Entries)
	assert.Contains(t, report, "shorter replies")
	assert.Contains(t, report, "+be brief")
	assert.Equal(t, 1, r.session(t, r.workspace, improve.ID).OpenCount)
	assert.Contains(t, r.selfFile(t, filepath.Join("reports", time.Now().Format(time.DateOnly)+".md")), "+be brief")
	assert.Contains(t, r.notes(t), notePost{Workspace: r.workspace, Session: improve.ID, Title: "Night review", Message: "1 change", Kind: "done"})
	assert.Contains(t, r.settingsTree(t), "self-reset")
}

func TestNightReportEndsWithTomorrow(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	improve := r.improve(t)
	write(t, filepath.Join(improve.Worktree, "tomorrow.md"), "demo: finish the cart test\n")
	r.brief(t, improve)

	r.open(t)

	r.reviewed(t, 1)
	report := lastAgentText(r.transcript(t, r.workspace, improve.ID).Entries)
	assert.True(t, strings.HasSuffix(report, "\n\n**Tomorrow**\n\ndemo: finish the cart test"), report)
	assert.NotContains(t, report, "Dropped")
	assert.Equal(t, "be brief", r.selfFile(t, "prompt.md"))
	assert.Contains(t, r.notes(t), notePost{Workspace: r.workspace, Session: improve.ID, Title: "Night review", Message: "1 change, notes for tomorrow", Kind: "done"})
}

func TestNightRunsInHomeWithEveryDigest(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	home, err := r.h.Svc.EnsureHome(t.Context())
	require.NoError(t, err)
	r.subscribe(t, home.ID)
	other := r.fixture.workspace(t, newRepo(t))
	require.NoError(t, r.h.Svc.TouchWorkspace(t.Context(), r.workspace))
	r.enable(t)
	r.day(t, r.workspace)
	r.day(t, other)

	r.runNight(t)

	improve := r.improveIn(t, home.ID)
	digests, err := os.ReadDir(filepath.Join(improve.Worktree, "digest"))
	require.NoError(t, err)
	assert.Len(t, digests, 2)
	assert.Empty(t, r.nights(t, r.workspace))
	r.open(t)
	testutil.Eventually(t, func() bool {
		return slices.ContainsFunc(r.reviews(t), func(n notePost) bool { return n.Workspace == home.ID })
	}, wait)
}

func TestOfferUndoesWithoutATurn(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	improve := r.fullNight(t)
	prompts := len(r.calls(t, "session/prompt"))
	items := r.openEntry(t, r.workspace, improve.ID).Items
	require.Len(t, items, 1)

	require.NoError(t, r.run(t, r.workspace, "agents.open-answer", map[string]any{"session": improve.ID, "offers": []string{items[0].ID}}, nil))

	assert.Empty(t, r.selfFile(t, "prompt.md"))
	assert.Equal(t, 0, r.session(t, r.workspace, improve.ID).OpenCount)
	testutil.Never(t, func() bool { return len(r.calls(t, "session/prompt")) > prompts }, 500*time.Millisecond)
}

func TestNightLogsGoWithTheirSandbox(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	improve := r.improve(t)
	projects := filepath.Join(r.home, ".claude", "projects")
	logDir := func(path string) string { return filepath.Join(projects, nonWord.ReplaceAllString(path, "-")) }
	log := func(dir string) {
		require.NoError(t, os.MkdirAll(dir, 0o700))
		write(t, filepath.Join(dir, "s.jsonl"), "digest")
	}
	log(logDir(improve.Worktree))
	real, err := filepath.EvalSymlinks(improve.Worktree)
	require.NoError(t, err)
	log(logDir(real))
	other := filepath.Join(projects, "-Users-me-work")
	log(other)
	r.open(t)
	r.reviewed(t, 1)
	assert.DirExists(t, logDir(improve.Worktree), "the Improve session stays until the next night")

	r.day(t, r.workspace)
	r.runNight(t)

	r.gone(t, logDir(improve.Worktree))
	r.gone(t, logDir(real))
	assert.DirExists(t, other)
}

func TestDeclareRefusedOnceTheNightApplied(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	improve := r.fullNight(t)
	write(t, filepath.Join(improve.Worktree, "prompt.md"), "later")

	err := r.runAs(t, r.workspace, improve.ID, "agents.self-declare", map[string]any{"summary": "too late"}, nil)

	assert.ErrorContains(t, err, "this night's changes are already applied")
}

func TestNightEmptyDigestStartsNothing(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	improve := r.fullNight(t)
	started := len(r.calls(t, "session/new"))

	r.runNight(t)

	testutil.Never(t, func() bool { return len(r.calls(t, "session/new")) > started }, time.Second)
	assert.Equal(t, 1, r.session(t, r.workspace, improve.ID).OpenCount)
	assert.DirExists(t, improve.Worktree)
}

func TestNightOffKeepsNothing(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	r.day(t, r.workspace)

	err := r.run(t, r.workspace, "agents.night-run", nil, nil)

	assert.ErrorContains(t, err, "self-improvement is off")
	assert.Empty(t, r.nights(t, r.workspace))
}

func TestTurningOffStopsARunningNight(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	improve := r.improve(t)
	r.brief(t, improve)

	r.selfEvent(t, "self-enabled", false)

	r.waitStatus(t, r.workspace, improve.ID, "closed")
	r.reviewed(t, 1)
	assert.Equal(t, "Stopped: self-improvement is off", r.reviews(t)[0].Message)
	assert.Empty(t, r.selfFile(t, "prompt.md"))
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

func TestFinishedNightMovesTheDigestOn(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	improve := r.fullNight(t)

	r.runNight(t)

	testutil.Never(t, func() bool { return r.improve(t).ID != improve.ID }, time.Second)
}

func TestSessionFailureEndsNight(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		step map[string]any
	}{
		{"internal", map[string]any{"match": improveMatch, "fail": "boom"}},
		{"rate limit", map[string]any{"match": improveMatch, "fail": "slow down", "errorKind": "rate_limited"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := startRig(t, []string{"CLUBMATE_AGENTS_NET_RETRY_AFTER=10ms"}, tc.step)
			r.enable(t)
			r.day(t, r.workspace)

			r.runNight(t)

			improve := r.improve(t)
			r.waitStatus(t, r.workspace, improve.ID, "closed")
			r.gone(t, improve.Worktree)
			assert.Len(t, r.calls(t, "session/prompt"), 2)
			assert.NotContains(t, r.logText(t, improve.ID), "retrying")
			r.reviewed(t, 1)
			got := r.reviews(t)[0]
			assert.Contains(t, got.Message, "Stopped: a night session failed")
			assert.Empty(t, got.Session)
			assert.NoFileExists(t, filepath.Join(r.h.Dirs.PluginState("agents"), "self", "reports", time.Now().Format(time.DateOnly)+".md"))
		})
	}
}

func TestImproveAtItsLimitStillReports(t *testing.T) {
	t.Parallel()
	r := startRig(t, []string{"CLUBMATE_AGENTS_NIGHT_SESSION_LIMIT=3s"})
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	improve := r.improve(t)
	r.brief(t, improve)

	r.reviewed(t, 1)

	assert.Equal(t, "Nothing landed, see the report", r.reviews(t)[0].Message)
	assert.Empty(t, r.selfFile(t, "prompt.md"))
	assert.Contains(t, lastAgentText(r.transcript(t, r.workspace, improve.ID).Entries), "Night review: a night session reached its time limit")
	assert.Equal(t, "closed", r.session(t, r.workspace, improve.ID).Status)
}

func TestCancelledImproveAppliesNothing(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	improve := r.improve(t)
	r.brief(t, improve)

	require.NoError(t, r.run(t, r.workspace, "agents.cancel", map[string]any{"session": improve.ID}, nil))

	r.waitStatus(t, r.workspace, improve.ID, "closed")
	r.reviewed(t, 1)
	assert.Empty(t, r.selfFile(t, "prompt.md"))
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

func TestNextNightDeletesPrevious(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil)
	improve := r.fullNight(t)
	write(t, filepath.Join(improve.Worktree, "left-over"), "x")

	r.day(t, r.workspace)
	r.runNight(t)

	r.reviewed(t, 2)
	assert.Empty(t, r.session(t, r.workspace, improve.ID).ID)
	assert.NoFileExists(t, filepath.Join(improve.Worktree, "left-over"))
	assert.NoDirExists(t, filepath.Join(improve.Worktree, "reports"))
	assert.Equal(t, "Nothing to change tonight.", lastAgentText(r.transcript(t, r.workspace, r.improve(t).ID).Entries))
	assert.FileExists(t, filepath.Join(r.h.Dirs.PluginState("agents"), "self", "reports", time.Now().Format(time.DateOnly)+".md"))
}

func TestReportCountsRefusedRequests(t *testing.T) {
	t.Parallel()
	r := startRig(t, nil, map[string]any{"match": improveMatch, "permission": map[string]any{
		"toolCall": map[string]any{"toolCallId": "t1", "title": "Write /outside"},
		"options":  []map[string]any{{"optionId": "no", "name": "No", "kind": "reject_once"}},
	}})
	r.enable(t)
	r.day(t, r.workspace)
	r.runNight(t)
	r.open(t)

	r.reviewed(t, 1)

	assert.Equal(t, "Nothing landed, see the report", r.reviews(t)[0].Message)
	assert.Contains(t, lastAgentText(r.transcript(t, r.workspace, r.improve(t).ID).Entries), "- Refused: 1")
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

func TestNightQuestionDoesNotNeedYou(t *testing.T) {
	t.Parallel()
	f := startNight(t, nil, []map[string]any{{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Merge these two?"}}}})
	workspace := f.workspace(t, newRepo(t))
	night := f.nightSession(t, workspace, t.TempDir())

	got := f.waitStatus(t, workspace, night, "done")

	assert.False(t, got.NeedsYou)
	assert.Equal(t, "service", got.Group)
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

func TestNightOffersSkipAging(t *testing.T) {
	t.Parallel()
	f := startNight(t, []string{"CLUBMATE_AGENTS_OPEN_AFTER=1ms"}, nightEcho, backlogDir(t))
	workspace := f.workspace(t, newRepo(t))
	night := f.nightSession(t, workspace, t.TempDir())
	f.waitStatus(t, workspace, night, "done")
	f.postItems(t, workspace, night, offer("undo it"))
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": night}, nil))

	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, offer("add a screen"))
	testutil.Eventually(t, func() bool { return f.session(t, workspace, session).OpenCount == 0 }, wait)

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

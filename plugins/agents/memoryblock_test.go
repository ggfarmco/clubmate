package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func memoryManifest(t *testing.T, results map[string]any, errs map[string]string, delays map[string]int) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id": "memory", "name": "Memory", "version": "0.1.0", "protocol": 1, "command": []string{"echo"},
		"contributes": map[string]any{"commands": []map[string]any{
			{"id": "memory.engine", "title": "Engine", "hidden": true, "scope": "app"},
			{"id": "memory.block", "title": "Block", "hidden": true, "scope": "app"},
			{"id": "memory.paths", "title": "Paths", "hidden": true, "scope": "app"},
		}},
		"echoResults": results, "echoErrors": errs, "echoDelays": delays,
	})
	require.NoError(t, err)
	return string(raw)
}

func promptHas(text string) func(fakeCall) bool {
	return func(c fakeCall) bool { return strings.Contains(string(c.Params), text) }
}

func TestEnginePluginGivesMemoryBlockOnceAndDisablesAutoMemory(t *testing.T) {
	t.Parallel()
	mem := memoryManifest(t, map[string]any{"memory.block": map[string]any{"text": "[Clubmate memory] RULE-ONE"}}, map[string]string{"memory.engine": "down"}, nil)
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, newRepo(t))
	f.switchMemory(t, nil, workspace)
	session := f.newSession(t, workspace)
	f.waitCall(t, "session/new", promptHas(`"CLAUDE_CODE_DISABLE_AUTO_MEMORY":"1"`))

	f.prompt(t, workspace, session, "first")
	f.waitCall(t, "session/prompt", promptHas("RULE-ONE"))
	f.waitStatus(t, workspace, session, "done")
	f.prompt(t, workspace, session, "second")
	f.waitCall(t, "session/prompt", promptHas("second"))
	assert.Len(t, filterCalls(f.calls(t, "session/prompt"), promptHas("RULE-ONE")), 1)
}

func TestSessionStartsWithoutBlockWhenMemoryFails(t *testing.T) {
	t.Parallel()
	mem := memoryManifest(t, map[string]any{
		"memory.block": map[string]any{"text": "[Clubmate memory] SLOW"},
	}, map[string]string{"memory.engine": "down"}, map[string]int{"memory.block": int(testutil.Timeout(10 * time.Second).Milliseconds())})
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, newRepo(t))
	f.switchMemory(t, nil, workspace)
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "hello")
	got := f.waitCall(t, "session/prompt", promptHas("hello"))
	assert.NotContains(t, string(got.Params), "SLOW")
}

func TestSessionOpenAtTheSwitchGetsTheBlockOnItsNextTurn(t *testing.T) {
	t.Parallel()
	mem := memoryManifest(t, map[string]any{
		"memory.block": map[string]any{"text": "[Clubmate memory] RULE-ONE"},
	}, map[string]string{"memory.engine": "down"}, nil)
	f := start(t, map[string]any{"resume": true}, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "first")
	f.waitStatus(t, workspace, session, "done")

	f.switchMemory(t, nil, workspace)
	f.restartPlugin(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": session}, nil))
	f.waitCall(t, "session/resume", promptHas(`"CLAUDE_CODE_DISABLE_AUTO_MEMORY":"1"`))
	for _, text := range []string{"second", "third"} {
		f.prompt(t, workspace, session, text)
		f.waitCall(t, "session/prompt", promptHas(text))
		f.waitStatus(t, workspace, session, "done")
	}

	got := filterCalls(f.calls(t, "session/prompt"), promptHas("RULE-ONE"))
	require.Len(t, got, 1)
	assert.Contains(t, string(got[0].Params), "second")
}

func TestEngineFromMemoryPluginOnlyKeptAcrossAgentsRestart(t *testing.T) {
	t.Parallel()
	mem := memoryManifest(t, nil, map[string]string{"memory.engine": "down", "memory.block": "down"}, nil)
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, newRepo(t))
	other := f.workspace(t, newRepo(t))
	f.publishMemory(t, "plugin:triggers", nil, workspace)
	testutil.Never(t, func() bool {
		_, ok, err := f.h.KV.Get(t.Context(), "agents", "memory-engine")
		return err == nil && ok
	}, 2*time.Second)
	f.switchMemory(t, nil, workspace)

	f.restartPlugin(t, workspace)
	on, off := f.newSession(t, workspace), f.newSession(t, other)
	f.waitCall(t, "session/new", func(c fakeCall) bool { return promptHas(on)(c) && noAutoMemory(c) })
	f.waitCall(t, "session/new", func(c fakeCall) bool { return promptHas(off)(c) && !noAutoMemory(c) })
}

func TestOldMemoryRecordIsOnUntilTheWorkspacesAreNamed(t *testing.T) {
	t.Parallel()
	mem := memoryManifest(t, nil, map[string]string{"memory.engine": "down", "memory.block": "down"}, nil)
	f := startSeeded(t, nil, map[string]any{}, func(h *testutil.PluginHarness) {
		require.NoError(t, h.KV.Set(t.Context(), "agents", "memory-engine", []byte(`{"engine":"plugin","pathRepos":[]}`)))
	}, testutil.EchoPluginDirAs(t, mem))
	workspace, other := f.workspace(t, newRepo(t)), f.workspace(t, newRepo(t))
	before := f.newSession(t, other)
	f.waitCall(t, "session/new", func(c fakeCall) bool { return promptHas(before)(c) && noAutoMemory(c) })

	f.switchMemory(t, nil, workspace)
	after := f.newSession(t, other)
	f.waitCall(t, "session/new", func(c fakeCall) bool { return promptHas(after)(c) && !noAutoMemory(c) })
}

func TestSharedRepoGetsMemoryOnlyInTheWorkspaceThatIsOn(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	mem := memoryManifest(t, map[string]any{
		"memory.block": map[string]any{"text": "[Clubmate memory] RULE-ONE"},
		"memory.paths": map[string]any{"text": "[Clubmate memory] PATH-FACT"},
	}, map[string]string{"memory.engine": "down"}, nil)
	f := start(t, map[string]any{"prompt": []map[string]any{editStep("edit-it", "e1", filepath.Join(repo, "a.go"))}}, testutil.EchoPluginDirAs(t, mem))
	workspace, other := f.workspace(t, repo), f.workspace(t, repo)
	f.switchMemory(t, []string{repo}, workspace)
	got := map[string]bool{}
	for _, ws := range []string{other, workspace} {
		session := f.newSession(t, ws)
		for _, text := range []string{"edit-it", "next"} {
			f.prompt(t, ws, session, text)
			f.waitStatus(t, ws, session, "done")
		}
		seen := func(text string) bool {
			return len(filterCalls(f.calls(t, "session/prompt"), promptHas(text))) > 0
		}
		got[ws+" block"], got[ws+" path"] = seen("RULE-ONE"), seen("PATH-FACT")
		got[ws+" dir"] = f.lastAttachDir(t, session) != ""
		got[ws+" env"] = len(filterCalls(f.calls(t, "session/new"), func(c fakeCall) bool { return promptHas(session)(c) && noAutoMemory(c) })) > 0
	}
	assert.Equal(t, map[string]bool{
		other + " block": false, other + " path": false, other + " dir": false, other + " env": false,
		workspace + " block": true, workspace + " path": true, workspace + " dir": true, workspace + " env": true,
	}, got)
}

func TestSwitchOffStopsTheBlockAndPathFactsOfAnOpenSession(t *testing.T) {
	t.Parallel()
	f, workspace, repo := startPathFacts(t, false)
	other := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "hello")
	f.waitStatus(t, workspace, session, "done")
	f.switchMemory(t, []string{repo}, other)

	f.prompt(t, workspace, session, "edit-it")
	f.waitStatus(t, workspace, session, "done")
	f.prompt(t, workspace, session, "next")
	f.waitCall(t, "session/prompt", promptHas("next"))
	assert.Empty(t, filterCalls(f.calls(t, "session/prompt"), promptHas("PATH-FACT")))
	assert.NoFileExists(t, filepath.Join(f.lastAttachDir(t, session), "findings", "e1.memory"))
}

func noAutoMemory(c fakeCall) bool {
	return promptHas(`"CLAUDE_CODE_DISABLE_AUTO_MEMORY":"1"`)(c)
}

func (f *fixture) publishMemory(t *testing.T, source string, pathRepos []string, on ...string) {
	t.Helper()
	rows := []map[string]any{}
	for _, id := range on {
		rows = append(rows, map[string]any{"id": id, "engine": "plugin"})
	}
	raw, err := json.Marshal(map[string]any{"workspaces": rows, "pathRepos": append([]string{}, pathRepos...)})
	require.NoError(t, err)
	_, err = f.h.Bus.Publish(t.Context(), "memory.changed", source, raw)
	require.NoError(t, err)
}

func (f *fixture) switchMemory(t *testing.T, pathRepos []string, on ...string) {
	t.Helper()
	f.publishMemory(t, "plugin:memory", pathRepos, on...)
	want := append(append([]string{`"workspaces"`}, on...), pathRepos...)
	testutil.Eventually(t, func() bool {
		raw, ok, err := f.h.KV.Get(t.Context(), "agents", "memory-engine")
		return err == nil && ok && !slices.ContainsFunc(want, func(s string) bool { return !strings.Contains(string(raw), s) })
	}, wait)
}

func filterCalls(calls []fakeCall, keep func(fakeCall) bool) []fakeCall {
	var out []fakeCall
	for _, c := range calls {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

func startPathFacts(t *testing.T, codex bool) (*fixture, string, string) {
	t.Helper()
	repo := newRepo(t)
	mem := memoryManifest(t, map[string]any{
		"memory.block": map[string]any{"text": ""},
		"memory.paths": map[string]any{"text": "[Clubmate memory] PATH-FACT"},
	}, map[string]string{"memory.engine": "down"}, nil)
	script := map[string]any{"prompt": []map[string]any{editStep("edit-it", "e1", filepath.Join(repo, "a.go"))}}
	launch := start
	if codex {
		launch = startCodex
	}
	f := launch(t, script, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, repo)
	f.switchMemory(t, []string{repo}, workspace)
	return f, workspace, repo
}

func TestEditDeliversPathFactThroughHook(t *testing.T) {
	t.Parallel()
	f, workspace, _ := startPathFacts(t, false)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "edit-it")
	f.waitStatus(t, workspace, session, "done")

	dir := f.lastAttachDir(t, session)
	require.NotEmpty(t, dir)
	var text string
	testutil.Eventually(t, func() bool {
		raw, err := os.ReadFile(filepath.Join(dir, "findings", "e1.memory"))
		text = string(raw)
		return err == nil
	}, wait)
	assert.Equal(t, "[Clubmate memory] PATH-FACT", text)
	rules, err := os.ReadFile(filepath.Join(dir, "rules.json"))
	require.NoError(t, err)
	assert.JSONEq(t, "[]", string(rules))

	f.prompt(t, workspace, session, "next")
	f.waitCall(t, "session/prompt", promptHas("PATH-FACT"))
	assert.NoFileExists(t, filepath.Join(dir, "findings", "e1.memory"))
}

func TestCodexPathFactGoesWithNextPrompt(t *testing.T) {
	t.Parallel()
	f, workspace, _ := startPathFacts(t, true)
	session := f.newCodex(t, workspace)
	f.prompt(t, workspace, session, "edit-it")
	f.waitStatus(t, workspace, session, "done")
	f.prompt(t, workspace, session, "next")
	got := f.waitCall(t, "session/prompt", promptHas("next"))
	assert.Contains(t, string(got.Params), "PATH-FACT")
}

func TestRefreshReadsTheStateFromTheMemoryPlugin(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	mem := memoryManifest(t, map[string]any{"memory.engine": map[string]any{
		"workspaces": []map[string]any{{"id": "prj_on", "engine": "plugin"}, {"id": "prj_off", "engine": "files"}}, "pathRepos": []string{repo},
	}}, nil, nil)
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, mem))
	testutil.Eventually(t, func() bool {
		raw, ok, err := f.h.KV.Get(t.Context(), "agents", "memory-engine")
		return err == nil && ok && string(raw) == `{"workspaces":[{"id":"prj_on","engine":"plugin"}],"pathRepos":["`+repo+`"]}`
	}, wait)
}

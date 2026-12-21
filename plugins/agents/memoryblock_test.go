package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	mem := memoryManifest(t, map[string]any{
		"memory.engine": map[string]any{"engine": "plugin", "pathRepos": []string{}},
		"memory.block":  map[string]any{"text": "[Clubmate memory] RULE-ONE"},
	}, nil, nil)
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, newRepo(t))
	f.waitMemoryOn(t)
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
		"memory.engine": map[string]any{"engine": "plugin", "pathRepos": []string{}},
		"memory.block":  map[string]any{"text": "[Clubmate memory] SLOW"},
	}, nil, map[string]int{"memory.block": int(testutil.Timeout(10 * time.Second).Milliseconds())})
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, newRepo(t))
	f.waitMemoryOn(t)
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

	raw, err := json.Marshal(map[string]any{"engine": "plugin", "pathRepos": []string{}})
	require.NoError(t, err)
	_, err = f.h.Bus.Publish(t.Context(), "memory.changed", "plugin:memory", raw)
	require.NoError(t, err)
	f.waitMemoryOn(t)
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
	raw, err := json.Marshal(map[string]any{"engine": "plugin", "pathRepos": []string{}})
	require.NoError(t, err)
	_, err = f.h.Bus.Publish(t.Context(), "memory.changed", "plugin:triggers", raw)
	require.NoError(t, err)
	testutil.Never(t, func() bool {
		_, ok, err := f.h.KV.Get(t.Context(), "agents", "memory-engine")
		return err == nil && ok
	}, 2*time.Second)
	_, err = f.h.Bus.Publish(t.Context(), "memory.changed", "plugin:memory", raw)
	require.NoError(t, err)
	f.waitMemoryOn(t)

	f.restartPlugin(t, workspace)
	f.newSession(t, workspace)
	f.waitCall(t, "session/new", promptHas(`"CLAUDE_CODE_DISABLE_AUTO_MEMORY":"1"`))
}

func (f *fixture) waitMemoryOn(t *testing.T) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		raw, ok, err := f.h.KV.Get(t.Context(), "agents", "memory-engine")
		return err == nil && ok && strings.Contains(string(raw), `"plugin"`)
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
		"memory.engine": map[string]any{"engine": "plugin", "pathRepos": []string{repo}},
		"memory.block":  map[string]any{"text": ""},
		"memory.paths":  map[string]any{"text": "[Clubmate memory] PATH-FACT"},
	}, nil, nil)
	script := map[string]any{"prompt": []map[string]any{editStep("edit-it", "e1", filepath.Join(repo, "a.go"))}}
	launch := start
	if codex {
		launch = startCodex
	}
	f := launch(t, script, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, repo)
	f.waitMemoryOn(t)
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

func TestEngineFilesAddsNoHookDirForPathRepos(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	mem := memoryManifest(t, map[string]any{"memory.engine": map[string]any{"engine": "files", "pathRepos": []string{repo}}}, nil, nil)
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, mem))
	workspace := f.workspace(t, repo)
	testutil.Eventually(t, func() bool {
		raw, ok, err := f.h.KV.Get(t.Context(), "agents", "memory-engine")
		return err == nil && ok && strings.Contains(string(raw), `"files"`)
	}, wait)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "hello")
	f.waitStatus(t, workspace, session, "done")
	assert.Empty(t, f.lastAttachDir(t, session))
}

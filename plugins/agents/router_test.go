package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func startRouter(t *testing.T) (*fixture, string, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "asked.log")
	script := "#!/bin/sh\nin=$(cat)\nprintf '%s\\n' \"$in\" >> " + log + "\ncase \"$in\" in\n*maybe*) echo 'maybe fix';;\n*silent*) ;;\n*boom*) exit 1;;\n*) echo ' Fix ';;\nesac\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700))
	f := startEnv(t, []string{"CLUBMATE_TEST_CLAUDE=1", "PATH=" + dir + ":" + os.Getenv("PATH")}, map[string]any{})
	return f, f.workspace(t, newRepo(t)), log
}

type expView struct {
	Kind   string `json:"kind"`
	KindBy string `json:"kindBy"`
}

func (f *fixture) expOf(t *testing.T, workspace, session string) *expView {
	t.Helper()
	var list []struct {
		ID  string   `json:"id"`
		Exp *expView `json:"exp"`
	}
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	for _, r := range list {
		if r.ID == session {
			return r.Exp
		}
	}
	return nil
}

func (f *fixture) newPrompted(t *testing.T, workspace, text string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"prompt": text}, &out))
	return out.Session
}

func TestThePluginUnderTestStartsNoClaudeCLI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\n: > "+ran+"\n"), 0o700))
	f := startEnv(t, []string{"PATH=" + dir + ":" + os.Getenv("PATH")}, map[string]any{})
	workspace := f.workspace(t, newRepo(t))

	f.waitStatus(t, workspace, f.newPrompted(t, workspace, "repair the login"), "done")

	testutil.Never(t, func() bool {
		_, err := os.Stat(ran)
		return err == nil
	}, time.Second)
}

func TestRouterLabelsATopLevelSessionAndKeepsItAcrossARestart(t *testing.T) {
	t.Parallel()
	f, workspace, _ := startRouter(t)
	session := f.newPrompted(t, workspace, "repair the login")

	testutil.Eventually(t, func() bool {
		exp := f.expOf(t, workspace, session)
		return exp != nil && exp.Kind == "fix" && exp.KindBy == "router"
	}, wait)
	f.restartPlugin(t, workspace)

	exp := f.expOf(t, workspace, session)
	require.NotNil(t, exp)
	assert.Equal(t, "fix", exp.Kind)
	assert.Equal(t, "router", exp.KindBy)
}

func TestRouterLeavesNoKindOnABadReplyAndSkipsAChildWithAKind(t *testing.T) {
	t.Parallel()
	f, workspace, log := startRouter(t)
	parent := f.newSession(t, workspace)
	bad := []string{f.newPrompted(t, workspace, "maybe"), f.newPrompted(t, workspace, "silent"), f.newPrompted(t, workspace, "boom")}
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "kid task", "kind": "docs"}).Session

	testutil.Eventually(t, func() bool {
		raw, _ := os.ReadFile(log)
		return strings.Count(string(raw), "<prompt>") == len(bad)
	}, wait)
	testutil.Never(t, func() bool {
		for _, s := range bad {
			if f.expOf(t, workspace, s) != nil {
				return true
			}
		}
		return false
	}, time.Second)

	raw, err := os.ReadFile(log)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "kid task")
	assert.Equal(t, "", f.expOf(t, workspace, kid).KindBy)
}

func TestRouterLabelsTheFirstPromptSentToASessionStartedWithNone(t *testing.T) {
	t.Parallel()
	f, workspace, log := startRouter(t)
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "repair the login")
	testutil.Eventually(t, func() bool {
		exp := f.expOf(t, workspace, session)
		return exp != nil && exp.Kind == "fix" && exp.KindBy == "router"
	}, wait)
	f.waitStatus(t, workspace, session, "done")
	f.prompt(t, workspace, session, "second prompt")
	f.waitStatus(t, workspace, session, "done")

	raw, err := os.ReadFile(log)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(raw), "<prompt>"))
}

package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func TestAgentShellWithoutItsSessionVariableIsNotTheUser(t *testing.T) {
	sockFile := filepath.Join(t.TempDir(), "sock")
	cli := testutil.BuildBinary(t, "clubmate/cmd/clubmate")
	probe := `CLUBMATE_RUNTIME_DIR="$(dirname "$(cat "$PROBE_SOCKET_FILE")")" env -u CLUBMATE_AGENT_SESSION "$PROBE_CLI" workspace create probe`
	f := startSeeded(t, []string{"PROBE_SOCKET_FILE=" + sockFile, "PROBE_CLI=" + cli}, map[string]any{"prompt": []map[string]any{{"match": "probe", "run": probe}}}, func(h *testutil.PluginHarness) {
		require.NoError(t, os.WriteFile(sockFile, []byte(h.Dirs.CoreSocket()), 0o600))
	})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	testutil.Eventually(t, func() bool {
		var roots []pluginsdk.ProcessRoot
		return f.h.Client(t).Call(t.Context(), "process.roots", map[string]any{"workspaceId": workspace}, &roots) == nil && len(roots) > 0
	}, wait)

	f.prompt(t, workspace, session, "probe")

	run := f.waitCall(t, "run", func(fakeCall) bool { return true })
	assert.Contains(t, string(run.Params), "only the user may call workspace.create")
	var list []struct {
		Name string `json:"name"`
	}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "workspace.list", map[string]any{}, &list))
	for _, w := range list {
		assert.False(t, strings.EqualFold(w.Name, "probe"))
	}
}

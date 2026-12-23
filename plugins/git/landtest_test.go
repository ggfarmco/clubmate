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

	"clubmate/internal/plugin"
	"clubmate/internal/testutil"
)

const (
	testAgent    = "agt_0123456789abcdef"
	landAgents   = `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"agents.land-check","title":"c","hidden":true},{"id":"agents.land-gate","title":"g","hidden":true},{"id":"agents.land-done","title":"d","hidden":true},{"id":"agents.test-slot","title":"s","hidden":true}]},"echoResults":{"agents.land-check":{},"agents.land-gate":{"state":"approved"},"agents.land-done":null,"agents.test-slot":{"request":"slot1"}}}`
	landSecrets  = `{"id":"secrets","name":"Secrets","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"secrets.caller-token","title":"t","hidden":true},{"id":"secrets.caller-end","title":"e","hidden":true,"scope":"app"}]},"echoResults":{"secrets.caller-token":{"token":"cst_test"},"secrets.caller-end":null}}`
	passScript   = "true\n"
	failedScript = "echo '--- FAIL: TestBroken'; exit 1\n"
)

func testedWorktree(t *testing.T, script string) (string, string) {
	t.Helper()
	repo, feat := featWorktree(t)
	require.NoError(t, os.Mkdir(filepath.Join(repo, ".clubmate"), 0o755))
	write(t, filepath.Join(repo, ".clubmate", "land-test.sh"), script)
	git(t, repo, "add", ".clubmate")
	git(t, repo, "commit", "-qm", "land test")
	return repo, feat
}

func agentCommand(t *testing.T, h *testutil.PluginHarness, id, command string, args, out any) error {
	t.Helper()
	return h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": id, "caller": testAgent, "args": args}, out)
}

func openAgents(t *testing.T, repo string, dirs ...string) (*testutil.PluginHarness, string) {
	t.Helper()
	return openAgentsAs(t, repo, landAgents, dirs...)
}

func openAgentsAs(t *testing.T, repo, agents string, dirs ...string) (*testutil.PluginHarness, string) {
	t.Helper()
	h, id := open(t, repo, append(dirs, testutil.EchoPluginDirAs(t, agents))...)
	testutil.Eventually(t, func() bool {
		return !slices.ContainsFunc(h.Sup.Statuses(), func(s plugin.Status) bool { return s.State != "running" })
	}, readyWait)
	return h, id
}

func TestAgentLandsOnlyAfterAPassingTestRun(t *testing.T) {
	t.Parallel()
	repo, feat := testedWorktree(t, passScript)
	h, id := openAgents(t, repo)

	old := git(t, repo, "rev-parse", "main")
	err := agentCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, nil)
	require.ErrorContains(t, err, "no passing test run for this tree: call git_test with path "+feat+", then git_land again.")
	require.Equal(t, old, git(t, repo, "rev-parse", "main"))

	tree := git(t, feat, "rev-parse", "HEAD^{tree}")
	var tested struct {
		Ran  bool   `json:"ran"`
		Tree string `json:"tree"`
	}
	require.NoError(t, agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, &tested))
	calls := commandArgs(t, h, "agents.test-slot", 3)
	var started, released struct {
		Request string `json:"request"`
		PID     int    `json:"pid"`
		Release bool   `json:"release"`
	}
	require.NoError(t, json.Unmarshal(calls[1], &started))
	require.NoError(t, json.Unmarshal(calls[2], &released))
	assert.Equal(t, "slot1", started.Request)
	assert.Positive(t, started.PID)
	assert.True(t, released.Release)
	assert.True(t, strings.HasPrefix(string(calls[0]), `{"label":"git_test `))
	var res landed
	require.NoError(t, agentCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, &res))

	assert.True(t, tested.Ran)
	assert.Equal(t, tree, tested.Tree)
	assert.Equal(t, res.Commit, git(t, repo, "rev-parse", "main"))
}

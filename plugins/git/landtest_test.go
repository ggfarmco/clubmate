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

func TestAgentLandRefusesATreeWithNoTestRun(t *testing.T) {
	repo, feat := testedWorktree(t, passScript)
	old := git(t, repo, "rev-parse", "main")
	h, id := openAgents(t, repo)

	err := agentCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, nil)

	require.ErrorContains(t, err, "no passing test run for this tree: call git_test with path "+feat+", then git_land again.")
	assert.Equal(t, old, git(t, repo, "rev-parse", "main"))
}

func TestAgentLandsAfterAPassingTestRun(t *testing.T) {
	repo, feat := testedWorktree(t, passScript)
	h, id := openAgents(t, repo)

	tree := git(t, feat, "rev-parse", "HEAD^{tree}")
	var tested struct {
		Ran  bool   `json:"ran"`
		Tree string `json:"tree"`
	}
	require.NoError(t, agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, &tested))
	var res landed
	require.NoError(t, agentCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, &res))

	assert.True(t, tested.Ran)
	assert.Equal(t, tree, tested.Tree)
	assert.Equal(t, res.Commit, git(t, repo, "rev-parse", "main"))
}

func TestFailedTestRunGivesNoReceipt(t *testing.T) {
	repo, feat := testedWorktree(t, "echo 'boom: undefined: x'; exit 1\n")
	h, id := openAgents(t, repo)

	err := agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil)

	require.ErrorContains(t, err, ".clubmate/land-test.sh failed on tree")
	require.ErrorContains(t, err, "boom: undefined: x")
	require.ErrorContains(t, agentCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, nil), "no passing test run")
}

func TestTestRunThatChangesTheWorktreeGivesNoReceipt(t *testing.T) {
	repo, feat := testedWorktree(t, "echo more >> s.go\n")
	h, id := openAgents(t, repo)

	err := agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil)

	require.ErrorContains(t, err, "the worktree changed during the run")
	git(t, feat, "checkout", "s.go")
	require.ErrorContains(t, agentCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, nil), "no passing test run")
}

func TestTestReceiptSurvivesAPluginRestart(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	repo, feat := testedWorktree(t, "echo x >> '"+marker+"'\n")
	h, id := openAgents(t, repo)
	require.NoError(t, agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil))
	before := h.Sup.PIDs()
	require.NoError(t, h.Sup.Restart("git"))
	testutil.Eventually(t, func() bool {
		after := h.Sup.PIDs()
		return len(after) == len(before) && !slices.Equal(after, before) && runCommand(t, h, id, "git.worktree-index", nil, nil) == nil
	}, readyWait)

	var again struct {
		Cached bool `json:"cached"`
	}
	require.NoError(t, agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, &again))

	assert.True(t, again.Cached)
	data, err := os.ReadFile(marker)
	require.NoError(t, err)
	assert.Equal(t, "x\n", string(data))
}

func TestUserLandIsNotCheckedForATestRun(t *testing.T) {
	repo, feat := testedWorktree(t, failedScript)
	h, id := open(t, repo)

	var res landed
	require.NoError(t, runCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, &res))

	assert.Equal(t, res.Commit, git(t, repo, "rev-parse", "main"))
}

func TestSameTestFailingTwiceOnATreeIsReported(t *testing.T) {
	repo, feat := testedWorktree(t, failedScript)
	h, id := openAgents(t, repo)

	first := agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil)
	second := agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil)

	require.Error(t, first)
	assert.NotContains(t, first.Error(), "failed twice")
	require.ErrorContains(t, second, "the same test failed twice (TestBroken): fix it when your change breaks it; delete it when it is flaky")
}

func TestTestRunHoldsATestSlotUntilTheScriptEnds(t *testing.T) {
	repo, feat := testedWorktree(t, passScript)
	h, id := openAgents(t, repo)

	require.NoError(t, agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil))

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
}

func TestTestRunDoesNotStartWhileAReleasePausesTheSlots(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	repo, feat := testedWorktree(t, "touch "+ran+"\n")
	h, id := openAgentsAs(t, repo, strings.Replace(landAgents, `{"request":"slot1"}`, `{"paused":"release v1.2.3"}`, 1))

	err := agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil)

	require.ErrorContains(t, err, "nothing was tested: release v1.2.3 runs on this Mac")
	assert.NoFileExists(t, ran)
}

func TestLandTestEnvCarriesTheCallerOfTheAskingSession(t *testing.T) {
	out := filepath.Join(t.TempDir(), "caller")
	repo, feat := testedWorktree(t, `printf %s "$CLUBMATE_SECRETS_CALLER" > `+out+"\n")
	h, id := openAgents(t, repo, testutil.EchoPluginDirAs(t, landSecrets))

	require.NoError(t, agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil))

	data, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Equal(t, "cst_test", string(data))
	asked := testutil.EchoCalls[map[string]any](t, h, "secrets.caller-token", 1)[0]
	assert.Equal(t, "test", asked["kind"])
	assert.Equal(t, testAgent, asked["session"])
	assert.Equal(t, asked["id"], testutil.EchoCalls[map[string]any](t, h, "secrets.caller-end", 1)[0]["id"])
	require.ErrorContains(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "git.test-runs"}, nil), "only for the secrets plugin")
	var open struct {
		Runs []string `json:"runs"`
	}
	require.NoError(t, h.PluginCallResult(t, "secrets", "command.run", map[string]any{"id": "git.test-runs"}, &open))
	assert.Empty(t, open.Runs)
}

func TestOnlyTheUsersOwnTestRunCountsAsTheUser(t *testing.T) {
	for name, tt := range map[string]struct {
		run        func(h *testutil.PluginHarness, args map[string]any) error
		unattended any
	}{
		"job": {func(h *testutil.PluginHarness, args map[string]any) error {
			return h.PluginCall(t, "cron", "command.run", args)
		}, true},
		"user": {func(h *testutil.PluginHarness, args map[string]any) error {
			return h.Client(t).Call(t.Context(), "command.run", args, nil)
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			repo, feat := testedWorktree(t, passScript)
			h, id := openAgents(t, repo, testutil.EchoPluginDirAs(t, landSecrets))

			require.NoError(t, tt.run(h, map[string]any{"id": "git.test", "workspaceId": id, "agent": name == "job", "args": map[string]string{"path": feat}}))

			asked := testutil.EchoCalls[map[string]any](t, h, "secrets.caller-token", 1)[0]
			assert.Nil(t, asked["session"])
			assert.Equal(t, tt.unattended, asked["unattended"])
		})
	}
}

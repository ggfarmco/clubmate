package main_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const elsewhereFactory = `{"id":"factory","name":"Factory","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"factory.runs-here","title":"Runs here","hidden":true}]},"echoResults":{"factory.runs-here":{"here":false,"mac":"MacBook Air"}}}`

func TestACutOffCardOfAnotherMacDoesNotGoOn(t *testing.T) {
	t.Parallel()
	dir := testutil.EchoPluginDirAs(t, elsewhereFactory)
	f := startEnv(t, []string{"CLUBMATE_AGENTS_RUNS_HERE_AGAIN=50ms"}, longTurn(t), dir)
	c := cardEnv{f: f, repo: newRepo(t)}
	c.workspace = f.workspace(t, c.repo)
	worker, err := c.newCardSession(t, "")
	require.NoError(t, err)
	kid := f.newChild(t, c.workspace, worker, map[string]any{"title": "Kid", "prompt": "long"}).Session
	f.prompt(t, c.workspace, worker, "long")
	ids := []string{f.agentID(t, c.workspace, worker), f.agentID(t, c.workspace, kid)}
	testutil.Eventually(t, func() bool {
		return len(f.promptsTo(t, ids[0], "long")) == 1 && len(f.promptsTo(t, ids[1], "long")) == 1
	}, wait)

	f.restartPlugin(t, c.workspace)

	for _, session := range []string{worker, kid} {
		testutil.Eventually(t, func() bool {
			return slices.ContainsFunc(ofKind(f.transcript(t, c.workspace, session).Entries, "notice"), func(e entry) bool {
				return strings.Contains(string(e.Notice), "This card runs on MacBook Air")
			})
		}, wait)
	}
	for _, id := range ids {
		assert.Empty(t, f.promptsTo(t, id, cutOffText))
	}

	f.restartPlugin(t, c.workspace)
	testutil.Never(t, func() bool { return len(f.promptsTo(t, ids[0], "[Clubmate]")) > 0 }, quiet)
	here := strings.Replace(elsewhereFactory, `"here":false`, `"here":true`, 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "factory", "plugin.json"), []byte(here), 0o600))
	require.NoError(t, f.h.Sup.Restart("factory"))
	for _, id := range ids {
		testutil.Eventually(t, func() bool { return len(f.promptsTo(t, id, "This card runs on this Mac now")) == 1 }, wait)
	}
}

func TestAFactoryThatDoesNotAnswerHoldsOnlyItsCard(t *testing.T) {
	t.Parallel()
	silent := strings.Replace(elsewhereFactory, `"echoResults":{"factory.runs-here":{"here":false,"mac":"MacBook Air"}}`, `"echoErrors":{"factory.runs-here":"not now"}`, 1)
	dir := testutil.EchoPluginDirAs(t, silent)
	f := startEnv(t, []string{"CLUBMATE_AGENTS_RUNS_HERE_AGAIN=50ms"}, map[string]any{"prompt": []map[string]any{{"match": "build it", "fail": "boom", "errorKind": "server_error"}, {"echo": true}}}, dir)
	c := cardEnv{f: f, repo: newRepo(t)}
	c.workspace = f.workspace(t, c.repo)
	worker, err := c.newCardSession(t, "")
	require.NoError(t, err)
	f.prompt(t, c.workspace, worker, "build it")
	f.waitStatus(t, c.workspace, worker, "error")
	agent := f.agentID(t, c.workspace, worker)

	resumed := make(chan error, 1)
	go func() {
		resumed <- f.run(t, c.workspace, "agents.resume", map[string]any{"session": worker}, nil)
	}()
	testutil.Eventually(t, func() bool { return len(resumed) == 1 }, wait)
	require.NoError(t, <-resumed)
	assert.Empty(t, f.promptsTo(t, agent, "Your turn ended with an error"))

	here := strings.Replace(elsewhereFactory, `"here":false`, `"here":true`, 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "factory", "plugin.json"), []byte(here), 0o600))
	require.NoError(t, f.h.Sup.Restart("factory"))
	testutil.Eventually(t, func() bool { return len(f.promptsTo(t, agent, "Your turn ended with an error")) == 1 }, wait)
}

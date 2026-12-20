package main_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const askedText = "queued: approved; waits for the user's yes"

func (q queueSetup) askCard(t *testing.T, l queueLander) string {
	t.Helper()
	cards := q.f.session(t, q.workspace, l.id).CardRequests
	require.Len(t, cards, 1)
	return cards[0]
}

func TestUserYesPromptsLanderToLand(t *testing.T) {
	t.Parallel()
	q := startQueue(t, false)
	a := q.landerFinish(t, "A", "x.go", "ask")
	require.ErrorContains(t, q.land(t, a), askedText)
	agent := q.f.session(t, q.workspace, a.id).AgentSessionID

	require.NoError(t, q.f.run(t, q.workspace, "agents.land-answer", map[string]any{"request": q.askCard(t, a), "action": "merge"}, nil))

	testutil.Eventually(t, func() bool { return len(q.f.promptsTo(t, agent, "Call git_land again")) == 1 }, wait)
	q.f.restartPlugin(t, q.workspace)
	tip := git(t, q.repo, "rev-parse", "main")
	require.NoError(t, q.land(t, a))
	assert.NotEqual(t, tip, git(t, q.repo, "rev-parse", "main"))
	assert.Empty(t, q.f.session(t, q.workspace, a.id).CardRequests)
}

func TestAskHeadIsPassedByReadyEntry(t *testing.T) {
	t.Parallel()
	q := startQueue(t, false)
	a, b := q.landerFinish(t, "A", "x.go", "ask"), q.lander(t, "B", "y.go")
	require.ErrorContains(t, q.land(t, a), askedText)

	require.NoError(t, q.land(t, b))

	q.waitTurn(t, a)
	assert.Equal(t, "head", q.queue(t).Entries[0].State)
	assert.Empty(t, q.f.session(t, q.workspace, a.id).CardRequests)
}

func TestAgentCannotAnswerQueueAsk(t *testing.T) {
	t.Parallel()
	q := startQueue(t, false)
	a := q.landerFinish(t, "A", "x.go", "ask")
	require.ErrorContains(t, q.land(t, a), askedText)

	err := q.f.runFrom(t, q.workspace, a.id, "agents.land-answer", map[string]any{"request": q.askCard(t, a), "action": "merge"}, nil)

	require.ErrorContains(t, err, "only the user")
	assert.Equal(t, "asks", q.queue(t).Entries[0].State)
}

func TestCardSessionLandsWithoutTheYesOnlyAfterTheFactorysLandPrompt(t *testing.T) {
	t.Parallel()
	q := startQueue(t, false)
	branch := "factory/1-add-a-login"
	worktree := filepath.Join(q.repo, ".worktrees", "card")
	git(t, q.repo, "worktree", "add", "-q", "-b", branch, worktree)
	var kid child
	args := map[string]any{"prompt": "work", "worktree": worktree, "card": map[string]any{"board": "fb_1", "id": "fc_0123456789abcdef", "number": 1, "title": "Add a login", "step": "dev", "stepTitle": "Developer"}}
	require.NoError(t, q.f.h.PluginCallResult(t, "factory", "command.run", map[string]any{"id": "agents.new", "workspaceId": q.workspace, "args": args}, &kid))
	write(t, filepath.Join(worktree, "login.go"), "package login\n")
	git(t, worktree, "add", ".")
	git(t, worktree, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "add a login")
	lander := queueLander{id: kid.Session, worktree: worktree, branch: branch}
	testutil.Eventually(t, func() bool {
		return slices.ContainsFunc(q.f.calls(t, "session/prompt"), func(c fakeCall) bool {
			return strings.Contains(string(c.Params), "[Clubmate finish mode: card]")
		})
	}, wait)

	require.ErrorContains(t, q.land(t, lander), askedText)
	landPrompt := map[string]any{"session": kid.Session, "text": "The final gate passed: run git_test, then git_land.", "cardLand": true}
	require.ErrorContains(t, q.f.run(t, q.workspace, "agents.prompt", landPrompt, nil), "only the factory plugin may set cardLand")
	require.NoError(t, q.f.h.PluginCallResult(t, "factory", "command.run", map[string]any{"id": "agents.prompt", "workspaceId": q.workspace, "args": landPrompt}, nil))
	tip := git(t, q.repo, "rev-parse", "main")

	require.NoError(t, q.land(t, lander))

	assert.NotEqual(t, tip, git(t, q.repo, "rev-parse", "main"))
}

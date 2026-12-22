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

type cardQueue struct {
	queueSetup
	manifest string
}

func startCardQueue(t *testing.T, gated bool) cardQueue {
	t.Helper()
	root := testutil.EchoPluginDirAs(t, factoryAnswers(t, map[string]any{"ok": true}, "", 0))
	return cardQueue{queueSetup: startQueueIn(t, gated, nil, []string{root}), manifest: filepath.Join(root, "factory", "plugin.json")}
}

func factoryAnswers(t *testing.T, reply map[string]any, fail string, delay time.Duration) string {
	t.Helper()
	m := map[string]any{
		"id": "factory", "name": "Factory", "version": "0.1.0", "protocol": 1, "command": []string{"echo"},
		"contributes": map[string]any{"commands": []map[string]any{{"id": "factory.may-land", "title": "May land", "hidden": true}}},
		"echoResults": map[string]any{"factory.may-land": reply},
		"echoDelays":  map[string]int64{"factory.may-land": delay.Milliseconds()},
	}
	if fail != "" {
		m["echoErrors"] = map[string]string{"factory.may-land": fail}
	}
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	return string(raw)
}

func (q cardQueue) answers(t *testing.T, reply map[string]any, fail string, delay time.Duration) {
	t.Helper()
	next := q.manifest + ".next"
	require.NoError(t, os.WriteFile(next, []byte(factoryAnswers(t, reply, fail, delay)), 0o600))
	require.NoError(t, os.Rename(next, q.manifest))
}

func (q cardQueue) cardLander(t *testing.T) queueLander {
	t.Helper()
	branch := "factory/1-add-a-login"
	worktree := filepath.Join(q.repo, ".worktrees", "card")
	git(t, q.repo, "worktree", "add", "-q", "-b", branch, worktree)
	var kid child
	args := map[string]any{"prompt": "work", "worktree": worktree, "card": map[string]any{"board": "fb_1", "id": "fc_0123456789abcdef", "number": 1, "title": "Add a login", "step": "dev", "stepTitle": "Developer"}}
	require.NoError(t, q.f.h.PluginCallResult(t, "factory", "command.run", map[string]any{"id": "agents.new", "workspaceId": q.workspace, "args": args}, &kid))
	write(t, filepath.Join(worktree, "login.go"), "package login\n")
	git(t, worktree, "add", ".")
	git(t, worktree, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "add a login")
	testutil.Eventually(t, func() bool {
		return slices.ContainsFunc(q.f.calls(t, "session/prompt"), func(c fakeCall) bool {
			return strings.Contains(string(c.Params), "[Clubmate finish mode: card]")
		})
	}, wait)
	return queueLander{id: kid.Session, worktree: worktree, branch: branch}
}

func (q cardQueue) landPrompt(l queueLander) map[string]any {
	return map[string]any{"session": l.id, "text": "The final gate passed: run git_test, then git_land.", "cardLand": true}
}

func (q cardQueue) askToLand(t *testing.T, l queueLander) {
	t.Helper()
	require.NoError(t, q.f.h.PluginCallResult(t, "factory", "command.run", map[string]any{"id": "agents.prompt", "workspaceId": q.workspace, "args": q.landPrompt(l)}, nil))
}

func (q cardQueue) asked(t *testing.T) []json.RawMessage {
	t.Helper()
	return echoedN(t, q.f, "factory.may-land", 0)
}

func TestCardSessionLandsWithoutTheYesOnlyAfterTheFactorysLandPrompt(t *testing.T) {
	t.Parallel()
	q := startCardQueue(t, false)
	lander := q.cardLander(t)

	require.ErrorContains(t, q.land(t, lander), askedText)
	assert.Empty(t, q.asked(t))
	require.ErrorContains(t, q.f.run(t, q.workspace, "agents.prompt", q.landPrompt(lander), nil), "only the factory plugin may set cardLand")
	q.askToLand(t, lander)
	tip := git(t, q.repo, "rev-parse", "main")

	q.answers(t, nil, "restarting", 0)
	landed := make(chan error, 1)
	go func() { landed <- q.land(t, lander) }()
	asked := echoedN(t, q.f, "factory.may-land", 1)
	q.answers(t, map[string]any{"ok": true}, "", 0)

	require.NoError(t, <-landed)

	assert.NotEqual(t, tip, git(t, q.repo, "rev-parse", "main"))
	assert.JSONEq(t, `{"card":"fc_0123456789abcdef","session":"`+lander.id+`","into":"main","files":["login.go"],"unread":false}`, string(asked[0]))
}

func TestCardLandingTheFactoryRefuses(t *testing.T) {
	t.Parallel()
	q := startCardQueue(t, true)
	lander := q.cardLander(t)
	q.askToLand(t, lander)
	tip := git(t, q.repo, "rev-parse", "main")
	for _, tt := range []struct {
		name  string
		reply map[string]any
		fail  string
		delay time.Duration
		want  string
	}{
		{"it says no", map[string]any{"ok": false, "text": "the user took it back"}, "", 0, "the user took it back"},
		{"it fails", nil, "down", 0, "Call git_land again in this turn"},
		{"it hangs", map[string]any{"ok": true}, "", time.Minute, "Call git_land again in this turn"},
	} {
		q.answers(t, map[string]any{"ok": true}, "", 0)
		require.Error(t, q.land(t, lander), tt.name)
		require.Len(t, q.queue(t).Entries, 1, tt.name)
		q.answers(t, tt.reply, tt.fail, tt.delay)

		require.ErrorContains(t, q.land(t, lander), tt.want, tt.name)

		assert.Empty(t, q.queue(t).Entries, tt.name)
		assert.Equal(t, tip, git(t, q.repo, "rev-parse", "main"), tt.name)
	}
}

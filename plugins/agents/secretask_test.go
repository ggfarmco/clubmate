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

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/secretsapi"
)

func (f *fixture) secrets(t *testing.T, command string, args, out any) error {
	t.Helper()
	return f.h.PluginCallResult(t, "secrets", "command.run", map[string]any{"id": command, "args": args}, out)
}

func (f *fixture) askSecret(t *testing.T, session, request string, waiting bool) secretsapi.AskReply {
	t.Helper()
	var out secretsapi.AskReply
	require.NoError(t, f.secrets(t, cmdid.AgentsSecretAsk, secretsapi.AskArgs{Session: session, Request: request, Title: "GH_TOKEN", Text: "GH_TOKEN → gh pr list", Waiting: waiting}, &out))
	return out
}

func (f *fixture) secretAnswers(t *testing.T, n int) []secretsapi.Answer {
	t.Helper()
	var out []secretsapi.Answer
	testutil.WaitEvents(t, f.h.Bus, secretsapi.TopicAnswer, func(events []bus.Event) bool {
		out = nil
		for _, ev := range events {
			var a secretsapi.Answer
			require.NoError(t, json.Unmarshal(ev.Payload, &a))
			out = append(out, a)
		}
		return len(out) >= n
	})
	return out
}

func (f *fixture) pickSecret(t *testing.T, workspace, session, option string) {
	t.Helper()
	request := f.waitStatus(t, workspace, session, "waiting").Pending[0]
	f.h.Event(t, workspace, "agents.main", session+"/permission/"+request, "permission", map[string]any{"request": request, "option": option})
}

func TestSecretAskShowsAPermissionCardAndPublishesTheAnswer(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, nil)
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.waitStarted(t, workspace, session)
	require.NoError(t, f.run(t, workspace, "agents.rename", map[string]any{"session": session, "title": "Release notes"}, nil))
	require.NoError(t, f.run(t, workspace, "agents.afk", map[string]any{"session": session, "on": true}, nil))

	assert.Equal(t, secretsapi.AskReply{Opened: true}, f.askSecret(t, session, "ask_1", true))
	assert.Equal(t, secretsapi.AskReply{Opened: true}, f.askSecret(t, session, "ask_1", true))

	rec := f.waitStatus(t, workspace, session, "waiting")
	require.Len(t, rec.Pending, 1)
	card := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "permissionCard")) == 1 })
	node := cardsOf(card, "permissionCard")[0]
	assert.Equal(t, "GH_TOKEN → gh pr list", node.Props["command"])
	raw, err := json.Marshal(node.Props["options"])
	require.NoError(t, err)
	var options []sdui.PermissionOption
	require.NoError(t, json.Unmarshal(raw, &options))
	assert.Equal(t, []sdui.PermissionOption{
		{ID: "allow_once", Label: "Allow once", Kind: "allow_once", Shortcut: "opt+1"},
		{ID: "allow_always", Label: "Allow for this session", Kind: "allow_always", Shortcut: "opt+2", ConfirmTitle: "Allow GH_TOKEN for this session?", ConfirmText: "“Release notes” and the sessions below it use it without asking, until “Release notes” closes."},
		{ID: "reject_once", Label: "Deny", Kind: "reject_once", Shortcut: "opt+3"},
	}, options)
	storecontract.Check(t, "./plugins/agents -run SecretAskShows", "agents-transcript-secret.json", normalize(t, strings.NewReplacer(repo, fixtureWorktree, workspace, fixtureWorkspace), f.rawTranscript(t, workspace, session)))

	f.pickSecret(t, workspace, session, "allow_always")

	want := secretsapi.Answer{Session: session, Request: "ask_1", Answer: secretsapi.AnswerSession, Device: "mac"}
	assert.Equal(t, []secretsapi.Answer{want}, f.secretAnswers(t, 1))
	f.waitStatus(t, workspace, session, "idle")
	f.restartPlugin(t, workspace)
	assert.Equal(t, secretsapi.AskReply{Answer: secretsapi.AnswerSession}, f.askSecret(t, session, "ask_1", true))
}

func (f *fixture) rawTranscript(t *testing.T, workspace, session string) json.RawMessage {
	t.Helper()
	var out json.RawMessage
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &out))
	return out
}

func TestAnAgentCannotAnswerASecretCard(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, nil).Session
	f.waitStarted(t, workspace, kid)
	require.ErrorContains(t, f.runAs(t, workspace, parent, cmdid.AgentsSecretAsk, map[string]any{"session": kid, "request": "r", "title": "t", "text": "x"}, nil), "unknown command")
	f.askSecret(t, kid, "ask_1", true)
	request := f.waitStatus(t, workspace, kid, "waiting").Pending[0]

	err := f.runAs(t, workspace, parent, "agents.permission", map[string]any{"session": kid, "request": request, "option": "allow_once"}, nil)

	require.ErrorContains(t, err, "user")
	assert.Equal(t, []string{request}, f.session(t, workspace, kid).Pending)
}

func TestSecretAskForAnUnattendedSessionNeverShowsACard(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".clubmate", "graphs"), 0o755))
	write(t, filepath.Join(repo, ".clubmate", "graphs", "solo.json"), `{"title":"Solo","nodes":[{"id":"one","role":"One","start":true,"prompt":"done"}]}`)
	f := start(t, nil, testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	workspace := f.workspace(t, repo)
	var scheduled child
	require.NoError(t, f.h.PluginCallResult(t, "cron", "command.run", map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{"cronJob": "cj_1"}}, &scheduled))
	kid := f.newChild(t, workspace, scheduled.Session, nil).Session
	var run struct {
		Nodes []child `json:"nodes"`
	}
	testutil.Eventually(t, func() bool {
		return f.run(t, workspace, "agents.graph-run", map[string]any{"graph": "solo"}, &run) == nil
	}, restartWait)

	for _, tc := range []struct{ session, job string }{{scheduled.Session, "cron:cj_1"}, {kid, "cron:cj_1"}, {run.Nodes[0].Session, "graph:solo"}} {
		assert.Equal(t, secretsapi.AskReply{Unattended: true}, f.askSecret(t, tc.session, "ask_1", true))
		assert.Empty(t, f.session(t, workspace, tc.session).Pending)
		var got secretsapi.Lineage
		require.NoError(t, f.secrets(t, cmdid.AgentsLineage, map[string]string{"session": tc.session}, &got))
		assert.Equal(t, tc.job, got.Job)
		assert.Equal(t, workspace, got.Workspace)
	}
}

func TestStoppedOrWithdrawnSecretCardIsGoneNotDenied(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.waitStarted(t, workspace, session)

	f.askSecret(t, session, "ask_1", true)
	f.waitStatus(t, workspace, session, "waiting")
	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session}, nil))
	f.secretAnswers(t, 1)
	f.waitStatus(t, workspace, session, "idle")
	f.askSecret(t, session, "ask_2", true)
	require.NoError(t, f.secrets(t, cmdid.AgentsSecretAskWithdraw, map[string]string{"session": session, "request": "ask_2"}, nil))

	assert.Equal(t, []secretsapi.Answer{{Session: session, Request: "ask_1", Answer: secretsapi.AnswerGone}, {Session: session, Request: "ask_2", Answer: secretsapi.AnswerGone}}, f.secretAnswers(t, 2))
	assert.Equal(t, secretsapi.AskReply{Answer: secretsapi.AnswerGone}, f.askSecret(t, session, "ask_1", true))
	assert.Empty(t, f.calls(t, "session/prompt"))
}

func TestAnswerWithNoWaitingCallPromptsTheSessionBeforeTheTurnEnds(t *testing.T) {
	t.Parallel()
	turnDone := filepath.Join(t.TempDir(), "turn")
	f := start(t, map[string]any{"prompt": []map[string]any{{"await": turnDone, "match": "one"}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	f.askSecret(t, session, "ask_1", true)
	f.askSecret(t, session, "ask_1", false)
	touch(t, turnDone)
	f.waitCall(t, "prompt_end", func(fakeCall) bool { return true })

	f.pickSecret(t, workspace, session, "allow_once")

	sent := f.waitCall(t, "session/prompt", func(c fakeCall) bool {
		return strings.Contains(promptText(t, c), "[Clubmate secrets]")
	})
	assert.Contains(t, promptText(t, sent), "The user answered the request for GH_TOKEN: allowed once. Run it again if you still need it.")
	testutil.Eventually(t, func() bool { return f.doneTurns(t, session) == 1 }, wait)
	testutil.Never(t, func() bool { return f.doneTurns(t, session) != 1 }, 300*time.Millisecond)
}

func TestADockedSecretCardAnswersInItsOwnSession(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, nil).Session
	f.waitStarted(t, workspace, parent)
	f.waitStarted(t, workspace, kid)
	f.askSecret(t, parent, "ask_p", true)
	f.askSecret(t, kid, "ask_k", true)
	request := f.waitStatus(t, workspace, kid, "waiting").Pending[0]
	require.Equal(t, []string{request}, f.waitStatus(t, workspace, parent, "waiting").Pending, "an entry id is unique only in its session")

	f.h.Event(t, workspace, "agents.main", kid+"/permission/"+request, "permission", map[string]any{"request": request, "option": "reject_once", "session": kid})

	assert.Equal(t, []secretsapi.Answer{{Session: kid, Request: "ask_k", Answer: secretsapi.AnswerDeny, Device: "mac"}}, f.secretAnswers(t, 1))
	assert.Equal(t, []string{request}, f.session(t, workspace, parent).Pending)
}

func TestSessionEnvCarriesTheLandGateAndOnlyTheSecretsPluginGetsIt(t *testing.T) {
	t.Parallel()
	g := startGate(t)
	args := map[string]any{"session": g.lander}

	var env secretsapi.SessionEnv
	require.NoError(t, g.f.secrets(t, cmdid.AgentsSessionEnv, args, &env))

	assert.Equal(t, g.lander, env.Set["CLUBMATE_AGENT_SESSION"])
	assert.Contains(t, env.Set["CLUBMATE_LAND_PROTECT"], "refs/heads/main")
	assert.Equal(t, g.repo, env.Dir)
	assert.Contains(t, env.Drop, "CLUBMATE_SECRETS_CALLER")
	require.ErrorContains(t, g.f.run(t, g.workspace, cmdid.AgentsSessionEnv, args, nil), "secrets plugin")
}

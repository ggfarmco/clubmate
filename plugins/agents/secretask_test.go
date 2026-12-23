package main_test

import (
	"encoding/json"
	"strings"
	"testing"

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

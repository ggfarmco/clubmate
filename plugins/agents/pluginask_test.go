package main_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/agentsapi"
)

func (f *fixture) pluginAsk(t *testing.T, workspace, session, request string) agentsapi.PluginAskReply {
	t.Helper()
	args := agentsapi.PluginAskArgs{
		Session: session, Request: request, Kind: "new", Title: "Create the board “Release”?",
		Text:    "Release\nRepository: shop\nBase: main\nSteps: Analyst, Developer, QA\nRoles: Analyst, Developer, QA",
		Caption: "It starts as a draft.",
		Options: []agentsapi.AskOption{{ID: "create", Label: "Create the board", Kind: agentsapi.AskAllow}, {ID: "no", Label: "Don't create", Kind: agentsapi.AskReject}},
	}
	var out agentsapi.PluginAskReply
	require.NoError(t, f.h.PluginCallResult(t, "factory", "command.run", map[string]any{"id": cmdid.AgentsPluginAsk, "workspaceId": workspace, "args": args}, &out))
	return out
}

func (f *fixture) answerAsk(t *testing.T, plugin, workspace, session, option string) error {
	t.Helper()
	rec := f.waitRecord(t, workspace, session, "an open card", func(r record) bool { return len(r.Pending) == 1 && r.NeedsYou })
	args := map[string]any{"session": session, "request": rec.Pending[0], "option": option}
	return f.h.PluginCallResult(t, plugin, "command.run", map[string]any{"id": cmdid.AgentsPermission, "workspaceId": workspace, "args": args}, nil)
}

func TestOnlyTheUserAnswersAPluginAsk(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, nil)
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.waitStarted(t, workspace, session)
	f.prompt(t, workspace, session, "hi")
	f.waitStatus(t, workspace, session, "done")

	assert.Equal(t, agentsapi.AskWaiting, f.pluginAsk(t, workspace, session, "ba_1").State)
	storecontract.Check(t, "./plugins/agents -run PluginAsk", "agents-transcript-plugin-ask.json", normalize(t, strings.NewReplacer(repo, fixtureWorktree, workspace, fixtureWorkspace), f.rawTranscript(t, workspace, session)))

	request := f.session(t, workspace, session).Pending[0]
	yes := map[string]any{"session": session, "request": request, "option": "create"}
	parent := f.newSession(t, workspace)
	assert.ErrorContains(t, f.runAs(t, workspace, parent, cmdid.AgentsPermission, yes, nil), "only the user answers")
	assert.ErrorContains(t, f.run(t, workspace, cmdid.AgentsPermission, yes, nil), "only the user answers")
	assert.ErrorContains(t, f.answerAsk(t, "voice", workspace, session, "no"), "only the user answers")

	f.restartPlugin(t, workspace)
	assert.Equal(t, agentsapi.AskWaiting, f.pluginAsk(t, workspace, session, "ba_1").State)
	require.NoError(t, f.answerAsk(t, "remote", workspace, session, "create"))
	f.restartPlugin(t, workspace)
	assert.Equal(t, agentsapi.PluginAskReply{State: agentsapi.AskAnswered, Answer: "create", Session: session, Agent: "claude"}, f.pluginAsk(t, workspace, session, "ba_1"))
}

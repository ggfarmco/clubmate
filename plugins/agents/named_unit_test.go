package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
)

func TestASessionOfAnotherWorkspaceIsAsOneThatIsNotThere(t *testing.T) {
	const theirs, missing = "agt_00000000000000aa", "agt_00000000000000ab"
	r := &registry{sessions: map[string]*session{theirs: {rec: record{ID: theirs, Workspace: "wsp_b"}}}}
	for _, id := range []string{theirs, missing} {
		args, err := json.Marshal(map[string]string{"session": id})
		require.NoError(t, err)
		err = r.refuseForeign("wsp_a", namedByCommand(pluginsdk.CommandRun{By: testutil.Owner, ID: "agents.prompt", Args: args}))
		require.EqualError(t, err, (&registry{}).refuseForeign("wsp_a", []string{id}).Error())
	}

	loaded := make(chan struct{})
	close(loaded)
	door := admission{registry: r, loaded: loaded}
	node := pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: "wsp_a", NodeID: "ask:" + theirs + "/per_1"}
	require.Error(t, door.admit(t.Context(), node))
	node.WorkspaceID = "wsp_b"
	require.NoError(t, door.admit(t.Context(), node))
}

// A person without the team key cannot be let in yet, so no running app shows this path.
func TestAPromptKeepsItsAuthorAndWaitsWhenTheyMayNotStartAgents(t *testing.T) {
	guest := pluginsdk.WithSubject(t.Context(), contract.Subject{Kind: contract.KindApp, Person: "prs_1"})
	owner := pluginsdk.WithSubject(t.Context(), contract.Subject{Kind: contract.KindApp, Person: contract.PersonOwner})
	signed := func(ctx context.Context, args promptArgs) promptArgs {
		require.NoError(t, args.sign(ctx))
		return args
	}
	require.ErrorContains(t, (&promptArgs{Text: "go"}).sign(guest), contract.TeamKeyRefusal(doingMessage))

	s := &session{loaded: true}
	s.queue = []queuedPrompt{
		{ID: "lost", Text: "written before the key went away", By: "prs_1"},
		{ID: "old", Text: "from before the field"},
	}
	s.queue = append(s.queue,
		s.queuedLocked(signed(owner, promptArgs{ID: "mine", Text: "from the owner"})),
		s.queuedLocked(signed(guest, promptArgs{ID: "answer", Text: "yes", Keyless: true})))
	raw, err := json.Marshal(storedQueue(s.queue))
	require.NoError(t, err)
	var stored []queuedPrompt
	require.NoError(t, json.Unmarshal(raw, &stored))
	s.restoreQueue(stored)

	var held bool
	s.queue, held = s.rec.holdUnkeyed(s.queue)
	require.True(t, held)
	require.Equal(t, "lost", s.rec.Unsure[0].ID)
	next, ok := s.dequeueLocked()
	require.True(t, ok)
	require.Equal(t, "from before the field\n\nfrom the owner", next.Text)
	require.Empty(t, next.By)
	require.Len(t, s.queue, 1)
	require.Equal(t, "prs_1", s.queue[0].By)
}

// Several doors lead to these writes, and an action of the decision page needs less than what it writes.
func TestAnAnswerNeedsTheRightOfItsDeed(t *testing.T) {
	const land, admin = contract.RightLand, contract.RightAdmin
	as := func(person string, rights ...string) context.Context {
		return pluginsdk.WithSubject(t.Context(), contract.Subject{Kind: contract.KindApp, Person: person, Rights: rights})
	}
	guest := as("prs_1", contract.RightAgentPrompt)
	a := &app{registry: newRegistry()}

	require.ErrorIs(t, a.answerConnect(guest, "w", connectAnswerArgs{Request: "gone"}), errConnectRight)
	require.ErrorIs(t, a.answerConnect(as("prs_1", admin), "w", connectAnswerArgs{Request: "gone"}), errConnectStale)
	_, err := a.answerLand(guest, "w", landAnswerArgs{Request: "gone", Action: landActionMerge})
	require.ErrorIs(t, err, errLandRight)
	_, err = a.answerLand(as("prs_1", land), "w", landAnswerArgs{Request: "gone", Action: landActionMerge})
	require.ErrorIs(t, err, errLandStale)

	ask := func(secret *secretAsk) *session {
		s := &session{loaded: true, index: map[string]int{key(entryPermission, "p"): 0}}
		s.entries = []*entry{{Options: []harness.PermissionOption{{OptionID: secretDeny}}}}
		s.perms = map[string]*pendingPermission{"p": {secret: secret, reply: make(chan harness.PermissionOutcome, 1)}}
		return s
	}
	secret := ask(&secretAsk{request: "ask_1"})
	require.ErrorIs(t, secret.answer(as("prs_1", land, admin), "p", secretDeny, deviceMac), errSecretOwner)
	require.Contains(t, secret.perms, "p")
	require.NoError(t, secret.answer(as(contract.PersonOwner), "p", secretDeny, deviceMac))
	require.NoError(t, ask(nil).answer(guest, "p", secretDeny, deviceMac))
	require.ErrorIs(t, a.setMode(guest, "w", modeArgs{Session: "gone"}), errModeRight)

	board := ask(nil)
	board.rec.PluginAsks = []pluginAsk{{Entry: "p", Request: "ba_1", Plugin: "factory", Kind: "board-on"}}
	_, _, err = board.answerPluginAsk(as("prs_1", land, admin), "p", secretDeny)
	require.ErrorIs(t, err, errAskOwner)
	require.True(t, board.rec.askWaits())
}

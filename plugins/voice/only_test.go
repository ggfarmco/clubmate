package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func (f *convFixture) only(t *testing.T, on bool) {
	t.Helper()
	f.v.applied = &appliedSettings{enabled: true, model: defaultModel}
	_, err := f.v.setSettings(t.Context(), settingsArgs{DictationOnly: &on}, false)
	require.NoError(t, err)
}

func (f *convFixture) ask(t *testing.T) string {
	t.Helper()
	res, err := f.v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "mac", Section: "agents"}})
	require.NoError(t, err)
	return res.Utterance
}

func (f *convFixture) heard(t *testing.T, uid string) {
	t.Helper()
	_, err := f.v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: make([]byte, minAudioBytes)})
	require.NoError(t, err)
	_, err = f.v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
	require.NoError(t, err)
}

func (h *fakeHost) ran(id string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, r := range h.runs {
		if r.ID == id {
			n++
		}
	}
	return n
}

func TestDictationOnlyRefusesTheAssistantAndDropsAnActionThatWaitsForYes(t *testing.T) {
	f := newConv(t, nil)
	f.h.methods["command.list"] = func(any) (any, error) { return testCommands, nil }
	f.h.commands["git.worktree-remove"] = func(json.RawMessage) (any, error) { return nil, nil }
	f.h.commands["agents.cancel"] = func(json.RawMessage) (any, error) { return nil, nil }
	f.on(t)
	uid := f.ask(t)
	f.heard(t, uid)
	f.h.clock.fire(sendDelay)
	require.Equal(t, phaseThinking, phaseOf(t, f.v, uid))
	done := make(chan error, 1)
	go func() {
		_, err := f.v.run(context.Background(), pluginsdk.CommandRun{WorkspaceID: testWorkspace, Agent: true, Caller: voiceSession}, runArgs{Utterance: uid, Command: "git.worktree-remove", Summary: "Remove"})
		done <- err
	}()
	testutil.Eventually(t, func() bool { return phaseOf(t, f.v, uid) == phaseConfirm }, 5*time.Second)

	f.only(t, true)

	require.ErrorIs(t, <-done, errUtteranceOver)
	assert.Zero(t, f.h.ran("git.worktree-remove"))
	assert.Equal(t, phaseCancelled, phaseOf(t, f.v, uid))
	assert.Equal(t, convOff, f.phase())
	f.h.mu.Lock()
	said := f.h.convSaid.Workspace
	f.h.mu.Unlock()
	assert.Equal(t, testWorkspace, said, "a phone in a call reads only the events of its workspace")
	testutil.Eventually(t, func() bool { return f.h.ran("agents.cancel") == 1 }, 5*time.Second)
	_, err := f.v.start(t.Context(), testWorkspace, startArgs{})
	require.ErrorIs(t, err, errDictationOnly)
	_, err = f.v.setConversation(t.Context(), conversationSetArgs{Workspace: testWorkspace, Session: turnSessionID, On: true}, false)
	require.ErrorIs(t, err, errDictationOnly)
}

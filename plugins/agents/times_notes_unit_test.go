package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/turntimes"
)

func notedLines(t *testing.T, path, kind string) []envelope {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var out []envelope
	for line := range strings.Lines(string(raw)) {
		var e envelope
		require.NoError(t, json.Unmarshal([]byte(line), &e))
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func TestCallRanIsCheckedBeforeItIsWritten(t *testing.T) {
	t.Parallel()
	a := searchApp(t, record{ID: "agt_1", Agent: agentClaude})
	from := time.Now().Add(-2 * time.Minute)
	raw := timesLines(t, "agt_1", 0, from, 1)
	require.NoError(t, os.WriteFile(logPath(a.stateDir, "agt_1"), []byte(raw), 0o600))
	ran := func(caller, call string, ms *int64) error {
		_, err := a.callRanCommand(t.Context(), pluginsdk.CommandRun{Caller: caller}, callRanArgs{Call: call, MS: ms})
		return err
	}

	require.ErrorIs(t, ran("", "c1", new(int64(5))), errRanCaller)
	require.ErrorIs(t, ran("agt_1", "other", new(int64(5))), errRanCall)
	require.ErrorIs(t, ran("agt_1", "c1", nil), errRanTime)
	require.ErrorIs(t, ran("agt_1", "c1", new(int64(-1))), errRanTime)
	require.ErrorIs(t, ran("agt_1", "c1", new(int64(3_600_000))), errRanTime)
	require.NoError(t, ran("agt_1", "c1", new(int64(2_500))))
	require.ErrorIs(t, ran("agt_1", "c1", new(int64(2_500))), errRanCall)

	lines := notedLines(t, logPath(a.stateDir, "agt_1"), turntimes.KindCallRan)
	require.Len(t, lines, 1)
	assert.JSONEq(t, `{"call":"c1","ms":2500}`, string(lines[0].Payload))
}

func TestTimeNotesDoNotChangeTheChat(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-2 * time.Minute).UTC()
	a := searchApp(t, record{ID: "plain", Title: "chat", Workspace: "w", Agent: agentClaude, UpdatedAt: at}, record{ID: "noted", Title: "chat", Workspace: "w", Agent: agentClaude, UpdatedAt: at})
	lines := strings.SplitAfter(timesLines(t, "s", 0, at, 1), "\n")
	appendLog(t, a, "plain", lines...)
	appendLog(t, a, "noted", lines[:3]...)
	s := a.sessions["noted"]
	require.NoError(t, s.callRan(callRanArgs{Call: "c1", MS: new(int64(2_000))}, time.Now()))
	s.noteWait("c1", turntimes.WaitSlot, at, at.Add(time.Minute))
	s.noteWait("c1", turntimes.WaitSlot, at, at.Add(500*time.Millisecond))
	require.Len(t, notedLines(t, logPath(a.stateDir, "noted"), turntimes.KindCallWait), 1, "a wait under a second is not noted")
	assert.Equal(t, at, s.snapshot().UpdatedAt)
	appendLog(t, a, "noted", lines[3:]...)

	chat := func(id string) string {
		s := newSession(a.sessions[id].rec, newEventLog(logPath(a.stateDir, id)), false, func(string, bool) {})
		defer s.lockLoaded()()
		raw, err := json.Marshal(s.entries)
		require.NoError(t, err)
		return string(raw)
	}
	assert.Equal(t, chat("plain"), chat("noted"))
	found := a.search("w", "go")
	require.Len(t, found, 2)
	require.NotEmpty(t, found[0].Hits)
	assert.Equal(t, found[0].Hits, found[1].Hits)
	assert.Empty(t, a.search("w", turntimes.WaitSlot))
}

func TestASlotWaitGoesToTheLogOfASessionThatIsNotLoaded(t *testing.T) {
	t.Parallel()
	a, _, repo := renderApp(t)
	a.quit, a.goneWorkspaces = make(chan struct{}), map[string]bool{"w": true}
	a.loadSlots(t.Context())
	a.addSession(record{ID: "agt_1", Workspace: "w", Worktree: repo, Agent: agentClaude, Status: statusIdle}, false, nil)
	path := logPath(a.stateDir, "agt_1")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	to := time.Now().UTC()
	from := to.Add(-time.Minute)
	appendLog(t, a, "agt_1", timesLines(t, "agt_1", 0, from, 1))

	a.noteSlotWait("agt_1", "c1", from, to)
	a.noteSlotWait("gone", "c1", from, to)

	lines := notedLines(t, path, turntimes.KindCallWait)
	require.Len(t, lines, 1)
	assert.Greater(t, lines[0].Seq, int64(4), "the line follows the last one of the log")
	var got turntimes.CallWait
	require.NoError(t, json.Unmarshal(lines[0].Payload, &got))
	assert.Equal(t, turntimes.CallWait{Call: "c1", For: turntimes.WaitSlot, From: from, To: to}, got)
}

func TestSlotsDirTellsTheTimeOfACallOnlyWhileSlotsAreOn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	events := func(slot *hookCommand) int {
		require.NoError(t, writeSlotHook(dir, slot))
		raw, err := os.ReadFile(filepath.Join(dir, toolHookHooks))
		require.NoError(t, err)
		var f hooksFile
		require.NoError(t, json.Unmarshal(raw, &f))
		return len(f.Hooks)
	}
	slot := slotHookEntry("clubmate", time.Minute)
	assert.Equal(t, 3, events(&slot))
	assert.Equal(t, 0, events(nil))
}

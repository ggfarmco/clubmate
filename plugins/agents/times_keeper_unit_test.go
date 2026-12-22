package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/eventlog"
	"clubmate/plugins/agents/internal/turntimes"
)

type timesRig struct {
	a    *app
	k    *timesKeeper
	repo string
}

func newTimesRig(t *testing.T) *timesRig {
	t.Helper()
	a, _, repo := renderApp(t)
	a.quit = make(chan struct{})
	r := &timesRig{a: a, repo: repo}
	r.k = r.open(t)
	return r
}

func (r *timesRig) open(t *testing.T) *timesKeeper {
	t.Helper()
	k := newTimesKeeper(r.a)
	k.after = 0
	r.a.times = k
	require.NoError(t, k.open())
	return k
}

func (r *timesRig) session(id, imported string) *session {
	now := time.Now().UTC()
	return r.a.addSession(record{ID: id, Workspace: "w", Worktree: r.repo, Agent: agentClaude, Status: statusIdle, CreatedAt: now, UpdatedAt: now, lineage: lineage{ImportedFrom: imported}}, true, nil)
}

func (r *timesRig) drain() {
	for r.k.step() {
		r.k.oldAt = time.Time{}
	}
}

func (r *timesRig) rows(t *testing.T, session string) []turntimes.Row {
	t.Helper()
	first := r.k.store.SessionFirst(session)
	if first.IsZero() {
		return nil
	}
	rows, err := r.k.store.Load(first, session)
	require.NoError(t, err)
	return rows
}

func timesLines(t *testing.T, session string, seq int64, from time.Time, turns ...int) string {
	t.Helper()
	var b strings.Builder
	for _, turn := range turns {
		add := func(sec int, kind string, payload any) {
			seq++
			raw, err := json.Marshal(payload)
			require.NoError(t, err)
			line, err := json.Marshal(envelope{Workspace: "w", Session: session, Turn: turn, Seq: seq, Actor: "agent:" + agentClaude, TS: from.Add(time.Duration(turn*60+sec) * time.Second), Kind: kind, Payload: raw})
			require.NoError(t, err)
			b.Write(append(line, '\n'))
		}
		id := "c" + strconv.Itoa(turn)
		add(0, kindPrompt, map[string]any{"prompt": []map[string]any{{"type": "text", "text": "go"}}})
		add(1, kindUpdate, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "status": "pending", "_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Read"}}})
		add(4, kindUpdate, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
		add(10, kindTurnEnd, map[string]any{"stopReason": "end_turn"})
	}
	return b.String()
}

func (r *timesRig) writeLog(t *testing.T, session, text string) {
	t.Helper()
	path := logPath(r.a.stateDir, session)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
}

func timesSize(t *testing.T, dir string) int64 {
	t.Helper()
	days, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	require.NoError(t, err)
	var size int64
	for _, d := range days {
		info, err := os.Stat(d)
		require.NoError(t, err)
		size += info.Size()
	}
	return size
}

func TestSecondPassOverTheLogsAddsNothing(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	r.session("agt_1", "")
	r.session("agt_copy", "agt_1")
	from := time.Now().Add(-time.Hour)
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, from, 1, 2))
	r.writeLog(t, "agt_copy", timesLines(t, "agt_copy", 0, from, 1, 2))
	r.k = r.open(t)
	r.drain()

	rows := r.rows(t, "agt_1")
	require.Len(t, rows, 2)
	assert.Equal(t, int64(3_000), rows[0].Parts.Tools)
	assert.Empty(t, r.rows(t, "agt_copy"), "an imported session repeats the turns of its source")

	size := timesSize(t, r.k.dir)
	r.k = r.open(t)
	assert.Empty(t, r.k.old)
	r.k.ended("agt_1")
	r.drain()
	assert.Equal(t, size, timesSize(t, r.k.dir))
}

func TestReplacedLogIsReadFromTheStart(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	r.session("agt_1", "")
	from := time.Now().Add(-time.Hour)
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, from, 1, 2, 3))
	r.k = r.open(t)
	r.drain()

	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, from, 1)+timesLines(t, "agt_1", 12, from, 4))
	r.k = r.open(t)
	r.drain()

	turns := map[int]int{}
	for _, row := range r.rows(t, "agt_1") {
		turns[row.Turn]++
	}
	assert.Equal(t, map[int]int{1: 1, 2: 1, 3: 1, 4: 1}, turns)
}

func TestUnreadableLogIsTriedAgain(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	r.session("agt_1", "")
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, time.Now().Add(-time.Hour), 1))
	path := logPath(r.a.stateDir, "agt_1")
	require.NoError(t, os.Chmod(path, 0))
	r.k = r.open(t)
	r.drain()
	assert.Empty(t, r.rows(t, "agt_1"))

	require.NoError(t, os.Chmod(path, 0o600))
	r.k.ended("agt_1")
	r.drain()
	assert.Len(t, r.rows(t, "agt_1"), 1)
}

func TestLogDeletedBeforeItWasReadKeepsItsTimes(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	s := r.session("agt_1", "")
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, time.Now().Add(-time.Hour), 1))
	lone := r.k.todoPath("agt_gone", timesInfoExt)
	require.NoError(t, os.WriteFile(lone, []byte(`{}`), 0o600))

	require.NoError(t, r.a.deleteSession(t.Context(), s, false))
	assert.NoFileExists(t, logPath(r.a.stateDir, "agt_1"))
	r.k = r.open(t)
	assert.NoFileExists(t, lone)
	r.drain()

	assert.Len(t, r.rows(t, "agt_1"), 1)
	left, err := os.ReadDir(filepath.Join(r.k.dir, timesTodoName))
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestOldLogOfADeletedSessionIsTriedAgain(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	s := r.session("agt_1", "")
	from := time.Now().Add(-72 * time.Hour)
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, from, 1))
	require.NoError(t, r.a.deleteSession(t.Context(), s, false))
	kept := r.k.todoPath("agt_1", eventlog.Ext)
	require.NoError(t, os.Chtimes(kept, from, from))
	require.NoError(t, os.Chmod(kept, 0))
	r.drain()
	require.FileExists(t, kept)

	require.NoError(t, os.Chmod(kept, 0o600))
	r.k.todoAt = time.Time{}
	r.drain()

	assert.Len(t, r.rows(t, "agt_1"), 1)
}

func TestNewTurnReachesAPageThatIsOpen(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	s := r.session("agt_1", "")
	from := time.Now().Add(-3 * time.Minute)
	whole := timesLines(t, "agt_1", 0, from, 1, 2)
	lines := strings.SplitAfter(whole, "\n")
	r.writeLog(t, "agt_1", strings.Join(lines[:4], ""))
	key := reportKey{Workspace: "w", Session: "agt_1"}
	r.k.shown = func(reportKey) bool { return true }
	r.k.report(key)
	r.drain()

	r.writeLog(t, "agt_1", strings.Join(lines[:6], ""))
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()
	r.k.report(key)
	r.k.stepStale(time.Now().Add(timesLive))
	r.k.stepStale(time.Now().Add(timesLive))

	rep, _ := r.k.report(key)
	assert.True(t, rep.Live())
}

func TestTurnThatStillRunsIsShownAndNotStored(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	s := r.session("agt_1", "")
	s.running = true
	from := time.Now().Add(-90 * time.Second)
	whole := timesLines(t, "agt_1", 0, from, 1)
	lines := strings.SplitAfter(whole, "\n")
	r.writeLog(t, "agt_1", strings.Join(lines[:3], ""))
	key := reportKey{Workspace: "w", Session: "agt_1"}
	_, ready := r.k.report(key)
	assert.False(t, ready)
	r.drain()

	rep, ready := r.k.report(key)
	require.True(t, ready)
	assert.True(t, rep.Live())
	assert.Empty(t, r.rows(t, "agt_1"))

	r.writeLog(t, "agt_1", whole)
	s.mu.Lock()
	s.running = false
	s.mu.Unlock()
	r.k.ended("agt_1")
	r.k.stepDue(time.Now())
	require.Len(t, r.rows(t, "agt_1"), 1)
	r.k.stepStale(time.Now().Add(timesPace))
	rep, _ = r.k.report(key)
	assert.False(t, rep.Live(), "the end of the turn reaches the page with no new request")
}

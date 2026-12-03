package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func TestOutcomeFixersSkipSessionsClosedBeforeTheBuilder(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry()}
	dir, logs := t.TempDir(), t.TempDir()
	add := func(rec record) {
		rec.Worktree = dir
		a.sessions[rec.ID] = newSession(rec, newEventLog(filepath.Join(logs, rec.ID+".jsonl")), true, func(string, bool) {})
	}
	at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	add(record{ID: "earlier", Status: statusClosed, CreatedAt: at, UpdatedAt: at.Add(time.Hour)})
	add(record{ID: "builder", Status: statusDone, CreatedAt: at.Add(2 * time.Hour)})
	add(record{ID: "fixer", ParentSession: "builder", Status: statusClosed, CreatedAt: at.Add(3 * time.Hour), UpdatedAt: at.Add(4 * time.Hour)})

	builder, fixers := a.builderOf(landGateArgs{Session: "lander", Worktree: dir})

	require.NotNil(t, builder)
	assert.Equal(t, "builder", builder.snapshot().ID)
	require.Len(t, fixers, 1)
	assert.Equal(t, "fixer", fixers[0].snapshot().ID)
}

func TestOutcomeJournalIsPrivate(t *testing.T) {
	t.Parallel()
	a := &app{stateDir: t.TempDir()}
	at := time.Now().UTC()

	require.NoError(t, a.appendOutcome(outcomeEntry{Type: outcomeVerdict, At: at, Verdict: &gateVerdict{}}))

	dir, err := os.Stat(a.outcomesDir())
	require.NoError(t, err)
	file, err := os.Stat(filepath.Join(a.outcomesDir(), at.Format(outcomesMonth)+".jsonl"))
	require.NoError(t, err)
	assert.Equal(t, []os.FileMode{0o700, 0o600}, []os.FileMode{dir.Mode().Perm(), file.Mode().Perm()})
}

func TestOutcomeReadGoesPastAnOverlongLine(t *testing.T) {
	t.Parallel()
	a := &app{stateDir: t.TempDir()}
	require.NoError(t, os.MkdirAll(a.outcomesDir(), 0o700))
	long := append(bytes.Repeat([]byte("x"), 5<<20), '\n')
	entry := []byte(`{"type":"session","at":"2026-11-19T12:00:00Z","session":{"session":"s"}}` + "\n")
	require.NoError(t, os.WriteFile(filepath.Join(a.outcomesDir(), "2026-11.jsonl"), append(long, entry...), 0o600))

	got := a.readOutcomes()

	require.Len(t, got, 1)
	assert.Equal(t, "s", got[0].Session.Session)
}

func TestOutcomeSessionIsJournaledAgainAfterAFailedWrite(t *testing.T) {
	t.Parallel()
	a := &app{stateDir: t.TempDir()}
	s := newSession(record{ID: "s", Workspace: "w"}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	require.NoError(t, os.WriteFile(a.outcomesDir(), nil, 0o600))
	a.journalSession(s)
	require.NoError(t, os.Remove(a.outcomesDir()))

	a.journalSession(s)

	got := a.readOutcomes()
	require.Len(t, got, 1)
	assert.Equal(t, "s", got[0].Session.Session)
}

func TestOutcomesTakeAClosedSessionFromTheJournalWithoutReadingItsLog(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry(), stateDir: t.TempDir()}
	at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	logPath := filepath.Join(t.TempDir(), "kid.jsonl")
	require.NoError(t, os.WriteFile(logPath, []byte("not json\n"), 0o600))
	kid := newSession(record{ID: "kid", Workspace: "w", ParentSession: "parent", Status: statusClosed, CreatedAt: at}, newEventLog(logPath), false, func(string, bool) {})
	a.sessions["kid"] = kid
	a.appendOutcome(outcomeEntry{Type: outcomeSession, At: at, Session: &sessionOutcome{Session: "kid", Workspace: "w", Parent: "parent", CreatedAt: at, Cost: 2.5, Closed: true}})

	got, err := a.outcomesCommand(t.Context(), pluginsdk.CommandRun{}, outcomesArgs{})

	require.NoError(t, err)
	rows := got.(outcomesResult).Outcomes
	require.Len(t, rows, 1)
	assert.InDelta(t, 2.5, rows[0].Cost, 1e-9)
	assert.False(t, kid.loaded)
}

func TestOutcomesListOnlyTheWorkspaceOnlyWorkspaceNames(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry(), stateDir: t.TempDir()}
	at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	for _, ws := range []string{"w", "x"} {
		require.NoError(t, a.appendOutcome(outcomeEntry{Type: outcomeSession, At: at, Workspace: ws, Session: &sessionOutcome{Session: "kid-" + ws, Workspace: ws, Parent: "parent", CreatedAt: at, Closed: true}}))
	}

	got, err := withArgs((*app).outcomesCommand)(a, t.Context(), pluginsdk.CommandRun{Args: json.RawMessage(`{"onlyWorkspace":"x"}`)})

	require.NoError(t, err)
	rows := got.(outcomesResult).Outcomes
	require.Len(t, rows, 1)
	assert.Equal(t, "kid-x", rows[0].Session)
}

func usageParams(amount float64) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"sessionId":"a","update":{"sessionUpdate":"usage_update","used":10,"size":100,"cost":{"amount":%g,"currency":"USD"}}}`, amount))
}

func TestOutcomeOfAnIdleSessionLeavesItsLogUnloaded(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	s := newSession(record{ID: "s", Workspace: "w", Status: statusClosed}, newEventLog(path), true, func(string, bool) {})
	s.update(usageParams(1.5))
	s.update(json.RawMessage(`{"update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Read","status":"completed"}}`))
	s.mu.Lock()
	s.unloadLocked()
	s.mu.Unlock()

	got := s.outcome()

	assert.InDelta(t, 1.5, got.Cost, 1e-9)
	assert.Equal(t, 1, got.ToolCalls)
	assert.False(t, s.loaded)
}

func TestOutcomeOfAClosedSessionIsJournaledAgainWhenALateCostArrives(t *testing.T) {
	t.Parallel()
	a := &app{stateDir: t.TempDir()}
	s := newSession(record{ID: "s", Workspace: "w", Status: statusClosed}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	s.costed = func() { a.journalSession(s) }
	a.journalSession(s)

	s.update(usageParams(2))

	testutil.Eventually(t, func() bool { return a.journal().sessions["s"].Cost == 2 }, 10*time.Second)
}

func TestOutcomeTreesSumAParentsChildrenAndCountAReviewerOnceAndOnlyLandingsIntoMain(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry(), stateDir: t.TempDir()}
	at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	add := func(id string, rec record, cost float64) {
		rec.ID, rec.Workspace, rec.Status, rec.CreatedAt = id, "w", statusClosed, at
		a.sessions[id] = newSession(rec, newEventLog(filepath.Join(t.TempDir(), id+".jsonl")), false, func(string, bool) {})
		require.NoError(t, a.appendOutcome(outcomeEntry{Type: outcomeSession, At: at, Workspace: "w", Session: &sessionOutcome{Session: id, Workspace: "w", Title: id, Parent: rec.ParentSession, Root: rec.Root, GateFor: rec.GateFor, CreatedAt: at, Cost: cost, ToolCalls: 3, Closed: true}}))
	}
	add("parent", record{}, 1)
	add("c1", record{lineage: lineage{ParentSession: "parent", Root: "parent"}}, 2)
	add("c2", record{lineage: lineage{ParentSession: "parent", Root: "parent"}}, 4)
	add("gate", record{lineage: lineage{ParentSession: "parent", Root: "parent"}, GateFor: &gateFor{Lander: "parent", Into: "main", Source: "c1"}}, 0.5)
	land := func(builder, into string) {
		require.NoError(t, a.appendOutcome(outcomeEntry{Type: outcomeLanding, At: at.Add(time.Hour), Workspace: "w", Landing: &landingOutcome{Lander: "parent", Builder: builder, Into: into, Source: builder, Squash: builder, Costs: map[string]float64{builder: 1, "gate": 0.5}}}))
	}
	land("c1", "main")
	land("c2", "c1-branch")

	got, err := a.outcomesCommand(t.Context(), pluginsdk.CommandRun{}, outcomesArgs{})

	require.NoError(t, err)
	assert.Equal(t, []treeRow{{Root: "parent", Title: "parent", Sessions: 3, Children: 2, Cost: 7.5, Landings: 2, MainLandings: 1, CostPerMainLanding: 7.5, ToolCalls: 9}}, got.(outcomesResult).Trees)
}

func TestOutcomeArmsShareRepairsOnlyAmongLandingsOldEnoughToBeRepaired(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	row := func(landedAt time.Time, repairs []string, weight float64) outcomeRow {
		return outcomeRow{sessionOutcome: sessionOutcome{Kind: "fix", Size: "S", Arm: "opus", ArmBy: armByAuto}, Landing: &landingRow{At: landedAt, Repairs: repairs, RepairWeight: weight}}
	}
	rows := []outcomeRow{
		row(now.Add(-repairWindow), []string{"f1"}, 0.5),
		row(now.Add(-repairWindow-time.Hour), nil, 0),
		row(now.Add(-time.Hour), []string{"f2"}, 1),
	}

	got := summarizeArms(rows, now)

	require.Len(t, got, 1)
	assert.Equal(t, []any{3, 2, 0.5, 0.25}, []any{got[0].Landed, got[0].Matured, got[0].RepairedShare, got[0].MeanRepairWeight})
}

func TestOutcomeTreesSkipALandingWhoseOwnerIsNotListed(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	in := treeInput{
		journal:    outcomeJournal{landings: []outcomeEntry{{Type: outcomeLanding, At: at, Workspace: "w", Landing: &landingOutcome{Lander: "night", Into: "main", Squash: "s"}}}},
		recs:       map[string]record{"day": {ID: "day", Workspace: "w", CreatedAt: at}},
		match:      func(string, time.Time) bool { return true },
		factsOf:    func(string) (sessionOutcome, bool) { return sessionOutcome{}, false },
		costOf:     func(string) float64 { return 0 },
		landingRow: func(outcomeEntry) landingRow { return landingRow{} },
	}

	assert.Empty(t, buildTrees(t.Context(), in))
}

func TestOutcomesRefusesTheOldWorkspaceArg(t *testing.T) {
	t.Parallel()
	var args outcomesArgs
	require.NoError(t, decode(json.RawMessage(`{"workspace":"w"}`), &args))

	_, err := (&app{}).outcomesCommand(t.Context(), pluginsdk.CommandRun{}, args)

	assert.ErrorIs(t, err, errOutcomesWorkspaceArg)
}

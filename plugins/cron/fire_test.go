package main

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

type memStore struct {
	mu   sync.Mutex
	jobs map[string]bool
}

func (m *memStore) Save(_ context.Context, j *Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs[j.ID] = true
	return nil
}

func (m *memStore) Remove(_ context.Context, j *Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.jobs, j.ID)
	return nil
}

func (m *memStore) has(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.jobs[id]
}

func testApp(now *time.Time, run func(context.Context, automation.CommandRequest) (json.RawMessage, error), jobs ...*Job) (*app, *memStore) {
	a := newApp()
	st := &memStore{jobs: map[string]bool{}}
	a.store = st
	a.now = func() time.Time { return *now }
	a.runCommand = run
	a.render = func(context.Context, string) error { return nil }
	a.registry.Notify = func(context.Context, contract.Notification) error { return nil }
	for _, j := range jobs {
		a.jobs[j.ID] = j
		st.jobs[j.ID] = true
	}
	return a, st
}

func blockingRun(calls *atomic.Int32, started, release chan struct{}) func(context.Context, automation.CommandRequest) (json.RawMessage, error) {
	return func(context.Context, automation.CommandRequest) (json.RawMessage, error) {
		calls.Add(1)
		started <- struct{}{}
		<-release
		return json.RawMessage(`{}`), nil
	}
}

func TestInFlightJobIsSkipped(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	first := now
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	a, _ := testApp(&now, blockingRun(&calls, started, release),
		&Job{Item: automation.Item{ID: "cj_1", Command: "notify.post", Enabled: true}, Schedule: Schedule{Every: "1m"}, Missed: "skip", NextRun: now})

	a.tick(t.Context())
	<-started
	now = now.Add(time.Minute)
	a.tick(t.Context())
	close(release)
	a.runs.Wait()

	j := a.jobs["cj_1"]
	require.Len(t, j.History, 2)
	assert.Equal(t, Run{At: now, Status: "skipped", Reason: "previous run still running"}, j.History[0])
	assert.Equal(t, Run{At: first, Status: "ok", Result: "{}"}, j.History[1])
	assert.Equal(t, int32(1), calls.Load())
	assert.True(t, j.NextRun.Equal(now.Add(time.Minute)), j.NextRun)
}

func TestStartedOneShotLeavesStore(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	a, st := testApp(&now, blockingRun(&calls, started, release),
		&Job{Item: automation.Item{ID: "cj_1", Command: "notify.post", Enabled: true}, Schedule: Schedule{At: now}, Missed: "once", NextRun: now})

	a.tick(t.Context())
	<-started
	assert.False(t, st.has("cj_1"))
	close(release)
	a.runs.Wait()

	assert.NotContains(t, a.jobs, "cj_1")
	assert.Equal(t, int32(1), calls.Load())
}

func TestPruneDropsJobsOfDeletedWorkspaces(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	a, st := testApp(&now, nil,
		&Job{Item: automation.Item{ID: "cj_live", Workspace: "prj_live"}},
		&Job{Item: automation.Item{ID: "cj_gone", Workspace: "prj_gone"}},
		&Job{Item: automation.Item{ID: "cj_app"}})
	a.workspaces = func(context.Context) ([]pluginsdk.Workspace, error) {
		return []pluginsdk.Workspace{{ID: "prj_live"}}, nil
	}

	a.registry.Prune(t.Context())

	assert.ElementsMatch(t, []string{"cj_live", "cj_app"}, slices.Collect(maps.Keys(a.jobs)))
	assert.False(t, st.has("cj_gone"))
}

func TestDeletedWorkspaceForgetsSentReminders(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	run := func(context.Context, automation.CommandRequest) (json.RawMessage, error) { return nil, nil }
	a, _ := testApp(&now, run, &Job{
		Item: automation.Item{
			ID:        "cj_1",
			Workspace: "prj_1",
			Enabled:   true,
			Owner:     "agt_1",
			Command:   "agents.prompt",
			Args:      json.RawMessage(`{"session":"agt_1","text":"check"}`),
		},
		Schedule: Schedule{At: now.Add(time.Hour)},
	})
	close(a.ready)
	live := []pluginsdk.Workspace{{ID: "prj_1"}}
	a.workspaces = func(context.Context) ([]pluginsdk.Workspace, error) { return live, nil }
	a.feedReminders(t.Context(), "prj_1")
	deleted := pluginsdk.Event{Topic: automation.TopicWorkspaceDeleted, Payload: json.RawMessage(`{"workspace":"prj_1"}`)}

	a.busEvent(t.Context(), nil, "", deleted)
	assert.Contains(t, a.sentReminders, "prj_1")

	live = nil
	a.busEvent(t.Context(), nil, "", deleted)
	assert.NotContains(t, a.sentReminders, "prj_1")
}

func TestReconcileDropsJobsOfGoneOwners(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	a, st := testApp(&now, nil,
		&Job{Item: automation.Item{ID: "cj_closed", Workspace: "prj_1", Owner: "agt_closed"}},
		&Job{Item: automation.Item{ID: "cj_absent", Workspace: "prj_1", Owner: "agt_absent"}},
		&Job{Item: automation.Item{ID: "cj_live", Workspace: "prj_1", Owner: "agt_live"}},
		&Job{Item: automation.Item{ID: "cj_free", Workspace: "prj_1"}})
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_closed", Status: "closed"}, {ID: "agt_live"}}, nil
	}

	a.registry.ReconcileAll(t.Context())

	assert.ElementsMatch(t, []string{"cj_live", "cj_free"}, slices.Collect(maps.Keys(a.jobs)))
	assert.False(t, st.has("cj_closed"))
	assert.False(t, st.has("cj_absent"))
}

func TestSkippedOneShotRetries(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	status := "running"
	var calls atomic.Int32
	a, st := testApp(&now, func(context.Context, automation.CommandRequest) (json.RawMessage, error) {
		calls.Add(1)
		return json.RawMessage(`{}`), nil
	}, &Job{Item: automation.Item{ID: "cj_1", Command: "agents.prompt", Args: json.RawMessage(`{"session":"agt_1"}`), Enabled: true}, Schedule: Schedule{At: now}, Missed: "skip", NextRun: now})
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_1", Status: status}}, nil
	}

	a.tick(t.Context())
	a.runs.Wait()

	require.Contains(t, a.jobs, "cj_1")
	assert.True(t, st.has("cj_1"))
	assert.Equal(t, []Run{{At: now, Status: "skipped", Reason: "busy"}}, a.jobs["cj_1"].History)
	assert.True(t, a.jobs["cj_1"].NextRun.Equal(now.Add(30*time.Second)), a.jobs["cj_1"].NextRun)

	status = "done"
	now = now.Add(30 * time.Second)
	a.tick(t.Context())
	a.runs.Wait()

	assert.NotContains(t, a.jobs, "cj_1")
	assert.False(t, st.has("cj_1"))
	assert.Equal(t, int32(1), calls.Load())
}

func TestAgentsCallDoesNotBlockScheduler(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	entered, release := make(chan struct{}), make(chan struct{})
	a, _ := testApp(&now, nil, &Job{Item: automation.Item{ID: "cj_1", Workspace: "prj_1", Command: "notify.post", Enabled: true, Owner: "agt_child"}, Schedule: Schedule{Every: "1m"}, NextRun: now.Add(time.Minute)})
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		close(entered)
		<-release
		return []agentsapi.Session{{ID: "agt_child", ParentSession: "agt_parent"}}, nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.pause(t.Context(), pluginsdk.CommandRun{ID: "cron.pause", WorkspaceID: "prj_1", Args: json.RawMessage(`{"id":"cj_1"}`), Agent: true, Caller: "agt_parent"})
		done <- err
	}()
	<-entered

	ticked := make(chan struct{})
	go func() {
		a.tick(t.Context())
		close(ticked)
	}()
	select {
	case <-ticked:
	case <-time.After(testutil.Timeout(5 * time.Second)):
		t.Fatal("tick blocked behind agents.sessions")
	}
	close(release)

	require.NoError(t, <-done)
	assert.False(t, a.jobs["cj_1"].Enabled)
}

func TestAgentEventCannotChangeAUsersJob(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		ev   pluginsdk.UIEvent
	}{
		{"agent pick", pluginsdk.UIEvent{Route: jobRoute, NodeID: "cj_1/agent/a/1", Action: agentpick.Action, Value: json.RawMessage(`"{\"agent\":\"codex\"}"`)}},
		{"pause", pluginsdk.UIEvent{Route: listRoute, Action: "pause", Value: json.RawMessage(`"cj_1"`)}},
		{"run", pluginsdk.UIEvent{Route: listRoute, Action: "run", Value: json.RawMessage(`"cj_1"`)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _ := testApp(&now, nil, &Job{Item: automation.Item{ID: "cj_1", Workspace: "prj_1", Command: agentNewCommand, Args: json.RawMessage(`{"prompt":"Audit"}`), Enabled: true}, Schedule: Schedule{Every: "1h"}, NextRun: now.Add(time.Hour)})
			a.sessions = func(context.Context, string) ([]agentsapi.Session, error) { return nil, nil }
			close(a.ready)
			tt.ev.WorkspaceID, tt.ev.Agent, tt.ev.Caller = "prj_1", true, "agt_1"

			_, err := a.uiEvent(t.Context(), nil, tt.ev)

			require.ErrorContains(t, err, "belongs to another agent session")
			assert.True(t, a.jobs["cj_1"].Enabled)
			assert.JSONEq(t, `{"prompt":"Audit"}`, string(a.jobs["cj_1"].Args))
		})
	}
}

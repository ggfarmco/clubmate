package main

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

type memStore struct{}

func (memStore) Save(context.Context, *Trigger) error { return nil }

func (memStore) Remove(context.Context, *Trigger) error { return nil }

func testApp(t *testing.T, run func(context.Context, automation.CommandRequest) (json.RawMessage, error)) (*app, *[]string) {
	t.Helper()
	a := newApp()
	a.store = memStore{}
	now := time.Date(2026, 10, 31, 3, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.runCommand = run
	a.render = func(context.Context, string) error { return nil }
	var notified []string
	a.notify = func(_ context.Context, tr *Trigger) { notified = append(notified, tr.LastError) }
	a.registry.Notify = func(context.Context, contract.Notification) error { return nil }
	a.triggers["tr_1"] = &Trigger{Item: automation.Item{ID: "tr_1", Workspace: "ws1", Command: "notify.post", Args: json.RawMessage(`{"message":"{{payload.n}}"}`), Enabled: true}, On: "event.ping"}
	return a, &notified
}

func ping(seq int64) pluginsdk.Event {
	return pluginsdk.Event{Seq: seq, Topic: "event.ping", Payload: json.RawMessage(`{"workspace":"ws1","n":"x"}`)}
}

func TestDispatchSkipsWhileRunning(t *testing.T) {
	started, release := make(chan automation.CommandRequest, 1), make(chan struct{})
	a, _ := testApp(t, func(_ context.Context, req automation.CommandRequest) (json.RawMessage, error) {
		started <- req
		<-release
		return json.RawMessage(`{}`), nil
	})
	a.dispatch(t.Context(), ping(1))
	req := <-started
	assert.JSONEq(t, `{"message":"x"}`, string(req.Args))
	a.dispatch(t.Context(), ping(2))
	close(release)
	a.runs.Wait()
	h := a.triggers["tr_1"].History
	require.Len(t, h, 2)
	assert.Equal(t, Run{At: h[0].At, Topic: "event.ping", Seq: 2, Status: automation.StatusSkipped, Reason: automation.ReasonInFlight}, h[0])
	assert.Equal(t, automation.StatusOK, h[1].Status)
}

func TestDispatchPausesALoopAtItsLimit(t *testing.T) {
	for _, tt := range []struct{ limit, want int }{{0, maxFires}, {3, 3}} {
		t.Run(strconv.Itoa(tt.limit), func(t *testing.T) {
			a, notified := testApp(t, func(context.Context, automation.CommandRequest) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			})
			a.triggers["tr_1"].Limit = tt.limit
			for i := range tt.want + 1 {
				a.dispatch(t.Context(), ping(int64(i)))
				a.runs.Wait()
			}
			a.dispatch(t.Context(), ping(99))
			a.runs.Wait()
			tr := a.triggers["tr_1"]
			assert.False(t, tr.Enabled)
			assert.Equal(t, loopReason(tt.want), tr.LastError)
			assert.Len(t, tr.History, tt.want+1)
			assert.Equal(t, []string{loopReason(tt.want)}, *notified)
		})
	}
	assert.Equal(t, "fired 10 times in 1m0s; paused to stop a loop", loopReason(maxFires))
}

func TestParallelTriggerRunsOverlap(t *testing.T) {
	started, release := make(chan struct{}, 2), make(chan struct{})
	a, _ := testApp(t, func(context.Context, automation.CommandRequest) (json.RawMessage, error) {
		started <- struct{}{}
		<-release
		return json.RawMessage(`{}`), nil
	})
	a.triggers["tr_1"].Parallel = true
	a.dispatch(t.Context(), ping(1))
	a.dispatch(t.Context(), ping(2))
	<-started
	<-started
	close(release)
	a.runs.Wait()
	h := a.triggers["tr_1"].History
	require.Len(t, h, 2)
	assert.Equal(t, []string{automation.StatusOK, automation.StatusOK}, []string{h[0].Status, h[1].Status})
	assert.Empty(t, a.inFlight)
}

func TestParallelFailuresPostOnePauseAndNoFailureAfterIt(t *testing.T) {
	const runs = 5
	started, release := make(chan struct{}, runs), make(chan struct{})
	a, paused := testApp(t, func(context.Context, automation.CommandRequest) (json.RawMessage, error) {
		started <- struct{}{}
		<-release
		return nil, errors.New("deadline exceeded")
	})
	var failed atomic.Int32
	a.registry.Notify = func(context.Context, contract.Notification) error {
		failed.Add(1)
		return nil
	}
	a.triggers["tr_1"].Parallel = true
	for i := range runs {
		a.dispatch(t.Context(), ping(int64(i)))
	}
	for range runs {
		<-started
	}
	close(release)
	a.runs.Wait()
	assert.False(t, a.triggers["tr_1"].Enabled)
	assert.Len(t, *paused, 1)
	assert.Equal(t, int32(automation.MaxFailures-1), failed.Load())
}

func TestBusySkipRefiresWhenTargetTurnEnds(t *testing.T) {
	var sent []automation.CommandRequest
	a, _ := testApp(t, func(_ context.Context, req automation.CommandRequest) (json.RawMessage, error) {
		sent = append(sent, req)
		return json.RawMessage(`{}`), nil
	})
	a.triggers["tr_1"].Command = automation.PromptCommand
	a.triggers["tr_1"].Args = json.RawMessage(`{"session":"agt_o","text":"{{payload.n}}"}`)
	status := "running"
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_o", Status: status}}, nil
	}
	turnEnd := pluginsdk.Event{Seq: 9, Topic: agentsapi.TopicTurn, Payload: json.RawMessage(`{"workspace":"ws1","session":"agt_o"}`)}

	a.dispatch(t.Context(), ping(1))
	a.runs.Wait()
	a.dispatch(t.Context(), turnEnd)
	a.runs.Wait()
	status = "done"
	a.dispatch(t.Context(), turnEnd)
	a.runs.Wait()

	require.Len(t, sent, 1)
	assert.JSONEq(t, `{"session":"agt_o","text":"x"}`, string(sent[0].Args))
	h := a.triggers["tr_1"].History
	require.Len(t, h, 2)
	assert.Equal(t, automation.ReasonBusy, h[0].Reason)
	assert.Equal(t, Run{At: h[1].At, Topic: "event.ping", Seq: 1, Status: automation.StatusOK, Result: "{}", Target: "agt_o"}, h[1])
}

func TestBusyHoldFiresWhenTargetTurnEndedBeforeTheHold(t *testing.T) {
	var sent []automation.CommandRequest
	a, _ := testApp(t, func(_ context.Context, req automation.CommandRequest) (json.RawMessage, error) {
		sent = append(sent, req)
		return json.RawMessage(`{}`), nil
	})
	a.triggers["tr_1"].Command = automation.PromptCommand
	a.triggers["tr_1"].Args = json.RawMessage(`{"session":"agt_o","text":"{{payload.n}}"}`)
	calls := 0
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		calls++
		if calls == 1 {
			return []agentsapi.Session{{ID: "agt_o", Status: "running"}}, nil
		}
		return []agentsapi.Session{{ID: "agt_o", Status: "done"}}, nil
	}

	a.dispatch(t.Context(), ping(1))
	a.runs.Wait()

	require.Len(t, sent, 1)
	assert.Empty(t, a.held)
	h := a.triggers["tr_1"].History
	require.Len(t, h, 2)
	assert.Equal(t, automation.ReasonBusy, h[0].Reason)
	assert.Equal(t, automation.StatusOK, h[1].Status)
}

func TestOnlyTheNodeSessionEmitsItsGraphOutcome(t *testing.T) {
	a, _ := testApp(t, func(_ context.Context, req automation.CommandRequest) (json.RawMessage, error) {
		if req.ID != graphsShow || string(req.Args) != `{"id":"gr_1"}` {
			return nil, errors.New("unknown run")
		}
		return json.RawMessage(`{"nodes":[{"id":"coder","session":"agt_1"},{"id":"tests","step":true,"session":""}]}`), nil
	})
	tests := []struct {
		name   string
		cmd    pluginsdk.CommandRun
		event  string
		wantOK bool
	}{
		{"node session", pluginsdk.CommandRun{Agent: true, Caller: "agt_1"}, "graph.gr_1.coder", true},
		{"the user", pluginsdk.CommandRun{}, "graph.gr_1.tests", true},
		{"other event", pluginsdk.CommandRun{Agent: true, Caller: "agt_2"}, "deploy.done", true},
		{"other session", pluginsdk.CommandRun{Agent: true, Caller: "agt_2"}, "graph.gr_1.coder", false},
		{"step outcome", pluginsdk.CommandRun{Agent: true, Caller: "agt_1"}, "graph.gr_1.tests", false},
		{"agent without session", pluginsdk.CommandRun{Agent: true}, "graph.gr_1.coder", false},
		{"plain cm from a session", pluginsdk.CommandRun{Caller: "agt_2"}, "graph.gr_1.tests", false},
		{"unknown run", pluginsdk.CommandRun{Agent: true, Caller: "agt_1"}, "graph.gr_2.coder", false},
		{"nested name", pluginsdk.CommandRun{Agent: true, Caller: "agt_1"}, "graph.gr_1.coder.x", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.cmd.WorkspaceID = "ws1"
			err := a.checkGraphReport(t.Context(), tt.cmd, tt.event)
			if tt.wantOK {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, "only the session of agent node")
		})
	}
}

func TestBusEventFiresOnlyOnEventsFromTheTopicsOwner(t *testing.T) {
	var sent []automation.CommandRequest
	a, _ := testApp(t, func(_ context.Context, req automation.CommandRequest) (json.RawMessage, error) {
		sent = append(sent, req)
		return json.RawMessage(`{}`), nil
	})
	a.triggers["tr_1"].On = "agents.turn,event.graph.*"
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) { return nil, nil }
	close(a.ready)
	turn := pluginsdk.Event{Seq: 1, Topic: agentsapi.TopicTurn, Payload: json.RawMessage(`{"workspace":"ws1","session":"agt_1","status":"done","n":"turn"}`)}
	outcome := pluginsdk.Event{Seq: 2, Topic: "event.graph.r.n", Payload: json.RawMessage(`{"workspace":"ws1","outcome":"approved","by":"agt_2","n":"outcome"}`)}

	for _, ev := range []pluginsdk.Event{turn, outcome} {
		ev.Source = "cli"
		a.busEvent(t.Context(), nil, "", ev)
		a.runs.Wait()
	}
	assert.Empty(t, sent)
	assert.Empty(t, a.triggers["tr_1"].History)

	turn.Source, outcome.Source = "plugin:agents", "plugin:triggers"
	for _, ev := range []pluginsdk.Event{turn, outcome} {
		a.busEvent(t.Context(), nil, "", ev)
		a.runs.Wait()
	}
	require.Len(t, sent, 2)
}

func TestForeignEmitterSkipsOwnedTemplatedTrigger(t *testing.T) {
	sessions := []agentsapi.Session{{ID: "agt_owner"}, {ID: "agt_child", ParentSession: "agt_owner"}, {ID: "agt_other"}}
	templated := &Trigger{Item: automation.Item{Owner: "agt_owner", Args: json.RawMessage(`{"session":"{{payload.session}}"}`)}}
	fixed := &Trigger{Item: automation.Item{Owner: "agt_owner", Args: json.RawMessage(`{"session":"agt_child"}`)}}
	unowned := &Trigger{Item: automation.Item{Args: templated.Args}}
	emitted := func(by string) pluginsdk.Event {
		return pluginsdk.Event{Topic: "event.x", Payload: json.RawMessage(`{"by":"` + by + `"}`)}
	}
	tests := []struct {
		name    string
		trigger *Trigger
		ev      pluginsdk.Event
		want    bool
	}{
		{"other agent", templated, emitted("agt_other"), true},
		{"agent without session", templated, emitted("agent"), true},
		{"owner's child", templated, emitted("agt_child"), false},
		{"user", templated, pluginsdk.Event{Topic: "event.x", Payload: json.RawMessage(`{}`)}, false},
		{"no placeholders", fixed, emitted("agt_other"), false},
		{"no owner", unowned, emitted("agt_other"), false},
		{"not emitted", templated, pluginsdk.Event{Topic: "agents.turn", Payload: json.RawMessage(`{"by":"agt_other"}`)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, foreign(tt.trigger, tt.ev, sessions))
		})
	}
}

func TestAgentEventCannotChangeAUsersTrigger(t *testing.T) {
	tests := []struct {
		name string
		ev   pluginsdk.UIEvent
	}{
		{"agent pick", pluginsdk.UIEvent{Slot: mainSlot, NodeID: "tr_1/agent/a/1", Action: agentpick.Action, Value: json.RawMessage(`"{\"agent\":\"codex\"}"`)}},
		{"pause", pluginsdk.UIEvent{Slot: sidebarSlot, Action: "pause", Value: json.RawMessage(`"tr_1"`)}},
		{"run", pluginsdk.UIEvent{Slot: sidebarSlot, Action: automation.ActRun, Value: json.RawMessage(`"tr_1"`)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ran := make(chan automation.CommandRequest, 1)
			a, _ := testApp(t, func(_ context.Context, req automation.CommandRequest) (json.RawMessage, error) {
				ran <- req
				return json.RawMessage(`{}`), nil
			})
			a.triggers["tr_1"].Command, a.triggers["tr_1"].Args = agentNewCommand, json.RawMessage(`{"prompt":"Review"}`)
			a.sessions = func(context.Context, string) ([]agentsapi.Session, error) { return nil, nil }
			close(a.ready)
			tt.ev.WorkspaceID, tt.ev.Agent, tt.ev.Caller = "ws1", true, "agt_1"

			_, err := a.uiEvent(t.Context(), nil, tt.ev)

			require.ErrorContains(t, err, "belongs to another agent session")
			assert.True(t, a.triggers["tr_1"].Enabled)
			assert.JSONEq(t, `{"prompt":"Review"}`, string(a.triggers["tr_1"].Args))
			assert.Empty(t, ran)
		})
	}
}

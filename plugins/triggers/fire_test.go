package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

type memStore struct{}

func (memStore) Save(context.Context, *Trigger) error { return nil }

func (memStore) Remove(context.Context, *Trigger) error { return nil }

func (memStore) Removed(context.Context, string, string) (string, bool, error) { return "", false, nil }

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

func TestAgentEventCannotChangeAUsersTrigger(t *testing.T) {
	tests := []struct {
		name string
		ev   pluginsdk.UIEvent
	}{
		{"agent pick", pluginsdk.UIEvent{By: testutil.Owner, Route: routeTrigger, Params: sdui.Params{"id": "tr_1"}, Action: agentpick.Action, Value: json.RawMessage(`{"pick":{"agent":"codex"}}`)}},
		{"pause", pluginsdk.UIEvent{By: testutil.Owner, Route: routeList, Action: "pause", Value: json.RawMessage(`"tr_1"`)}},
		{"run", pluginsdk.UIEvent{By: testutil.Owner, Route: routeList, Action: automation.ActRun, Value: json.RawMessage(`"tr_1"`)}},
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

			act := map[string]func(context.Context, pluginsdk.UIEvent, string) (sdui.Result, error){agentpick.Action: a.agentAction, "pause": automation.CommandAction("triggers.pause", a.command), automation.ActRun: a.runAction}[tt.ev.Action]
			_, err := act(t.Context(), tt.ev, "tr_1")

			require.ErrorContains(t, err, "belongs to another agent session")
			assert.True(t, a.triggers["tr_1"].Enabled)
			assert.JSONEq(t, `{"prompt":"Review"}`, string(a.triggers["tr_1"].Args))
			assert.Empty(t, ran)
		})
	}
}

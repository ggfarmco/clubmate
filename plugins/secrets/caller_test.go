package main

import (
	"encoding/json"
	"strings"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

const (
	agt1 = "agt_0000000000000001"
	agt2 = "agt_0000000000000002"
)

type world struct {
	sessions  []map[string]any
	terminals []map[string]any
	testRuns  []string
}

func (e *testEnv) world(w *world) {
	e.h.on("agents.sessions", func(ws string, _ json.RawMessage) (any, error) {
		if ws != testWorkspace {
			return []any{}, nil
		}
		return w.sessions, nil
	})
	e.h.on("terminals.instances", func(ws string, _ json.RawMessage) (any, error) {
		if ws != testWorkspace {
			return []any{}, nil
		}
		return w.terminals, nil
	})
	e.h.on("git.test-runs", func(string, json.RawMessage) (any, error) {
		return map[string]any{"runs": w.testRuns}, nil
	})
}

func (e *testEnv) token(via string, args map[string]any) string {
	e.t.Helper()
	var out struct{ Token string }
	require.NoError(e.t, e.run(pluginsdk.CommandRun{By: testutil.Owner, ID: "secrets.caller-token", Via: via}, args, &out))
	return out.Token
}

func (e *testEnv) sessionToken(session string) string {
	e.t.Helper()
	return e.token("agents", map[string]any{"kind": "session", "id": session, "session": session})
}

func (e *testEnv) event(topic string, payload any) {
	e.t.Helper()
	raw, err := json.Marshal(payload)
	require.NoError(e.t, err)
	e.p.busEvent(e.t.Context(), pluginsdk.Event{Topic: topic, Source: pluginSource + strings.Split(topic, ".")[0], Payload: raw})
}

func liveSession(id string) map[string]any {
	return map[string]any{"id": id, "workspace": testWorkspace, "status": "running"}
}

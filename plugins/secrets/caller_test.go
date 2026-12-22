package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
	require.NoError(e.t, e.run(pluginsdk.CommandRun{ID: "secrets.caller-token", Via: via}, args, &out))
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

func TestTokenResolvesToItsCallerAlsoAfterARestart(t *testing.T) {
	e := newEnv(t)
	e.world(&world{
		sessions:  []map[string]any{liveSession(agt1)},
		terminals: []map[string]any{{"id": "ses_1", "caller": "tc_1"}},
		testRuns:  []string{"tr_1"},
	})
	tokens := map[string]caller{
		e.sessionToken(agt1): {Kind: "session", ID: agt1, Session: agt1, Workspace: testWorkspace},
		e.token("terminals", map[string]any{"kind": "terminal", "id": "tc_1"}):               {Kind: "terminal", ID: "tc_1", Workspace: testWorkspace},
		e.token("git", map[string]any{"kind": "test", "id": "tr_1", "session": agt1}):        {Kind: "test", ID: "tr_1", Session: agt1, Workspace: testWorkspace},
		e.token("terminals", map[string]any{"kind": "session", "id": agt1, "session": agt1}): {Kind: "session", ID: agt1, Session: agt1, Workspace: testWorkspace},
	}
	for _, step := range []func(){func() {}, e.restart} {
		step()
		for token, want := range tokens {
			got, err := e.p.resolve(t.Context(), token)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		}
	}
}

func TestUnknownTokenIsRefused(t *testing.T) {
	e := newEnv(t)
	e.world(&world{sessions: []map[string]any{liveSession(agt1), liveSession(agt2)}})
	good := e.sessionToken(agt1)
	body, mac, _ := strings.Cut(strings.TrimPrefix(good, "cst_"), ".")
	raw, err := base64.RawURLEncoding.DecodeString(body)
	require.NoError(t, err)
	other := base64.RawURLEncoding.EncodeToString([]byte(strings.ReplaceAll(string(raw), agt1, agt2)))
	for _, token := range []string{"", "x", "cst_", "cst_" + body, "cst_" + body + ".", "cst_" + other + "." + mac, strings.TrimPrefix(good, "cst_")} {
		_, err := e.p.resolve(t.Context(), token)
		require.ErrorIs(t, err, errNoCaller, token)
	}
}

func TestCallerTokenOnlyFromKnownPlugins(t *testing.T) {
	e := newEnv(t)
	for _, tt := range []struct{ via, kind string }{{"voice", "session"}, {"", "session"}, {"terminals", "test"}, {"git", "terminal"}, {"agents", "terminal"}} {
		args := map[string]any{"kind": tt.kind, "id": agt1, "session": agt1}
		require.ErrorIs(t, e.run(pluginsdk.CommandRun{ID: "secrets.caller-token", Via: tt.via}, args, nil), errPluginOnly, tt)
	}
	require.ErrorIs(t, e.run(pluginsdk.CommandRun{ID: "secrets.caller-token", Via: "agents", Agent: true}, map[string]any{"kind": "session", "id": agt1, "session": agt1}, nil), errPluginOnly)
}

func TestTokenOfAClosedSessionIsRefused(t *testing.T) {
	e := newEnv(t)
	e.world(&world{sessions: []map[string]any{liveSession(agt1)}})
	token := e.sessionToken(agt1)
	_, err := e.p.resolve(t.Context(), token)
	require.NoError(t, err)

	e.world(&world{sessions: []map[string]any{{"id": agt1, "status": "closed"}}})
	e.event("agents.changed", map[string]any{"workspace": testWorkspace, "session": agt1, "kind": "status", "status": "closed"})
	_, err = e.p.resolve(t.Context(), token)
	require.ErrorIs(t, err, errCallerGone)

	e.event("agents.changed", map[string]any{"workspace": testWorkspace, "session": agt1, "kind": "status", "status": "running"})
	_, err = e.p.resolve(t.Context(), token)
	require.NoError(t, err)
}

func TestASessionThatClosesDuringTheReadStaysClosed(t *testing.T) {
	e := newEnv(t)
	token := e.sessionToken(agt1)
	e.h.on("agents.sessions", func(string, json.RawMessage) (any, error) {
		e.event("agents.changed", map[string]any{"workspace": testWorkspace, "session": agt1, "kind": "status", "status": "closed"})
		return []map[string]any{liveSession(agt1)}, nil
	})
	_, err := e.p.resolve(t.Context(), token)
	require.ErrorIs(t, err, errCallerGone)
}

func TestTokenOfAClosedTerminalIsRefused(t *testing.T) {
	e := newEnv(t)
	e.world(&world{terminals: []map[string]any{{"id": "ses_1", "caller": "tc_1"}}})
	token := e.token("terminals", map[string]any{"kind": "terminal", "id": "tc_1"})
	_, err := e.p.resolve(t.Context(), token)
	require.NoError(t, err)

	w := &world{terminals: []map[string]any{{"id": "ses_1", "caller": "tc_1", "exited": true}}}
	e.world(w)
	e.event("terminals.instances", map[string]any{"workspace": testWorkspace, "instances": w.terminals})
	_, err = e.p.resolve(t.Context(), token)
	require.ErrorIs(t, err, errCallerGone)
}

func TestTokenOfAnEndedTestRunIsRefused(t *testing.T) {
	e := newEnv(t)
	token := e.token("git", map[string]any{"kind": "test", "id": "tr_1", "session": agt1})
	_, err := e.p.resolve(t.Context(), token)
	require.NoError(t, err)
	require.ErrorIs(t, e.run(pluginsdk.CommandRun{ID: "secrets.caller-end", Via: "agents"}, map[string]any{"id": "tr_1"}, nil), errPluginOnly)
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.caller-end", Via: "git"}, map[string]any{"id": "tr_1"}, nil))
	_, err = e.p.resolve(t.Context(), token)
	require.ErrorIs(t, err, errCallerGone)
}

func TestARestartDropsOnlyTestRunsThatGitDoesNotKnow(t *testing.T) {
	e := newEnv(t)
	open := e.token("git", map[string]any{"kind": "test", "id": "tr_open"})
	ended := e.token("git", map[string]any{"kind": "test", "id": "tr_ended"})

	e.restart()
	testutil.Never(t, func() bool {
		_, err := e.p.resolve(t.Context(), ended)
		return err != nil
	}, 100*time.Millisecond)

	e.world(&world{testRuns: []string{"tr_open"}})
	e.event("git.ready", nil)
	testutil.Eventually(t, func() bool {
		_, err := e.p.resolve(t.Context(), ended)
		return err != nil
	}, 5*time.Second)
	_, err := e.p.resolve(t.Context(), open)
	require.NoError(t, err)
}

func TestNoAnswerIsNotAClosedCaller(t *testing.T) {
	e := newEnv(t)
	token := e.sessionToken(agt1)
	e.h.on("agents.sessions", func(string, json.RawMessage) (any, error) { return nil, context.DeadlineExceeded })
	_, err := e.p.resolve(t.Context(), token)
	require.ErrorIs(t, err, errCallerUnknown)
}

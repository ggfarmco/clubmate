package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const (
	agt3   = "agt_0000000000000003"
	argvGH = "gh"
)

type agentsFake struct {
	mu       sync.Mutex
	lineages map[string]secretsapi.Lineage
	asks     []secretsapi.AskArgs
	answers  map[string]string
	down     bool
	taken    []string
}

func (e *testEnv) agents(sessions ...string) *agentsFake {
	e.t.Helper()
	f := &agentsFake{lineages: map[string]secretsapi.Lineage{}, answers: map[string]string{}}
	w := &world{}
	for _, id := range sessions {
		w.sessions = append(w.sessions, liveSession(id))
		f.lineages[id] = secretsapi.Lineage{Workspace: testWorkspace, Chain: []string{id}, Titles: map[string]string{id: "Session " + id[len(id)-1:]}}
	}
	e.world(w)
	e.h.on("agents.lineage", func(_ string, raw json.RawMessage) (any, error) {
		var in struct{ Session string }
		require.NoError(e.t, json.Unmarshal(raw, &in))
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			return nil, assert.AnError
		}
		return f.lineages[in.Session], nil
	})
	e.h.on("agents.secret-ask", func(_ string, raw json.RawMessage) (any, error) {
		var in secretsapi.AskArgs
		require.NoError(e.t, json.Unmarshal(raw, &in))
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asks = append(f.asks, in)
		if f.lineages[in.Session].Job != "" {
			return secretsapi.AskReply{Unattended: true}, nil
		}
		if a := f.answers[in.Request]; a != "" {
			return secretsapi.AskReply{Answer: a}, nil
		}
		return secretsapi.AskReply{Opened: true}, nil
	})
	e.h.on("agents.secret-ask-withdraw", func(_ string, raw json.RawMessage) (any, error) {
		var in secretsapi.AskArgs
		require.NoError(e.t, json.Unmarshal(raw, &in))
		f.mu.Lock()
		defer f.mu.Unlock()
		f.taken = append(f.taken, in.Request)
		return nil, nil
	})
	require.NoError(e.t, e.p.readSessions(e.t.Context(), testWorkspace))
	return f
}

func (f *agentsFake) asked() []secretsapi.AskArgs {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]secretsapi.AskArgs(nil), f.asks...)
}

func runOf(token string, argv []string, names ...string) contract.SecretRunBegin {
	return contract.SecretRunBegin{Token: token, Secrets: names, Argv: argv, Path: "/opt/bin/" + argv[0], Cwd: "/work"}
}

func (e *testEnv) begin(token string, argv []string, names ...string) (contract.SecretRun, error) {
	e.t.Helper()
	var out contract.SecretRun
	err := e.run(pluginsdk.CommandRun{By: testutil.Owner, ID: "secrets.run-begin"}, runOf(token, argv, names...), &out)
	return out, err
}

func (e *testEnv) beginAsync(token string, argv []string, names ...string) <-chan error {
	done := make(chan error, 1)
	go func() {
		raw, _ := json.Marshal(runOf(token, argv, names...))
		_, err := e.p.command(e.t.Context(), pluginsdk.CommandRun{By: testutil.Owner, ID: "secrets.run-begin", WorkspaceID: testWorkspace, Args: raw})
		done <- err
	}()
	return done
}

func (e *testEnv) waitAsks(f *agentsFake, n int) secretsapi.AskArgs {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return len(f.asked()) >= n }, 5*time.Second)
	return f.asked()[n-1]
}

func (e *testEnv) answer(a secretsapi.AskArgs, answer string) {
	e.t.Helper()
	e.p.answered(e.t.Context(), secretsapi.Answer{Session: a.Session, Request: a.Request, Answer: answer, Device: "mac"})
}

func done(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(testutil.Timeout(5 * time.Second)):
		require.FailNow(t, "the call did not end")
	}
	return nil
}

func (e *testEnv) uses(secret string) []Record {
	e.t.Helper()
	var out []Record
	for _, r := range e.records(map[string]any{"secret": secret}) {
		if r.Mode != modeChange {
			out = append(out, r)
		}
	}
	return out
}

func withoutID(r Record) Record {
	r.ID, r.At = "", time.Time{}
	return r
}

func TestRestartDuringACard(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	e.beginAsync(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	ask := e.waitAsks(f, 1)
	f.mu.Lock()
	f.answers[ask.Request] = secretsapi.AnswerOnce
	f.mu.Unlock()

	e.restart()

	assert.False(t, e.waitAsks(f, 2).Waiting, "after a restart no call waits")
	testutil.Eventually(t, func() bool {
		_, err := e.begin(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
		return err == nil
	}, 5*time.Second)
	for _, a := range f.asked() {
		assert.Equal(t, ask.Request, a.Request, "no second card")
	}
}

func keysWith(keys []string, prefix string) string {
	var out []string
	for _, k := range keys {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return strings.Join(out, ",")
}

func TestGrantSurvivesRestartAndEndsWhenTheSessionCloses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	call := e.beginAsync(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	e.answer(e.waitAsks(f, 1), secretsapi.AnswerSession)
	require.NoError(t, done(t, call))
	e.restart()
	e.agents(agt1)
	_, err := e.begin(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)

	e.world(&world{sessions: []map[string]any{{"id": agt1, "workspace": testWorkspace, "status": "closed"}}})
	e.event("agents.changed", map[string]any{"workspace": testWorkspace, "session": agt1, "kind": "status", "status": "closed"})

	testutil.Eventually(t, func() bool { return keysWith(e.h.keys(), grantPrefix) == "" }, 5*time.Second)
}

func TestRunErrorHoldsNoValue(t *testing.T) {
	t.Parallel()
	values := newMemValues()
	e := newEnvWith(t, values)
	e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789", map[string]any{"policy": "auto"})
	e.set("OTHER", "other_dummy_value_9876543210", map[string]any{"policy": "auto"})
	argv := []string{argvGH, "--token", "other_dummy_value_9876543210"}

	_, err := e.begin(e.sessionToken(agt1), argv, "GH_TOKEN")
	require.NoError(t, err)
	values.failLoad = "GH_TOKEN"
	e.p.masks = newMaskCache()
	_, err = e.begin(e.sessionToken(agt1), argv, "GH_TOKEN")

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "dummy_value")
	uses := e.uses("GH_TOKEN")
	require.Len(t, uses, 1)
	assert.Equal(t, "gh --token ‹OTHER›", uses[0].Target)
}

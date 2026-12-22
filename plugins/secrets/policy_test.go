package main

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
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

func (f *agentsFake) below(kid, parent string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	lin := f.lineages[kid]
	lin.Chain = append([]string{kid}, f.lineages[parent].Chain...)
	for id, title := range f.lineages[parent].Titles {
		lin.Titles[id] = title
	}
	f.lineages[kid] = lin
}

func (f *agentsFake) takenBack() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.taken)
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
	err := e.run(pluginsdk.CommandRun{ID: "secrets.run-begin"}, runOf(token, argv, names...), &out)
	return out, err
}

func (e *testEnv) beginAsync(token string, argv []string, names ...string) <-chan error {
	done := make(chan error, 1)
	go func() {
		raw, _ := json.Marshal(runOf(token, argv, names...))
		_, err := e.p.command(e.t.Context(), pluginsdk.CommandRun{ID: "secrets.run-begin", WorkspaceID: testWorkspace, Args: raw})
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

func TestSessionPolicyAsksOnceThenUsesTheGrant(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	token := e.sessionToken(agt1)

	call := e.beginAsync(token, []string{argvGH, "pr", "list"}, "GH_TOKEN")
	ask := e.waitAsks(f, 1)
	e.answer(ask, secretsapi.AnswerSession)
	require.NoError(t, done(t, call))
	got, err := e.begin(token, []string{argvGH, "repo", "view"}, "GH_TOKEN")

	require.NoError(t, err)
	assert.Equal(t, "ghp_dummy_value_0123456789", got.Env["GH_TOKEN"])
	assert.Equal(t, secretsapi.AskArgs{Session: agt1, Request: ask.Request, Title: "GH_TOKEN", Text: "GH_TOKEN → gh pr list\nProgram: /opt/bin/gh\nFolder: /work", Waiting: true}, ask)
	assert.Len(t, f.asked(), 1)
	uses := e.uses("GH_TOKEN")
	require.Len(t, uses, 2)
	assert.Equal(t, []string{"gh repo view", "gh pr list"}, []string{uses[0].Target, uses[1].Target})
	assert.Equal(t, Record{Session: agt1, SessionTitle: "Session 1", Workspace: testWorkspace, Caller: "session", Secret: "GH_TOKEN", Mode: modeRun, Target: "gh repo view", Decision: decisionAllowed, Why: whySession, Device: "mac"}, withoutID(uses[0]))
}

func withoutID(r Record) Record {
	r.ID, r.At = "", time.Time{}
	return r
}

func TestGrantCoversSessionsBelow(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1, agt2)
	f.below(agt2, agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	call := e.beginAsync(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	e.answer(e.waitAsks(f, 1), secretsapi.AnswerSession)
	require.NoError(t, done(t, call))

	_, err := e.begin(e.sessionToken(agt2), []string{argvGH}, "GH_TOKEN")

	require.NoError(t, err)
	assert.Len(t, f.asked(), 1)
	assert.Equal(t, "granted to “Session 1”", e.uses("GH_TOKEN")[0].Why)
}

func TestParallelUsesShareOneCard(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	token := e.sessionToken(agt1)
	first := e.beginAsync(token, []string{argvGH, "pr", "list"}, "GH_TOKEN")
	ask := e.waitAsks(f, 1)
	second := e.beginAsync(token, []string{argvGH, "pr", "view"}, "GH_TOKEN")
	e.waitAsks(f, 2)

	e.answer(ask, secretsapi.AnswerSession)

	require.NoError(t, done(t, first))
	require.NoError(t, done(t, second))
	assert.Equal(t, ask.Request, f.asked()[1].Request, "the second call joins the open card")
}

func TestAllowOnceIsForTheUseOnTheCard(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	token := e.sessionToken(agt1)
	first := e.beginAsync(token, []string{argvGH, "pr", "list"}, "GH_TOKEN")
	ask := e.waitAsks(f, 1)
	other := e.beginAsync(token, []string{argvGH, "repo", "delete"}, "GH_TOKEN")
	e.waitAsks(f, 2)

	e.answer(ask, secretsapi.AnswerOnce)

	require.NoError(t, done(t, first))
	next := e.waitAsks(f, 3)
	assert.NotEqual(t, ask.Request, next.Request)
	assert.Equal(t, "GH_TOKEN → gh repo delete\nProgram: /opt/bin/gh\nFolder: /work", next.Text)
	e.answer(next, secretsapi.AnswerDeny)
	require.ErrorContains(t, done(t, other), "the user denied it")
}

func TestDenyTakesBackTheOtherCardsOfTheRun(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.p.askWait = testutil.Timeout(300 * time.Millisecond)
	f := e.agents(agt1)
	for _, name := range []string{"A_TOKEN", "B_TOKEN", "C_TOKEN", "D_TOKEN"} {
		e.set(name, name+"_dummy_value_0123456789")
	}
	token := e.sessionToken(agt1)
	_, err := e.begin(token, []string{argvGH, "pr", "list"}, "C_TOKEN")
	require.ErrorIs(t, err, errAsked)
	other := f.asked()[0]

	e.p.askWait = time.Minute
	argv := []string{argvGH, "repo", "delete"}
	run := e.beginAsync(token, argv, "D_TOKEN", "A_TOKEN", "B_TOKEN", "C_TOKEN")
	e.waitAsks(f, 6)
	cards := f.asked()[2:]
	e.answer(cards[0], secretsapi.AnswerOnce)
	e.waitAsks(f, 9)
	e.answer(cards[1], secretsapi.AnswerDeny)

	require.ErrorIs(t, done(t, run), errDenied)
	assert.Equal(t, []string{cards[2].Request}, f.takenBack())
	open := e.p.openAsks()
	require.Len(t, open, 1)
	assert.Equal(t, other.Request, open[0].Request, "the card of the run that asked before stays")
	e.answer(cards[2], secretsapi.AnswerOnce)
	assert.Empty(t, e.p.policy.passes)
	kept, err := e.h.StorageList(t.Context(), passPrefix)
	require.NoError(t, err)
	assert.Empty(t, kept)
}

func TestDenyAfterTheCallGaveUpTakesBackTheOtherCards(t *testing.T) {
	t.Parallel()
	for name, restart := range map[string]bool{"the plugin runs on": false, "the plugin started again": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.p.askWait = 0
			f := e.agents(agt1)
			for _, name := range []string{"A_TOKEN", "B_TOKEN", "C_TOKEN", "D_TOKEN"} {
				e.set(name, name+"_dummy_value_0123456789")
			}
			token := e.sessionToken(agt1)
			_, err := e.begin(token, []string{argvGH, "pr", "list"}, "C_TOKEN")
			require.ErrorIs(t, err, errAsked)
			_, err = e.begin(token, []string{argvGH, "repo", "delete"}, "A_TOKEN", "B_TOKEN", "D_TOKEN")
			require.ErrorIs(t, err, errAsked)
			cards := map[string]secretsapi.AskArgs{}
			for _, a := range f.asked() {
				cards[a.Title] = a
			}
			if restart {
				e.restart()
			}

			e.answer(cards["D_TOKEN"], secretsapi.AnswerOnce)
			e.answer(cards["A_TOKEN"], secretsapi.AnswerDeny)
			e.answer(cards["B_TOKEN"], secretsapi.AnswerOnce)

			assert.Equal(t, []string{cards["B_TOKEN"].Request}, f.takenBack())
			open := e.p.openAsks()
			require.Len(t, open, 1)
			assert.Equal(t, cards["C_TOKEN"].Request, open[0].Request, "the card of another command stays")
			kept, err := e.h.StorageList(t.Context(), passPrefix)
			require.NoError(t, err)
			assert.Empty(t, kept)
		})
	}
}

func TestAllowOnceIsForOneFolder(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.p.askWait = 0
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	in := runOf(e.sessionToken(agt1), []string{argvGH, "pr", "merge"}, "GH_TOKEN")
	require.Error(t, e.run(pluginsdk.CommandRun{ID: "secrets.run-begin"}, in, nil))
	e.answer(f.asked()[0], secretsapi.AnswerOnce)

	other := in
	other.Cwd = "/elsewhere"
	require.ErrorIs(t, e.run(pluginsdk.CommandRun{ID: "secrets.run-begin"}, other, nil), errAsked)
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.run-begin"}, in, nil))
}

func TestProgramsNameAFileOnlyByItsPath(t *testing.T) {
	t.Parallel()
	s := Secret{Name: "GH_TOKEN", Programs: []string{"gh", "/work/tool"}}

	for _, ok := range []string{"gh", "/work/tool"} {
		require.NoError(t, s.refuses([]string{ok}, ""))
	}
	for _, bad := range []string{"./gh", "/tmp/gh", "tool", "curl"} {
		require.Error(t, s.refuses([]string{bad}, ""), bad)
	}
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

func TestAnAnswerThatComesWhileTheCallAsksCounts(t *testing.T) {
	t.Parallel()
	for answer, want := range map[string]error{secretsapi.AnswerOnce: nil, secretsapi.AnswerSession: nil, secretsapi.AnswerDeny: errDenied} {
		t.Run(answer, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.p.askWait = 0
			f := e.agents(agt1)
			e.set("A_TOKEN", "a_dummy_value_0123456789")
			e.set("B_TOKEN", "b_dummy_value_0123456789")
			token := e.sessionToken(agt1)
			_, err := e.begin(token, []string{argvGH}, "A_TOKEN", "B_TOKEN")
			require.ErrorIs(t, err, errAsked)
			first, second := f.asked()[0], f.asked()[1]
			e.h.on("agents.secret-ask", func(_ string, raw json.RawMessage) (any, error) {
				var in secretsapi.AskArgs
				require.NoError(t, json.Unmarshal(raw, &in))
				if in.Request == first.Request {
					e.answer(second, answer)
					return secretsapi.AskReply{Answer: secretsapi.AnswerOnce}, nil
				}
				assert.Fail(t, "a second card for B_TOKEN", in.Request)
				return secretsapi.AskReply{Opened: true}, nil
			})

			e.p.askWait = testutil.Timeout(5 * time.Second)
			_, err = e.begin(token, []string{argvGH}, "A_TOKEN", "B_TOKEN")
			require.ErrorIs(t, err, want)
		})
	}
}

func TestAnAgentsRestartOpensTheCardAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	call := e.beginAsync(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	ask := e.waitAsks(f, 1)

	e.event("agents.ready", nil)

	again := e.waitAsks(f, 2)
	assert.Equal(t, ask.Request, again.Request)
	assert.True(t, again.Waiting)
	e.answer(again, secretsapi.AnswerOnce)
	require.NoError(t, done(t, call))
}

func TestAnswerAfterTheCallGaveUpIsKept(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.p.askWait = 50 * time.Millisecond
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	token := e.sessionToken(agt1)

	_, err := e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.ErrorContains(t, err, "asked the user in Clubmate; run it again after the answer")
	assert.False(t, f.asked()[1].Waiting)
	e.answer(f.asked()[0], secretsapi.AnswerOnce)

	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.ErrorContains(t, err, "asked the user")
	assert.Len(t, f.asked(), 4)
}

func TestScopeRefusesAnotherWorkspace(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789", map[string]any{"allWorkspaces": false, "scope": []string{"ws_2"}, "policy": "auto"})

	_, err := e.begin(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")

	require.ErrorContains(t, err, "GH_TOKEN does not work in this workspace")
	assert.Equal(t, decisionRefused, e.uses("GH_TOKEN")[0].Decision)
}

func TestEachAsksOnEveryUse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789", map[string]any{"policy": "each"})
	token := e.sessionToken(agt1)
	for n := range 2 {
		call := e.beginAsync(token, []string{argvGH}, "GH_TOKEN")
		ask := e.waitAsks(f, n+1)
		assert.True(t, ask.Once)
		e.answer(ask, secretsapi.AnswerOnce)
		require.NoError(t, done(t, call))
	}
}

func TestOnlyTheAgentsPluginAnswersAndNeverMoreThanTheCardOffers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789", map[string]any{"policy": policyEach})
	call := e.beginAsync(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	asked := e.waitAsks(f, 1)
	raw, err := json.Marshal(secretsapi.Answer{Session: agt1, Request: asked.Request, Answer: secretsapi.AnswerSession})
	require.NoError(t, err)

	e.p.busEvent(t.Context(), pluginsdk.Event{Topic: secretsapi.TopicAnswer, Source: "plugin:hooks", Payload: raw})
	testutil.Never(t, func() bool { return len(call) > 0 }, 100*time.Millisecond)

	e.event(secretsapi.TopicAnswer, json.RawMessage(raw))
	require.NoError(t, done(t, call))
	assert.Equal(t, whyOnce, e.uses("GH_TOKEN")[0].Why)
	assert.Empty(t, keysWith(e.h.keys(), grantPrefix))
}

func TestGrantMovesToTheHandoffSuccessor(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1, agt2)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	call := e.beginAsync(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	e.answer(e.waitAsks(f, 1), secretsapi.AnswerSession)
	require.NoError(t, done(t, call))

	e.event(agentsapi.TopicSuccessor, agentsapi.Successor{Workspace: testWorkspace, Old: agt1, New: agt2})

	testutil.Eventually(t, func() bool { return keysWith(e.h.keys(), grantPrefix) == grantPrefix+agt2+"/GH_TOKEN" }, 5*time.Second)
	_, err := e.begin(e.sessionToken(agt2), []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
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

func TestStartDropsGrantsOfClosedSessionsAndKeepsThemWhenAgentsDoesNotAnswer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1, agt2)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	for i, s := range []string{agt1, agt2} {
		call := e.beginAsync(e.sessionToken(s), []string{argvGH}, "GH_TOKEN")
		e.answer(e.waitAsks(f, i+1), secretsapi.AnswerSession)
		require.NoError(t, done(t, call))
	}
	e.h.on("agents.sessions", func(string, json.RawMessage) (any, error) { return nil, assert.AnError })
	e.restart()
	testutil.Never(t, func() bool {
		return keysWith(e.h.keys(), grantPrefix) != grantPrefix+agt1+"/GH_TOKEN,"+grantPrefix+agt2+"/GH_TOKEN"
	}, 200*time.Millisecond)

	e.world(&world{sessions: []map[string]any{liveSession(agt2), {"id": agt1, "workspace": testWorkspace, "status": "closed"}}})
	e.event("agents.ready", nil)

	testutil.Eventually(t, func() bool { return keysWith(e.h.keys(), grantPrefix) == grantPrefix+agt2+"/GH_TOKEN" }, 5*time.Second)
}

func TestUnattendedNeverWaits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	f.lineages[agt1] = secretsapi.Lineage{Workspace: testWorkspace, Chain: []string{agt1}, Job: "cron:cj_1"}
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")

	_, err := e.begin(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")

	require.ErrorContains(t, err, "standing grant")
	assert.Empty(t, f.asked())
	assert.Equal(t, decisionRefused, e.uses("GH_TOKEN")[0].Decision)
}

func TestRunRefusesAnInlineShellBeforeAnyValueIsRead(t *testing.T) {
	t.Parallel()
	values := newMemValues()
	e := newEnvWith(t, values)
	e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789", map[string]any{"policy": "auto"})
	read := 0
	values.onLoad = func() { read++ }

	for _, argv := range [][]string{{"sh", "-c", "echo $GH_TOKEN"}, {"/usr/bin/env"}, {"python3", "-W", "ignore", "-c", "x"}, {"node", "--eval=1"}, {"perl", "-ne", "1"}, {"perl", "-mstrict", "-e", "1"}, {"python3"}, {"python3", "-u"}, {"SH", "x.sh"}, {"node", "--title", "x", "-e", "1"}, {"node", "--input-type", "module", "-e", "1"}} {
		_, err := e.begin(e.sessionToken(agt1), argv, "GH_TOKEN")
		require.Error(t, err, argv)
	}

	assert.Zero(t, read)
	for _, argv := range [][]string{{"python3", "tool.py", "-c", "x"}, {"python3", "-mtool", "-c"}, {"node", "app.js", "-e"}, {"node", "--inspect", "--stack-trace-limit=9", "app.js"}, {"gh", "pr", "list"}} {
		_, err := e.begin(e.sessionToken(agt1), argv, "GH_TOKEN")
		require.NoError(t, err, argv)
	}
}

func TestRunNeedsASecretAndARealCaller(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents(agt1, agt2)
	e.h.on("terminals.instances", func(string, json.RawMessage) (any, error) {
		return []map[string]any{{"id": "ses_1", "caller": "tc_1"}}, nil
	})
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789", map[string]any{"policy": "auto"})

	_, noSecret := e.begin(e.sessionToken(agt1), []string{argvGH})
	_, noToken := e.begin("", []string{argvGH}, "GH_TOKEN")
	var out contract.SecretRun
	other := e.run(pluginsdk.CommandRun{ID: "secrets.run-begin", Caller: agt2}, runOf(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN"), &out)
	terminal := e.run(pluginsdk.CommandRun{ID: "secrets.run-begin", Caller: agt2}, runOf(e.token("terminals", map[string]any{"kind": "terminal", "id": "tc_1"}), []string{argvGH}, "GH_TOKEN"), &out)

	require.ErrorIs(t, noSecret, errNeedSecret)
	require.ErrorIs(t, noToken, errNoCaller)
	require.ErrorIs(t, other, errOtherCaller)
	require.ErrorIs(t, terminal, errOtherCaller)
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

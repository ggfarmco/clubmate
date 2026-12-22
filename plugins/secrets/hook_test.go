package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

type hookFake struct {
	mu     sync.Mutex
	inputs []hookInput
	raw    []string
	reply  secretsapi.HookRan
	err    error
	during func()
}

func (e *testEnv) hook(output string) *hookFake {
	e.t.Helper()
	f := &hookFake{}
	f.says(output)
	e.h.on("hooks.run-secret", func(workspace string, raw json.RawMessage) (any, error) {
		var args secretsapi.HookRun
		require.NoError(e.t, json.Unmarshal(raw, &args))
		var in hookInput
		require.NoError(e.t, json.Unmarshal([]byte(args.Input), &in))
		f.mu.Lock()
		during := f.during
		if in.Event == secretsapi.HookRequested && during != nil {
			f.during = nil
			f.mu.Unlock()
			during()
			f.mu.Lock()
		}
		defer f.mu.Unlock()
		f.inputs, f.raw = append(f.inputs, in), append(f.raw, string(raw))
		if in.Event != secretsapi.HookRequested {
			return secretsapi.HookRan{}, nil
		}
		return f.reply, f.err
	})
	return f
}

func (f *hookFake) says(output string) {
	f.sets(secretsapi.HookRan{Ran: true, Output: output, Hash: "abc"}, nil)
}

func (f *hookFake) sets(reply secretsapi.HookRan, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply, f.err = reply, err
}

func (f *hookFake) got(event string) []hookInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []hookInput
	for _, in := range f.inputs {
		if in.Event == event {
			out = append(out, in)
		}
	}
	return out
}

func TestHookCanAlwaysBeStricter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	hook := e.hook(`{"decision":"deny","reason":"not at night"}`)
	e.set("GH_TOKEN", pastedValue, map[string]any{"policy": policyAuto})
	token := e.sessionToken(agt1)

	_, err := e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.ErrorIs(t, err, errHookDenied)
	assert.ErrorContains(t, err, "not at night")
	r := e.uses("GH_TOKEN")[0]
	assert.Equal(t, []string{decisionRefused, whyHookRefuse, "not at night", "abc"}, []string{r.Decision, r.Why, r.Reason, r.HookHash})
	assert.Equal(t, hookAllow, hook.got(secretsapi.HookRequested)[0].Policy)

	hook.says(`{"decision":"ask","reason":"new repo"}`)
	call := e.beginAsync(token, []string{argvGH}, "GH_TOKEN")
	asked := e.waitAsks(f, 1)
	assert.True(t, asked.Once)
	assert.Contains(t, asked.Text, "Why it asks: your hook asks: new repo")
	e.answer(asked, secretsapi.AnswerOnce)
	require.NoError(t, done(t, call))
	assert.Equal(t, whyOnce, e.uses("GH_TOKEN")[0].Why)

	hook.says(`{"decision":"defer"}`)
	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
	assert.Len(t, f.asked(), 1)
}

func TestHookAsksTheUserOfATerminal(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents()
	e.world(&world{terminals: []map[string]any{{"caller": "trm_1", "exited": false}}})
	require.NoError(t, e.p.readTerminals(t.Context(), testWorkspace))
	e.hook(`{"decision":"ask","reason":"prod key"}`)
	e.set("GH_TOKEN", pastedValue)
	token := e.token(viaTerminals, map[string]any{"kind": "terminal", "id": "trm_1"})
	answer := error(nil)
	e.h.approve = func(params map[string]any) error {
		assert.Equal(t, map[string]string{"secret": "GH_TOKEN", "why": "your hook asks: prod key"}, params["args"])
		return answer
	}
	_, err := e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, whyOnce, e.uses("GH_TOKEN")[0].Why)

	answer = &jsonrpc2.Error{Message: "denied by user"}
	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.ErrorIs(t, err, errDenied)
	assert.Equal(t, decisionDenied, e.uses("GH_TOKEN")[0].Decision)
}

func TestHookAllowNeedsTheSetting(t *testing.T) {
	t.Parallel()
	e, _, token := newJobEnv(t)
	e.hook(`{"decision":"allow","reason":"release job"}`)
	_, err := e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.ErrorIs(t, err, errUnattended)

	require.NoError(t, e.user("secrets.set", map[string]any{"name": "GH_TOKEN", "hookMayAllow": true}, nil))
	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
	r := e.uses("GH_TOKEN")[0]
	assert.Equal(t, []string{decisionAllowed, whyHook, "release job"}, []string{r.Decision, r.Why, r.Reason})
	assert.ErrorIs(t, e.user("secrets.set", setArgs("SIGN_ID", "", map[string]any{"kind": kindReference, "target": "x", "value": nil, "hookMayAllow": true}), nil), errHookField)
}

func TestHookNeverWidensSignerRules(t *testing.T) {
	t.Parallel()
	e, f := newRulesEnv(t, payRules())
	inside, outside := evmPay(usdc("a9059cbb", payee, "f4240")), evmPay(usdc("a9059cbb", payee, "ee6b280"))
	hook := e.hook(`{"decision":"allow"}`)
	_, err := e.signs(agt1, "evm-tx", outside)
	require.ErrorIs(t, err, errAsked)
	assert.Equal(t, hookAsk, hook.got(secretsapi.HookRequested)[0].Policy)
	assert.Equal(t, "evm-tx", hook.got(secretsapi.HookRequested)[0].Sign.Format)
	e.answer(e.waitAsks(f, 1), secretsapi.AnswerOnce)
	_, err = e.signs(agt1, "evm-tx", inside)
	require.NoError(t, err)

	hook.says(`{"decision":"deny"}`)
	_, err = e.signs(agt1, "evm-tx", inside)
	require.ErrorIs(t, err, errHookDenied)
	hook.says(`{"decision":"ask","reason":"late"}`)
	_, err = e.signs(agt1, "evm-tx", inside)
	require.ErrorIs(t, err, errAsked)
	assert.Contains(t, e.waitAsks(f, len(f.asked())).Text, "Why it asks: your hook asks: late")
	used, err := e.p.signedToday(t.Context(), "HL_BOT")
	require.NoError(t, err)
	assert.Equal(t, "1000000", used["USDC"])
}

func TestTheAnswerOfAHookMeetsTheRulesOfNow(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, payRules())
	hook := e.hook(`{"decision":"defer"}`)
	inside := evmPay(usdc("a9059cbb", payee, "f4240"))
	_, err := e.signs(agt1, "evm-tx", inside)
	require.NoError(t, err)
	hook.mu.Lock()
	hook.during = func() {
		assert.NoError(t, e.p.saveRules(t.Context(), "HL_BOT", Rules{Formats: []string{"eip191"}}))
	}
	hook.mu.Unlock()
	_, err = e.signs(agt1, "evm-tx", inside)
	require.ErrorIs(t, err, errAsked)
}

func TestHookAskHoldsWhenAGrantComesMeanwhile(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", pastedValue)
	hook := e.hook(`{"decision":"ask","reason":"prod"}`)
	token := e.sessionToken(agt1)
	call := e.beginAsync(token, []string{argvGH}, "GH_TOKEN")
	first := e.waitAsks(f, 1)
	assert.Equal(t, hookAsk, hook.got(secretsapi.HookRequested)[0].Policy)
	k := pair{Session: agt1, Secret: "GH_TOKEN"}
	e.p.mu.Lock()
	e.p.policy.grants[k] = grant{pair: k, Workspace: testWorkspace}
	e.p.mu.Unlock()
	e.answer(first, secretsapi.AnswerOnce)
	require.NoError(t, done(t, call))
	assert.Equal(t, whyOnce, e.uses("GH_TOKEN")[0].Why)
}

func TestFailedHookAsksOrDenies(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		reply secretsapi.HookRan
		err   error
	}{
		"timeout":      {secretsapi.HookRan{Ran: true, Failed: "it took more than 5 seconds", Hash: "abc"}, nil},
		"exit 1":       {secretsapi.HookRan{Ran: true, Output: `{"decision":"allow"}`, Failed: "it ended with exit status 1"}, nil},
		"bad JSON":     {secretsapi.HookRan{Ran: true, Output: `yes`}, nil},
		"no decision":  {secretsapi.HookRan{Ran: true, Output: `{}`}, nil},
		"changed hash": {secretsapi.HookRan{Failed: "it changed on disk"}, nil},
		"no answer":    {secretsapi.HookRan{}, assert.AnError},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, _, token := newJobEnv(t)
			f := e.agents(agt1, agt2)
			f.lineages[agt1] = secretsapi.Lineage{Workspace: testWorkspace, Chain: []string{agt1}, Job: nightlyJob}
			hook := e.hook("")
			hook.sets(tt.reply, tt.err)
			e.set("GH_TOKEN", pastedValue, map[string]any{"policy": policyAuto})

			_, err := e.begin(token, []string{argvGH}, "GH_TOKEN")
			require.ErrorIs(t, err, errHookDenied)
			assert.Contains(t, e.uses("GH_TOKEN")[0].Reason, "it gave no answer")
			call := e.beginAsync(e.sessionToken(agt2), []string{argvGH}, "GH_TOKEN")
			e.answer(e.waitAsks(f, 1), secretsapi.AnswerOnce)
			require.NoError(t, done(t, call))
			testutil.Eventually(t, func() bool { return len(e.h.noted()) == 1 }, 5*time.Second)

			e.restart()
			_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
			require.Error(t, err)
			hook.says(`{"decision":"defer"}`)
			_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
			require.NoError(t, err)
			testutil.Eventually(t, func() bool { return !strings.Contains(e.h.stored(), hookFailedPrefix) }, 5*time.Second)
			assert.Len(t, e.h.noted(), 1)
		})
	}
}

func TestHookInputHoldsNoValue(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents(agt1)
	hook := e.hook(`{"decision":"defer","reason":"` + pastedValue + `"}`)
	e.set("GH_TOKEN", pastedValue, map[string]any{"policy": policyAuto})
	_, err := e.begin(e.sessionToken(agt1), []string{argvGH, "--token", pastedValue}, "GH_TOKEN")
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return len(hook.got(secretsapi.HookUsed)) == 1 }, 5*time.Second)

	in := hook.got(secretsapi.HookRequested)[0]
	assert.Equal(t, hookSecret{Name: "GH_TOKEN", Kind: kindEnv, Policy: policyAuto}, in.Secret)
	assert.Equal(t, hookCaller{Kind: callerSession, Session: agt1, Title: "Session 1", Workspace: testWorkspace}, in.Caller)
	assert.Equal(t, argvGH+" --token ‹GH_TOKEN›", in.Target)
	assert.Equal(t, []string{argvGH, "--token", "‹GH_TOKEN›"}, in.Argv)
	assert.Equal(t, []string{"/opt/bin/gh", "/work"}, []string{in.Path, in.Cwd})
	hook.mu.Lock()
	defer hook.mu.Unlock()
	assert.NotContains(t, strings.Join(hook.raw, ""), pastedValue)
	assert.Contains(t, hook.raw[len(hook.raw)-1], `"dropEnv":["GH_TOKEN"]`)
	assert.Equal(t, "‹GH_TOKEN›", e.uses("GH_TOKEN")[0].Reason)
}

func TestObserverEventsFire(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents(agt1)
	hook := e.hook(`{"decision":"defer"}`)
	e.set("GH_TOKEN", pastedValue, map[string]any{"policy": policyAuto, "programs": []string{argvGH}, "allWorkspaces": false, "scope": []string{testWorkspace}})
	token := e.sessionToken(agt1)
	_, err := e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
	_, err = e.begin(token, []string{"curl"}, "GH_TOKEN")
	require.Error(t, err)
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.leak-seen", Via: viaAgents}, secretsapi.LeakArgs{Session: agt1, Workspace: testWorkspace, Surface: secretsapi.SurfaceTranscript, Names: []string{"GH_TOKEN"}}, nil))

	for event, want := range map[string]struct{ topic, mode, decision string }{
		secretsapi.HookUsed:     {secretsapi.TopicUsed, modeRun, decisionAllowed},
		secretsapi.HookDenied:   {secretsapi.TopicDenied, modeRun, decisionRefused},
		secretsapi.HookLeakSeen: {secretsapi.TopicLeak, modeLeak, ""},
	} {
		testutil.Eventually(t, func() bool { return len(hook.got(event)) == 1 }, 5*time.Second)
		in := hook.got(event)[0]
		assert.Equal(t, []string{"GH_TOKEN", want.mode, want.decision}, []string{in.Secret.Name, in.Mode, in.Decision})
		require.Len(t, e.h.topics(want.topic), 1)
		var note secretsapi.Noted
		require.NoError(t, json.Unmarshal(e.h.topics(want.topic)[0], &note))
		assert.Equal(t, secretsapi.Noted{Workspace: testWorkspace, Session: agt1, Secret: "GH_TOKEN", Mode: want.mode, Decision: want.decision}, note)
	}
	require.Len(t, hook.got(secretsapi.HookChanged), 1)
	assert.Equal(t, decisionAdded, hook.got(secretsapi.HookChanged)[0].Decision)
	var forHooks []json.RawMessage
	for _, raw := range e.h.topics(secretsapi.TopicChanged) {
		if secretsapi.ForHooks(raw) {
			forHooks = append(forHooks, raw)
		}
	}
	require.Len(t, forHooks, 1)
	assert.JSONEq(t, `{"values":1,"workspace":"`+testWorkspace+`","secret":"GH_TOKEN","decision":"added"}`, string(forHooks[0]))
}

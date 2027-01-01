package main_test

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestOnlyTheOwnerSeesThatAnAgentAsksForAnotherAgent(t *testing.T) {
	t.Parallel()
	p := startPeople(t)
	raw, _, err := p.h.KV.Get(t.Context(), "@people", "grant.prs_k."+p.ws)
	require.NoError(t, err)
	var admin contract.Grant
	require.NoError(t, json.Unmarshal(raw, &admin))
	admin.Preset, admin.Rights = "", append(admin.Rights, contract.RightAdmin)
	p.change(t, contract.MethodPeopleGrant, contract.GrantSet{PeopleAct: p.act(), Grant: admin})
	id := p.doneSession(t, p.ws)

	ask := func(to func(args, out any) error, args map[string]any) (string, string) {
		var raw json.RawMessage
		require.NoError(t, to(args, &raw))
		var page struct {
			Cursor string `json:"cursor"`
		}
		_ = json.Unmarshal(raw, &page)
		return string(raw), page.Cursor
	}
	readers := map[string]func(args, out any) error{
		"owner": func(args, out any) error { return p.run(t, p.ws, "agents.sessions", args, out) },
		"agent": func(args, out any) error { return p.runAs(t, p.ws, id, "agents.sessions", args, out) },
	}
	lines := map[string]*testutil.ScreenClient{"owner": testutil.NewScreenClient(p.h.Client(t))}
	for name, person := range map[string]string{"guest": "prs_v", "admin": "prs_k"} {
		line := p.guest(t, person)
		lines[name] = line
		readers[name] = func(args, out any) error {
			return line.Call(t.Context(), "command.run", map[string]any{"id": "agents.sessions", "workspaceId": p.ws, "args": args}, out)
		}
	}
	// The pages that the lines open below read the result: that is done before the replies are compared.
	_, err = testutil.NewScreenClient(p.h.Client(t)).Open(t.Context(), p.ws, "agents.session", sdui.Params{"session": id})
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		all, _ := ask(readers["owner"], map[string]any{})
		return !strings.Contains(all, `"unread":true`)
	}, restartWait)
	p.waitSaved(t, p.ws)
	p.restartPlugin(t, p.ws)
	since, before := map[string]string{}, map[string]string{}
	for name, read := range readers {
		_, since[name] = ask(read, map[string]any{"since": ""})
		before[name], _ = ask(read, map[string]any{})
	}

	key := "session/" + p.ws + "/" + id
	// A late save of the running plugin can write over the record, so it is set until a start has read it.
	testutil.Eventually(t, func() bool {
		raw, _, err := p.h.KV.Get(t.Context(), "agents", key)
		require.NoError(t, err)
		var stored map[string]any
		require.NoError(t, json.Unmarshal(raw, &stored))
		stored["handoffAsk"] = map[string]any{"id": "ha_1", "agent": "codex", "note": "NOTE-LEAK", "by": id, "at": "2026-12-29T10:00:00Z"}
		raw, err = json.Marshal(stored)
		require.NoError(t, err)
		require.NoError(t, p.h.KV.Set(t.Context(), "agents", key, raw))
		p.restartPlugin(t, p.ws)
		all, _ := ask(readers["owner"], map[string]any{})
		return strings.Contains(all, "NOTE-LEAK")
	}, restartWait)

	for name, line := range lines {
		page, err := line.Open(t.Context(), p.ws, "agents.session", sdui.Params{"session": id})
		require.NoError(t, err)
		list, err := line.Open(t.Context(), p.ws, "agents.list", nil)
		require.NoError(t, err)
		if name == "owner" {
			assert.Contains(t, string(page.Tree()), "handoffAllow")
			assert.Contains(t, string(list.Tree()), "Hand off to Codex?")
			continue
		}
		assert.NotContains(t, string(page.Tree())+string(list.Tree()), "handoffAllow", name)
		assert.NotContains(t, string(list.Tree()), "Hand off to Codex?", name)
		got, err := page.Act(t.Context(), id+"/handoffAllow", "handoffAllow", map[string]any{"session": id, "id": "ha_1"})
		assert.False(t, err == nil && got.OK, name)
	}

	for name, read := range readers {
		all, _ := ask(read, map[string]any{})
		one, _ := ask(read, map[string]any{"session": id})
		fresh, _ := ask(read, map[string]any{"since": ""})
		changed, _ := ask(read, map[string]any{"since": since[name]})
		if name == "owner" {
			for _, reply := range []string{all, one, fresh, changed} {
				assert.Contains(t, reply, "NOTE-LEAK")
			}
			assert.Contains(t, all, `"needsYou":true`)
			continue
		}
		assert.JSONEq(t, before[name], all, name)
		for _, reply := range []string{all, one, fresh, changed} {
			assert.NotContains(t, reply, "NOTE-LEAK", name)
			assert.NotContains(t, reply, "handoffAsk", name)
		}
		assert.Contains(t, changed, `"sessions":[]`, name)
	}
}

func TestTheOwnersAnswerDecidesOnceIfAnotherAgentGoesOn(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{fakeCodex(t)}, map[string]any{"resume": true, "prompt": []any{}})
	ws := f.workspace(t, newRepo(t))
	parent := f.newSession(t, ws)
	kid := f.newChild(t, ws, parent, map[string]any{"prompt": "a part"}).Session
	f.waitStatus(t, ws, kid, "done")
	ask := func(agent string) (out handedReply) {
		require.NoError(t, f.runAs(t, ws, parent, "agents.handoff", map[string]any{"session": kid, "agent": agent, "note": "go"}, &out))
		require.NotEmpty(t, out.Asked)
		require.Empty(t, out.Session)
		return out
	}
	answer := func(id string, allow bool, out any) error {
		return f.run(t, ws, "agents.handoff-answer", map[string]any{"session": kid, "id": id, "allow": allow}, out)
	}
	told := func(text string) {
		id := f.agentID(t, ws, parent)
		testutil.Eventually(t, func() bool { return len(f.promptsTo(t, id, text)) == 1 }, wait)
	}

	first := ask("codex").Asked
	require.NoError(t, answer(first, false, nil))
	told("did not allow")
	first, second := ask("codex").Asked, ask("codex").Asked
	f.restartPlugin(t, ws)
	require.ErrorContains(t, answer(first, true, nil), "already decided")
	require.Error(t, f.runAs(t, ws, parent, "agents.handoff-answer", map[string]any{"session": kid, "id": second, "allow": true}, nil))
	assert.Equal(t, "done", f.session(t, ws, kid).Status)

	devices := make([]handedReply, 2)
	errs := make([]error, 2)
	var pressed sync.WaitGroup
	for i := range devices {
		pressed.Go(func() { errs[i] = answer(second, true, &devices[i]) })
	}
	pressed.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	assert.Equal(t, devices[0].Session, devices[1].Session)
	assert.Equal(t, "codex", f.session(t, ws, devices[0].Session).Agent)
	require.ErrorContains(t, answer(second, false, nil), "already decided")
	told("allowed the handoff")
}

func TestARequestForTheOwnerKeepsTheSessionsOpen(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{fakeCodex(t), "CLUBMATE_AGENTS_CLOSE_AFTER=3s"}, map[string]any{"resume": true, "prompt": []any{}},
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	ws := f.workspace(t, newRepo(t))
	parent := f.newSession(t, ws)
	kid := f.newChild(t, ws, parent, map[string]any{"prompt": "a part"}).Session
	f.waitStatus(t, ws, kid, "done")
	var out handedReply
	require.NoError(t, f.runAs(t, ws, parent, "agents.handoff", map[string]any{"session": kid, "agent": "codex"}, &out))

	other := f.newSession(t, ws)
	f.prompt(t, ws, other, "nobody waits for this one")
	f.waitStatus(t, ws, other, "closed")
	assert.NotEqual(t, "closed", f.session(t, ws, parent).Status)
	assert.Equal(t, "done", f.session(t, ws, kid).Status)
	require.NoError(t, f.run(t, ws, "agents.handoff-answer", map[string]any{"session": kid, "id": out.Asked, "allow": true}, &out))
	assert.Equal(t, "codex", f.session(t, ws, out.Session).Agent)
}

package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/plugins/internal/agentsapi"
)

type askPeople struct {
	*fixture
	host testutil.RemoteHost
	ws   string
	ops  int
	// guests lets the test process sign people in, as the remote plugin does.
	guests atomic.Bool
}

func startPeople(t *testing.T, dirs ...string) *askPeople {
	t.Helper()
	script := waitingScript()
	script["modes"] = map[string]any{"currentModeId": "default", "availableModes": []map[string]any{{"id": "default", "name": "Manual"}, {"id": "bypassPermissions", "name": "Bypass"}}}
	return startPeopleOn(t, script, dirs...)
}

func startPeopleOn(t *testing.T, script map[string]any, dirs ...string) *askPeople {
	t.Helper()
	p := &askPeople{}
	f := startSeeded(t, nil, script, func(h *testutil.PluginHarness) {
		h.Child = func(int) bool { return p.guests.Load() }
		for id, person := range map[string]contract.Person{"prs_v": {Name: "Vasya", Handle: "vasya", About: "shipping and refunds"}, "prs_k": {Name: "Kolya", Handle: "kolya"}} {
			person.ID, person.State = id, contract.PersonActive
			raw, err := json.Marshal(person)
			require.NoError(t, err)
			require.NoError(t, h.KV.Set(t.Context(), "@people", "person."+id, raw))
		}
	}, dirs...)
	p.fixture, p.host, p.ws = f, testutil.AdmitHost(t, f.h), f.workspace(t, newRepo(t))
	for _, id := range []string{"prs_v", "prs_k"} {
		preset := contract.Presets()[2]
		p.change(t, contract.MethodPeopleGrant, contract.GrantSet{PeopleAct: p.act(), Grant: contract.Grant{Person: id, Workspace: p.ws, Preset: preset.Name, Rights: preset.Rights, Boards: contract.Boards{All: preset.Board}}})
	}
	return p
}

func (p *askPeople) act() contract.PeopleAct {
	p.ops++
	return contract.PeopleAct{By: &contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp, Local: true}, Operation: "operation-" + strings.Repeat("a", p.ops+8)}
}

func (p *askPeople) change(t *testing.T, method string, args any) {
	t.Helper()
	require.NoError(t, p.host.Pipe.Call(t.Context(), method, args, nil))
}

func (p *askPeople) ask(t *testing.T, session, to, text string) (id string, err error) {
	t.Helper()
	var out struct {
		Question string `json:"question"`
	}
	err = p.runAs(t, p.ws, session, "agents.ask-person", map[string]any{"to": to, "text": text}, &out)
	return out.Question, err
}

func (p *askPeople) stored(t *testing.T, id string) agentsapi.Question {
	t.Helper()
	raw, _, err := p.h.KV.Get(t.Context(), "agents", "question/"+id)
	require.NoError(t, err)
	var q agentsapi.Question
	require.NoError(t, json.Unmarshal(raw, &q))
	return q
}

// answered leaves the answer as a plugin leaves it that stops before the delivery.
func (p *askPeople) answered(t *testing.T, id, text string) {
	t.Helper()
	testutil.Eventually(t, func() bool { return p.stored(t, id).Notified }, wait)
	q := p.stored(t, id)
	q.State, q.Answer, q.Ended = agentsapi.QuestionAnswered, text, q.At
	raw, err := json.Marshal(q)
	require.NoError(t, err)
	require.NoError(t, p.h.KV.Set(t.Context(), "agents", "question/"+id, raw))
	p.restartPlugin(t, p.ws)
}

// notes waits for this many notifications of questions, and fails when there are more.
func (p *askPeople) notes(t *testing.T, want int) (out []contract.Notification) {
	t.Helper()
	testutil.WaitEvents(t, p.h.Bus, "notify.posted", func(events []bus.Event) bool {
		out = nil
		for _, ev := range events {
			var n contract.Notification
			if json.Unmarshal(ev.Payload, &n) == nil && n.Kind == "question" {
				out = append(out, n)
			}
		}
		return len(out) >= want
	})
	require.Len(t, out, want)
	return out
}

func (p *askPeople) prompts(t *testing.T, part string) (n int) {
	t.Helper()
	for _, c := range p.calls(t, "session/prompt") {
		if strings.Contains(string(c.Params), part) {
			n++
		}
	}
	return n
}

func TestAnAnswerOfAPersonComesBackAcrossARestartAndAHandoff(t *testing.T) {
	t.Parallel()
	// Without these two no session closes with ifDone.
	p := startPeople(t,
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	session := p.doneSession(t, p.ws)
	require.Equal(t, 1, p.prompts(t, "[Clubmate people]"))
	require.Equal(t, 1, p.prompts(t, "@vasya: shipping and refunds"))

	_, err := p.ask(t, session, "petya", "Hello?")
	require.ErrorContains(t, err, "@kolya, @vasya")
	_, err = p.ask(t, "", "vasya", "Hello?")
	require.Error(t, err, "the owner asks on another page")

	id, err := p.ask(t, session, "@Vasya", "Do we refund shipping?")
	require.NoError(t, err)
	again, err := p.ask(t, session, "vasya", "Do we refund shipping?")
	require.NoError(t, err)
	require.Equal(t, id, again)
	row := p.askRow(t, p.ws, session)
	require.Len(t, row.AskedPeople, 1)
	require.Equal(t, "vasya", row.AskedPeople[0].Handle)
	closed := func(session string) bool {
		var reply struct {
			Closed bool `json:"closed"`
		}
		require.NoError(t, p.run(t, p.ws, "agents.close", map[string]any{"session": session, "ifDone": true}, &reply))
		return reply.Closed
	}
	require.False(t, closed(session), "an open question keeps the session")

	var next struct {
		Session string `json:"session"`
	}
	require.NoError(t, p.run(t, p.ws, "agents.handoff", map[string]any{"session": session}, &next))
	p.waitRecord(t, p.ws, session, "a finished handoff", func(r record) bool { return r.HandoffTo != "" && r.Handing == "" })
	to := p.session(t, p.ws, session).HandoffTo
	p.waitStatus(t, p.ws, to, "done")
	testutil.Eventually(t, func() bool { return len(p.askRow(t, p.ws, to).AskedPeople) == 1 }, wait)

	p.answered(t, id, "Only for damaged goods.")
	testutil.Eventually(t, func() bool { return p.prompts(t, "Only for damaged goods.") == 1 }, wait)
	p.waitStatus(t, p.ws, to, "done")
	p.restartPlugin(t, p.ws)
	assert.Equal(t, 1, p.prompts(t, "Only for damaged goods."))
	assert.Equal(t, 1, p.prompts(t, "This is advice, not an approval of the owner."))
	assert.Equal(t, agentsapi.QuestionClosed, p.stored(t, id).State)
	assert.Empty(t, p.askRow(t, p.ws, to).AskedPeople)
	notes := p.notes(t, 1)
	assert.Equal(t, "Claude asks you", notes[0].Title)
	assert.True(t, closed(to), "the answer lets the session close")
}

func TestARemovedPersonGivesTheQuestionBackAndAClosedSessionTellsTheOwner(t *testing.T) {
	t.Parallel()
	p := startPeople(t)
	open, closed := p.doneSession(t, p.ws), p.doneSession(t, p.ws)
	back, err := p.ask(t, open, "vasya", "Is it yours?")
	require.NoError(t, err)
	late, err := p.ask(t, closed, "kolya", "And this?")
	require.NoError(t, err)

	p.change(t, contract.MethodPeopleRemove, contract.PersonRemove{PeopleAct: p.act(), Person: "prs_v", Workspace: p.ws})
	testutil.Eventually(t, func() bool { return p.stored(t, back).Delivered }, wait)
	assert.Equal(t, agentsapi.QuestionReturned, p.stored(t, back).State)
	testutil.Eventually(t, func() bool { return p.prompts(t, "is no longer here") == 1 }, wait)
	_, err = p.ask(t, open, "vasya", "Still here?")
	require.ErrorContains(t, err, "@kolya")

	require.NoError(t, p.run(t, p.ws, "agents.close", map[string]any{"session": closed}, nil))
	p.answered(t, late, "Yes.")
	testutil.Eventually(t, func() bool { return p.stored(t, late).Delivered }, wait)
	assert.True(t, p.stored(t, late).Unread)
	assert.Zero(t, p.prompts(t, "Yes."))
	notes := p.notes(t, 3)
	assert.Equal(t, "@kolya replied", notes[2].Title)
}

func TestADocOfAQuestionIsOnlyForItsTwoPeople(t *testing.T) {
	t.Parallel()
	p := startPeople(t)
	session := p.doneSession(t, p.ws)
	doc := filepath.Join(p.session(t, p.ws, session).Worktree, "note.md")
	write(t, doc, "# Refunds\n")
	var asked struct {
		Question string `json:"question"`
	}
	ask := func(path string) error {
		return p.runAs(t, p.ws, session, "agents.ask-person", map[string]any{"to": "vasya", "text": "Is this right?", "doc": path}, &asked)
	}
	outside := filepath.Join(t.TempDir(), "other.md")
	write(t, outside, "# Other\n")
	require.ErrorContains(t, ask(outside), "this session's folder")
	require.NoError(t, ask("note.md"))
	read := func(person string) (string, error) {
		var out agentsapi.QuestionDoc
		err := p.h.PluginCallResult(t, "docs", "command.run", map[string]any{"id": "agents.question-doc", "workspaceId": p.ws, "args": agentsapi.QuestionRef{Question: asked.Question, Person: person}}, &out)
		return out.Path, err
	}
	got, err := read("prs_v")
	require.NoError(t, err)
	assert.Equal(t, doc, got)
	_, err = read("prs_k")
	require.ErrorContains(t, err, "no such question")
	p.answered(t, asked.Question, "Yes.")
	_, err = read("prs_v")
	require.ErrorContains(t, err, "no such question")
}

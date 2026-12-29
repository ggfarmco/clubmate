package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func (f *fixture) letIn(t *testing.T, host testutil.RemoteHost, person, workspace string) {
	t.Helper()
	raw, err := json.Marshal(contract.Person{ID: person, Name: person, Handle: person, State: contract.PersonActive})
	require.NoError(t, err)
	require.NoError(t, f.h.KV.Set(t.Context(), "@people", "person."+person, raw))
	act := contract.PeopleAct{By: &contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp}, Operation: "op_" + person}
	require.NoError(t, host.Pipe.Call(t.Context(), contract.MethodPeopleGrant, contract.GrantSet{PeopleAct: act, Grant: contract.Grant{
		Person: person, Workspace: workspace, Preset: contract.PresetObserver, Boards: contract.Boards{All: []string{contract.RightBoardWatch}},
	}}, nil))
}

func TestAGateAsksEachPersonItNamesOnce(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	ws := f.workspace(t, newRepo(t))
	host := testutil.AdmitHost(t, f.h)
	f.letIn(t, host, "prs_a", ws)
	f.letIn(t, host, "prs_b", ws)
	const card = "fc_00000000000000c1"
	set := func(people ...string) {
		entries := []map[string]any{}
		for _, to := range people {
			entries = append(entries, map[string]any{"id": card, "to": to, "title": "#12 Add a login", "text": "Merge?", "kind": agentsapi.DecideGate, "factoryRequest": "fr_1"})
		}
		require.NoError(t, f.h.PluginCall(t, "factory", "command.run", map[string]any{"id": "agents.needs-set", "workspaceId": ws, "args": map[string]any{"home": "factory", "entries": entries}}))
	}
	// told gives what each person got: notifications, ends and the last count.
	type told struct {
		Posted, Ended, Count map[string]int
	}
	read := func() told {
		out := told{map[string]int{}, map[string]int{}, map[string]int{}}
		events, err := f.h.Bus.Read(t.Context(), "notify.posted,agents.changed,"+contract.TopicUINeeds, 0, 1000)
		require.NoError(t, err)
		for _, ev := range events {
			var p struct {
				To, Kind, Session string
				Count             int
			}
			require.NoError(t, json.Unmarshal(ev.Payload, &p))
			switch {
			case ev.Topic == "notify.posted":
				out.Posted[p.To]++
			case ev.Topic == contract.TopicUINeeds:
				out.Count[p.To] = p.Count
			case p.Kind == agentsapi.ChangeResolved && p.Session == card:
				out.Ended[p.To]++
			}
		}
		return out
	}
	until := func(want told) {
		t.Helper()
		testutil.Eventually(t, func() bool { return equalJSON(t, want, read()) }, wait)
	}
	owner := func() (rows []agentsapi.Session) {
		require.NoError(t, f.run(t, ws, "agents.sessions", map[string]any{}, &rows))
		return rows
	}
	none := map[string]int{}

	set("prs_a", "prs_b")
	until(told{map[string]int{"prs_a": 1, "prs_b": 1}, none, map[string]int{"prs_a": 1, "prs_b": 1}})
	require.Empty(t, owner(), "it is not in the list of the owner")

	f.restartPlugin(t, ws)
	set("prs_a", "prs_b")
	set("prs_a", "", "prs_b")
	until(told{map[string]int{"": 1, "prs_a": 1, "prs_b": 1}, none, map[string]int{"prs_a": 1, "prs_b": 1}})
	require.Len(t, owner(), 1)

	set("", "prs_a")
	until(told{map[string]int{"": 1, "prs_a": 1, "prs_b": 1}, map[string]int{"prs_b": 1}, map[string]int{"prs_a": 1, "prs_b": 0}})
	require.Len(t, owner(), 1)
}

func TestAGuestSeesNothingThatWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	p := startPeople(t)
	waiting := p.asks(t, p.ws, "run tests", "waiting")
	other, err := p.h.Svc.CreateWorkspace(t.Context(), "Otherspace", []string{newRepo(t)})
	require.NoError(t, err)
	p.subscribe(t, other.ID)
	for ws, title := range map[string]string{p.ws: "#12 Hidden card", other.ID: "#13 Far card"} {
		entry := map[string]any{"id": "fc_00000000000000" + title[1:3], "title": title, "text": "Merge it?", "label": "Hidden board", "kind": agentsapi.DecideGate, "factoryRequest": "fr_" + title[1:3]}
		require.NoError(t, p.h.PluginCall(t, "factory", "command.run", map[string]any{"id": "agents.needs-set", "workspaceId": ws, "args": map[string]any{"home": "factory", "entries": []any{entry}}}))
	}
	owner, guest := p.h.ScreenClient(t), p.guest(t, "prs_v")
	open := func(c *testutil.ScreenClient, route string) *testutil.OpenScreen {
		t.Helper()
		s, err := c.Open(t.Context(), p.ws, route, nil)
		require.NoError(t, err)
		return s
	}
	mine := open(owner, "agents.list")
	mine.Wait(t, shows("Hidden card"))
	flow := open(owner, "agents.decide")
	flow.Wait(t, shows("Otherspace"))

	list, step := open(guest, "agents.list"), open(guest, "agents.decide")
	list.Wait(t, shows(waiting))
	step.Wait(t, shows("option/allow"))
	for _, tree := range []string{string(list.Tree()), string(step.Tree())} {
		for _, words := range []string{"Hidden", "Far card", "Otherspace", "fc_", "fr_", other.ID, "away"} {
			require.NotContains(t, tree, words)
		}
	}
	card := sdui.Params{"item": "fr_12"}
	_, err = guest.Open(t.Context(), p.ws, "agents.decide", card)
	require.Error(t, err)
	_, err = owner.Open(t.Context(), p.ws, "agents.decide", card)
	require.NoError(t, err)
	_, err = guest.Open(t.Context(), p.ws, "agents.away.page", nil)
	require.Error(t, err)
	open(owner, "agents.away.page")
	var rows []agentsapi.Session
	require.NoError(t, guest.Call(t.Context(), "command.run", map[string]any{"id": "agents.sessions", "workspaceId": p.ws, "args": map[string]any{}}, &rows))
	require.Len(t, rows, 1)
	require.Equal(t, waiting, rows[0].ID)
	require.NoError(t, p.run(t, p.ws, "agents.sessions", map[string]any{}, &rows))
	require.Len(t, rows, 2)
}

func equalJSON(t *testing.T, a, b any) bool {
	t.Helper()
	x, err := json.Marshal(a)
	require.NoError(t, err)
	y, err := json.Marshal(b)
	require.NoError(t, err)
	return string(x) == string(y)
}

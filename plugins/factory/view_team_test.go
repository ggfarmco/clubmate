package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestTeamRowsNameTheRoleTheAgentAndTheGates(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}})
	e.agent(agentWriteArgs{Name: "Codex QA", Roles: []string{"QA"}, Runtime: new(runtimeCodex)})
	id := kindTeam + ":" + b.ID

	rows := listItems(t, e.a.pageTree(t.Context(), testWS, id), id+"/roles")

	details := map[string]string{}
	for _, r := range rows {
		details[r.Label] = r.Detail
	}
	assert.Equal(t, "Dev · agent · Claude", details["Developer"])
	assert.Equal(t, "Codex QA · agent · Codex", details["QA"])
	assert.Equal(t, "empty · fill it", details["Analyst"])
	assert.Equal(t, "you decide · no fallback · final", details["Requester gate"])
	assert.Equal(t, "you decide · if you are away or silent 60 min → Fable (model)", details["Architect gate"])
}

func TestTeamFillsAnEmptyRole(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := kindTeam + ":" + b.ID
	e.show(id)

	_, err := e.event(id, actionTeamRow, fillPrefix+"analyst")
	require.NoError(t, err)
	tree, _ := e.ui.tree(viewSlot(id))
	assert.Contains(t, treeJSON(t, tree), "Fill Analyst")
	_, err = e.event(id, actionFill, map[string]string{id + "/form/filler": string(userLocal)})
	require.NoError(t, err)

	got, _ := e.a.store.board(testWS, b.ID)
	role, _ := roleOf(got, "analyst")
	assert.Equal(t, userLocal, role.Filler)
	assert.Equal(t, pageForm{}, e.a.form(testWS, id))
}

func TestTeamNewRoleOpensTheBoardWriterOfTheBoard(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := kindTeam + ":" + b.ID
	e.show(id)

	_, err := e.event(id, actionKey, "r")
	require.NoError(t, err)

	starts := e.starts(1)
	assert.Equal(t, writerTitle+b.Title, starts[0].Title)
	assert.Contains(t, starts[0].Prompt, newRoleText)
	assert.Equal(t, []string{starts[0].Run}, e.fx.Opened())
}

func TestTeamMakesAnAgentWithAPromptForARole(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := kindTeam + ":" + b.ID
	e.show(id)
	_, err := e.event(id, actionTeamRow, fillPrefix+"analyst")
	require.NoError(t, err)
	_, err = e.event(id, actionFill, map[string]string{id + "/form/filler": string(userLocal)})
	require.NoError(t, err)
	_, err = e.event(id, actionTeamRow, fillPrefix+"analyst")
	require.NoError(t, err)

	_, err = e.event(id, actionAgentFor, nil)
	require.NoError(t, err)
	tree, _ := e.ui.tree(viewSlot(id))
	assert.Contains(t, treeJSON(t, tree), "New agent for Analyst")
	_, err = e.event(id, actionMake, map[string]string{id + "/form/name": "Ana", id + "/form/roles": "Analyst", id + "/form/instructions": "You read each idea as the person who asked."})
	require.NoError(t, err)

	agents := e.a.store.agents(testWS)
	require.Len(t, agents, 1)
	assert.Equal(t, "You read each idea as the person who asked.", agents[0].Instructions)
	got, _ := e.a.store.board(testWS, b.ID)
	role, _ := roleOf(got, "analyst")
	assert.Equal(t, Address(addrAgent+":"+agents[0].ID), role.Filler)
}

func TestFillListsTheRolesAgentsFirstAndModelsByShortName(t *testing.T) {
	r := RuntimeInfo{Name: runtimeClaude, Usable: true, Models: []string{"default", "opus", "claude-opus-4-7", "fable", "claude-fable-5"}}
	assert.Equal(t, []string{"default", "opus", "fable"}, pickerModels(r))
	assert.Equal(t, []string{"gpt-5.5", "gpt-5.5-mini"}, pickerModels(RuntimeInfo{Models: []string{"gpt-5.5", "gpt-5.5-mini"}}))

	e := newScreenEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}})
	e.agent(agentWriteArgs{Name: "Ana", Roles: []string{"Analyst"}})
	role, _ := roleOf(b, "analyst")
	labels := []string{}
	for _, o := range e.a.fillerOptions(testWS, role) {
		labels = append(labels, o.Label)
	}
	require.GreaterOrEqual(t, len(labels), 3)
	assert.Equal(t, []string{"You", "Ana · agent", "Dev · agent · Developer"}, labels[:3])
}

func TestTeamShowsTheBlockedCardsOfARole(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c := e.card(b, "merge", "Ship it", time.Now())
	e.card(b, "merge", "Next", time.Now())
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.State = stateBlocked; return nil })
	require.NoError(t, err)
	id := kindTeam + ":" + b.ID

	for _, r := range listItems(t, e.a.pageTree(t.Context(), testWS, id), id+"/roles") {
		if r.ID == fillPrefix+"requester" {
			assert.Equal(t, sdui.ItemCell{Text: "1 blocked", Detail: "#1 at Merge · 1 queued", Tone: "danger"}, r.Cells[1])
			return
		}
	}
	t.Fatal("no Requester row")
}

func TestFillFormNamesAModelByItsLabel(t *testing.T) {
	e := newScreenEnv(t)
	labels := e.a.fillerOptions(testWS, Role{ID: "qa", Title: "QA", Filler: "model:claude/opus"})
	assert.Equal(t, "Opus (model) · not on this Mac now", labels[len(labels)-1].Label)
}

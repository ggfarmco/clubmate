package main

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const bareClaude = Address("model:claude/default")

func (e *screenEnv) teamRow(board, row string) sdui.Item {
	id := teamPage(board)
	for _, r := range listItems(e.t, e.a.pageTreeFor(e.t.Context(), testWS, id, true), id+"/roles") {
		if r.ID == row {
			return r
		}
	}
	require.Fail(e.t, "no row "+row)
	return sdui.Item{}
}

func (e *screenEnv) quietBoard() Board {
	b, err := e.a.store.mutateBoard(e.t.Context(), testWS, e.board().ID, func(b *Board) error { b.Live = false; return nil })
	require.NoError(e.t, err)
	return b
}

func (e *screenEnv) claimed(c Card, who Address, state string) {
	require.NoError(e.t, e.a.store.setClaimLocked(e.t.Context(), testWS, claim{Card: c.ID, Step: c.Step, Agent: who, Run: "fs_" + c.ID, Started: true}))
	e.inState(c, state, "")
}

func (e *screenEnv) inState(c Card, state, why string) {
	_, err := e.a.store.mutateCard(e.t.Context(), testWS, c.ID, func(c *Card) error { c.State, c.Why = state, why; return nil })
	require.NoError(e.t, err)
}

func (e *screenEnv) do(id, action string, value any) {
	_, err := e.event(id, action, value)
	require.NoError(e.t, err)
}

func TestTeamPutsACardBesideTheAgentThatHasIt(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	one, two := e.developer("Dev-1"), e.developer("Dev-2")
	e.claimed(e.card(b, "dev", "Add a login", time.Now()), two.address(), stateWorking)
	e.inState(e.card(b, "dev", "Broken", time.Now()), stateBlocked, "Checks failed twice")
	for _, title := range []string{"a", "b", "c", "d"} {
		e.card(b, "dev", title, time.Now())
	}
	e.card(b, "qa", "Nobody checks it", time.Now())

	assert.Empty(t, e.teamRow(b.ID, roleRowPrefix+"developer:"+one.ID).Grid.Now)
	assert.Equal(t, []sdui.GridNow{{Text: "Working on #1", Detail: "Add a login", Icon: iconWork, Tone: toneAccent}}, e.teamRow(b.ID, roleRowPrefix+"developer:"+two.ID).Grid.Now)
	assert.Equal(t, "#2 blocked · Checks failed twice", e.teamRow(b.ID, "cards:developer:2").Caption)
	assert.Equal(t, "4 cards in line · #3, #4, #5 and 1 more", e.teamRow(b.ID, "cards:developer:line").Caption)
	assert.Equal(t, "#7 is waiting for someone to take this role", e.teamRow(b.ID, "cards:qa:line").Caption)
	assert.Equal(t, toneWarning, e.teamRow(b.ID, "nobody:qa").Tone)
	assert.Equal(t, "You give final approval · No fallback", e.teamRow(b.ID, "gate:merge").Detail)
	assert.Equal(t, "You approve architecture changes · Fable (model) decides if you are away or silent for 60 min", e.teamRow(b.ID, "gate:architect").Detail)
}

func TestTeamSaysThatACardLandsOrIsDecidedAndNotThatItWaits(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	landing := e.card(b, "merge", "Add a login", time.Now())
	decided := e.card(b, "architect", "Split the store", time.Now())
	lost := e.card(b, "architect", "Lost its run", time.Now())
	_, err := e.a.store.mutateCard(t.Context(), testWS, landing.ID, func(c *Card) error {
		c.State, c.Landing = stateWorking, &Landing{Go: true, Asked: true}
		return nil
	})
	require.NoError(t, err)
	_, _, err = e.a.store.mutateGate(t.Context(), testWS, decided.ID, func(c *Card, put func(Request) Request) error {
		c.State = stateWorking
		put(Request{Step: "architect", Kind: requestGate, To: "model:claude/fable", Decider: userLocal, Created: time.Now()})
		return nil
	})
	require.NoError(t, err)
	e.inState(lost, stateWorking, "")

	assert.Equal(t, "Landing #1 · Add a login", e.teamRow(b.ID, "cards:requester:1").Caption)
	assert.Equal(t, "Fable (model) decides on #2 · Split the store", e.teamRow(b.ID, "cards:architect:2").Caption)
	assert.Equal(t, "#3 is waiting for someone to take this role", e.teamRow(b.ID, "cards:architect:line").Caption)
}

func TestTeamAssignsTheFreeAgentInPlaceOfAModel(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	ana := e.agent(agentWriteArgs{Name: "Analyst", Roles: []string{"Analyst"}})
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "analyst", Filler: bareClaude}))
	e.claimed(e.card(b, "analyst", "Shape it", time.Now()), bareClaude, stateWorking)
	model, assign := "worker:analyst:"+string(bareClaude), assignPrefix+"analyst:"+ana.ID+":"+string(bareClaude)
	id := teamPage(b.ID)

	assert.Equal(t, "Claude (model)", e.teamRow(b.ID, model).Label)
	free := e.teamRow(b.ID, roleRowPrefix+"analyst:"+ana.ID)
	assert.Equal(t, []string{"Analyst (agent)", leadAvailable, textNoNotes}, []string{free.Grid.Label, free.Grid.Lead, free.Grid.Detail})
	assert.Equal(t, "Assign Analyst (agent)", e.teamRow(b.ID, assign).Label)

	e.do(id, actionTeamRow, assign)

	assert.Equal(t, &[]string{ana.ID}, e.storedRole(b.ID, "analyst").Agents)
	assert.Equal(t, []sdui.GridNow{{Text: "Takes new cards"}}, e.teamRow(b.ID, roleRowPrefix+"analyst:"+ana.ID).Grid.Now)
	before := e.teamRow(b.ID, model)
	assert.Equal(t, leadPrevious, before.Grid.Lead)
	assert.Equal(t, "Finishing #1 · Shape it", before.Caption)

	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "analyst", Filler: userLocal}))
	_, err := e.event(id, actionTeamRow, assign)
	assert.ErrorIs(t, err, errRoleChanged, "an old screen does not overwrite a newer choice")
	assert.Equal(t, userLocal, e.storedRole(b.ID, "analyst").Filler)
}

func TestTeamSaysWhyAnAgentHasNoRoleHere(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	e.developer("Dev-1")
	other, err := e.a.store.addBoard(t.Context(), testWS, func() Board { b := developmentBoard(); b.Title = "Shop"; return b }())
	require.NoError(t, err)
	dev := e.developer("Dev-2")
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "developer", Agents: &[]string{e.a.store.agents(testWS)[0].ID}}))
	notes := e.agent(agentWriteArgs{Name: "Release notes", Roles: []string{"Writer"}})

	assert.Equal(t, "Not assigned to Developer on this board", e.teamRow(b.ID, agentPage(dev.ID, b.ID)).Caption)
	assert.Equal(t, "No matching role on this board", e.teamRow(b.ID, agentPage(notes.ID, b.ID)).Caption)

	e.claimed(e.card(other, "dev", "Pay", time.Now()), dev.address(), stateWorking)
	assert.Equal(t, "Working on #1 on Shop", e.teamRow(b.ID, agentPage(dev.ID, b.ID)).Caption)
}

func TestRoleFormWritesTheWholeSetOnApply(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	one, two := e.developer("Dev-1"), e.developer("Dev-2")
	e.claimed(e.card(b, "dev", "Add a login", time.Now()), one.address(), stateWorking)
	id := teamPage(b.ID)
	e.show(id)
	shown := func() string {
		tree, _ := e.ui.tree(viewSlot(id))
		return treeJSON(t, tree)
	}

	e.do(id, actionTeamRow, fillPrefix+"developer")
	assert.Contains(t, shown(), "Dev-1 and Dev-2 have this role on Dev.")
	assert.Equal(t, true, nodeByID(t, e.ui.trees[viewSlot(id)], id+"/form/apply").Props["disabled"], "nothing differs yet")
	e.do(id, actionChoose, string(one.address()))
	assert.Contains(t, shown(), "Only Dev-2 will take new cards.")
	assert.Contains(t, shown(), "Dev-1 will finish its step on #1. Other boards stay the same.")
	assert.Nil(t, e.storedRole(b.ID, "developer").Agents, "only Apply writes")
	e.do(id, actionApply, nil)
	assert.Equal(t, &[]string{two.ID}, e.storedRole(b.ID, "developer").Agents, "the first change of an untouched role stores the exact set")
	assert.Equal(t, pageForm{}, e.a.form(testWS, id))

	e.do(id, actionTeamRow, fillPrefix+"developer")
	e.do(id, actionChoose, string(two.address()))
	others := listItems(t, e.ui.trees[viewSlot(id)], id+"/form/others")
	assert.Equal(t, "largecircle.fill.circle", others[len(others)-1].Icon, "the last uncheck picks Leave unassigned")
	e.do(id, actionChoose, string(userLocal))
	e.do(id, actionApply, nil)
	assert.Equal(t, Role{ID: "developer", Title: "Developer", Filler: userLocal}, e.storedRole(b.ID, "developer"))
}

func TestRoleFormAsksAgainWhenTheRoleChanged(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	one, two := e.developer("Dev-1"), e.developer("Dev-2")
	id := teamPage(b.ID)
	e.show(id)
	e.do(id, actionTeamRow, fillPrefix+"developer")
	e.do(id, actionChoose, string(one.address()))

	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "developer", Filler: userLocal}))
	e.do(id, actionApply, nil)

	assert.Equal(t, userLocal, e.storedRole(b.ID, "developer").Filler)
	tree, _ := e.ui.tree(viewSlot(id))
	assert.Contains(t, treeJSON(t, tree), "The role changed in the meantime")
	e.do(id, actionChoose, string(two.address()))
	e.do(id, actionApply, nil)
	assert.Equal(t, &[]string{two.ID}, e.storedRole(b.ID, "developer").Agents)
}

func TestNewAgentForARoleComesBackCheckedAndNotYetOnTheRole(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "analyst", Filler: userLocal}))
	id := teamPage(b.ID)
	e.show(id)
	e.do(id, actionTeamRow, fillPrefix+"analyst")
	e.do(id, actionChoose, choiceNewAgent)
	tree, _ := e.ui.tree(viewSlot(id))
	assert.Contains(t, treeJSON(t, tree), "New agent for Analyst")

	e.do(id, actionMake, map[string]string{id + "/form/name": "Ana", id + "/form/roles": "Analyst", id + "/form/instructions": "You read each idea as the person who asked."})

	agents := e.a.store.agents(testWS)
	require.Len(t, agents, 1)
	assert.Equal(t, "You read each idea as the person who asked.", agents[0].Instructions)
	assert.Equal(t, []Address{agents[0].address()}, e.a.form(testWS, id).Draft)
	assert.Equal(t, userLocal, e.storedRole(b.ID, "analyst").Filler)
	e.do(id, actionApply, nil)
	assert.Equal(t, &[]string{agents[0].ID}, e.storedRole(b.ID, "analyst").Agents)
}

func TestNewAgentWaitsForApplyOnARoleThatGoesByProfile(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	one := e.developer("Dev-1")
	id := teamPage(b.ID)
	e.do(id, actionTeamRow, fillPrefix+"developer")
	e.do(id, actionKey, "n")
	fields := map[string]string{id + "/form/name": "", id + "/form/roles": "Developer"}
	_, err := e.event(id, actionMake, fields)
	require.ErrorIs(t, err, errAgentName)
	assert.Nil(t, e.storedRole(b.ID, "developer").Agents, "a refused agent does not change the role")

	fields[id+"/form/name"] = "Dev-9"
	e.do(id, actionMake, fields)

	made := e.a.store.agents(testWS)[1]
	assert.Equal(t, []Address{one.address(), made.address()}, e.a.form(testWS, id).Draft)
	assert.Equal(t, []Address{one.address()}, e.a.workers(testWS, e.storedRole(b.ID, "developer")))
	e.do(id, actionApply, nil)
	assert.Equal(t, []Address{one.address(), made.address()}, e.a.workers(testWS, e.storedRole(b.ID, "developer")))
}

func TestNewAgentKeepsTheOpenDraft(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	one := e.developer("Dev-1")
	id := teamPage(b.ID)
	for _, ask := range []func(){func() { e.do(id, actionKey, "n") }, func() { e.do(id, actionNewAgent, nil) }} {
		e.do(id, actionTeamRow, fillPrefix+"developer")
		e.do(id, actionChoose, string(one.address()))
		ask()
		ask()
		e.do(id, actionCloseForm, nil)

		f := e.a.form(testWS, id)
		assert.Equal(t, formFill, f.Kind)
		assert.Empty(t, f.Draft)
		e.do(id, actionCloseForm, nil)
	}
}

func TestPhoneChangesARoleOnItsOwnPage(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	one := e.developer("Dev-1")
	team, role := teamPage(b.ID), rolePage(b.ID, "developer")
	e.do(team, actionTeamRow, fillPrefix+"developer")
	e.do(team, actionChoose, string(one.address()))

	out, err := e.phoneEvent(team, actionTeamRow, fillPrefix+"developer")
	require.NoError(t, err)
	assert.Equal(t, openPage(role), out)
	page := e.a.pageTree(t.Context(), testWS, role)
	assert.Equal(t, "checkmark.square.fill", listItems(t, page, role+"/form/agents")[1].Icon, "the Mac's draft is not the phone's")
	assert.NotContains(t, treeJSON(t, e.a.pageTree(t.Context(), testWS, team)), "/form/", "the phone's Team page does not draw the Mac's form")

	_, err = e.phoneEvent(role, actionChoose, string(userLocal))
	require.NoError(t, err)
	e.a.pageClosed(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Params: sdui.Params{pageParam: role}})
	assert.Equal(t, pageForm{}, e.a.form(testWS, role), "a closed page drops its draft")

	_, err = e.phoneEvent(role, actionChoose, string(userLocal))
	require.NoError(t, err)
	out, err = e.phoneEvent(role, actionApply, nil)
	require.NoError(t, err)
	assert.Equal(t, replacePage(team), out)
	assert.Equal(t, userLocal, e.storedRole(b.ID, "developer").Filler)
}

func TestTeamKeysMoveOverTheTargetsOfThePage(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	dev := e.developer("Dev-1")
	id := teamPage(b.ID)
	e.show(id)
	focus := func() any {
		return nodeByID(t, e.ui.trees[viewSlot(id)], id+"/roles").Props["focus"]
	}
	require.Equal(t, fillPrefix+"requester", focus())

	for range 4 {
		e.do(id, actionKey, "j")
	}
	assert.Equal(t, roleRowPrefix+"developer:"+dev.ID, focus(), "rows without an action are skipped")
	e.do(id, actionKey, "c")
	assert.Equal(t, "developer", e.a.form(testWS, id).Step)
	e.do(id, actionKey, "return")
	assert.Empty(t, e.a.form(testWS, id).Draft, "↩ takes the checked agent off")
	e.do(id, actionKey, "esc")
	assert.Equal(t, fillPrefix+"developer", focus())

	phone := e.a.pageTree(t.Context(), testWS, id)
	assert.NotContains(t, nodeByID(t, phone, id+"/roles").Props, "focus")
	assert.NotContains(t, nodeByID(t, phone, id+"/"+keysNode).Props["keys"], "return")
}

func TestTeamNewRoleOpensTheBoardWriterOfTheBoard(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	id := teamPage(b.ID)
	e.show(id)

	e.do(id, actionKey, "r")

	starts := e.starts(1)
	assert.Equal(t, writerTitle+b.Title, starts[0].Title)
	assert.Contains(t, starts[0].Prompt, newRoleText)
	assert.Equal(t, []string{starts[0].Run}, e.fx.Opened())
}

func TestRoleFormFoldsOtherAgentsAndModels(t *testing.T) {
	r := RuntimeInfo{Name: runtimeClaude, Usable: true, Models: []string{"default", "opus", "claude-opus-4-7", "fable", "claude-fable-5"}}
	assert.Equal(t, []string{"default", "opus", "fable"}, pickerModels(r))
	assert.Equal(t, []string{"gpt-5.5", "gpt-5.5-mini"}, pickerModels(RuntimeInfo{Models: []string{"gpt-5.5", "gpt-5.5-mini"}}))

	e := newScreenEnv(t)
	e.a.ui.pages(testWS).runtimes = []RuntimeInfo{r}
	for _, name := range []string{"Ana", "Bea", "Cid", "Dan"} {
		e.agent(agentWriteArgs{Name: name, Roles: []string{"QA"}})
	}
	dev := e.developer("Zed")
	role := Role{ID: "developer", Title: "Developer", Filler: "model:codex/gone"}
	f := e.a.roleForm(testWS, role)
	labels := func(items []sdui.Item) string {
		var out []string
		for _, it := range items {
			out = append(out, it.Label)
		}
		return strings.Join(out, ", ")
	}
	d := e.a.draftOf(testWS, role, f)

	assert.Equal(t, "Project agents, Zed, Ana, Bea, Show 2 more agents, New agent for Developer…", labels(e.a.agentChoices(testWS, d, f)))
	assert.Equal(t, "Other choices, You, Gone (model), Claude (model), More models…, Leave unassigned", labels(e.a.otherChoices(testWS, d, f)))
	f.choose(choiceMoreAgents)
	f.choose(choiceMoreModels)
	f.choose(string(dev.address()))
	d = e.a.draftOf(testWS, role, f)
	assert.Equal(t, "Project agents, Zed, Ana, Bea, Cid, Dan, Show fewer agents, New agent for Developer…", labels(e.a.agentChoices(testWS, d, f)))
	assert.Equal(t, "Other choices, You, Gone (model), Claude (model), Opus (model), Fable (model), Fewer models, Leave unassigned", labels(e.a.otherChoices(testWS, d, f)))
	assert.Equal(t, []Address{dev.address()}, d.draft, "an agent takes the place of a model")
	gone := func() string { return e.a.otherChoices(testWS, d, f)[2].Detail }
	assert.Equal(t, "Not on this Mac now", gone())
	e.a.ui.pages(testWS).runtimes = nil
	assert.Equal(t, textBareModel, gone(), "with no list of models nobody knows that")
}

func TestStepWordsDropOnlyTheNameOfTheWorker(t *testing.T) {
	r := Role{ID: "analyst", Title: "Analyst"}
	steps := []Step{{Title: "Analyst"}, {Title: "Analyst: plan"}, {Title: "2nd Analyst: argue the plan"}, {Title: "Analyst check: done as expected"}}

	assert.Equal(t, []string{"Plan", "Argue the plan", "Analyst check: done as expected"}, stepWords(r, steps))
}

package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func optionValues(t *testing.T, tree sdui.Node, id string) []string {
	t.Helper()
	var out []string
	for _, o := range nodeByID(t, tree, id).Props["options"].([]sdui.Option) {
		out = append(out, o.Value)
	}
	return out
}

func TestProfileOffersOnlyTheRuntimesModels(t *testing.T) {
	e := newScreenEnv(t)
	e.fx.Set(func(f *fakeExecutor) {
		f.Rts = []RuntimeInfo{
			{Name: runtimeClaude, Models: []string{"opus", "sonnet"}, Efforts: []string{"low", "high"}, Default: "opus", Usable: true},
			{Name: runtimeCodex, Models: []string{"gpt-5"}, Efforts: []string{"medium"}, Default: "gpt-5", Usable: false, Why: "codex is not signed in"},
		}
	})
	ag := e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, Runtime: new(runtimeCodex), Model: new("gpt-5")})
	id := agentPage(ag.ID, "")
	e.show(id)

	_, err := e.event(id, actionEditOpen, nil)
	require.NoError(t, err)
	tree, _ := e.ui.tree(viewSlot(id))
	assert.Equal(t, []string{"", "gpt-5"}, optionValues(t, tree, id+"/form/model"))
	assert.Equal(t, []string{"", "medium"}, optionValues(t, tree, id+"/form/effort"))
	assert.Equal(t, []string{"claude", "codex"}, optionValues(t, tree, id+"/form/runtime"))
	assert.Contains(t, treeJSON(t, tree), "Codex cannot run here: codex is not signed in")

	_, err = e.event(id, actionPickRuntime, runtimeClaude)
	require.NoError(t, err)
	tree, _ = e.ui.tree(viewSlot(id))
	assert.Equal(t, []string{"", "opus", "sonnet"}, optionValues(t, tree, id+"/form/model"))
	assert.NotContains(t, treeJSON(t, tree), "Codex cannot run here")
}

func TestRetroNotesShowNewWithUndoAndTheirTranscript(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	c := e.card(b, "done", "Pick a store", time.Now())
	run := e.startRetro(dev, c)
	e.fx.Set(func(f *fakeExecutor) {
		f.Links[run] = Link{Session: "agt_" + run, Mac: sdui.Action{Do: sdui.DoEvent, Action: actionRevealSession, Value: run}}
	})
	_, err := e.applyRetro(run, retroApplyArgs{Agent: dev.ID, Card: c.ID, Add: []string{"run the linter first", "keep commits small"}})
	require.NoError(t, err)
	e.addNote(dev.ID, "ask before deleting")
	id := agentPage(dev.ID, b.ID)
	e.show(id)

	tree, _ := e.ui.tree(viewSlot(id))
	byText := map[string]sdui.Item{}
	for _, it := range listItems(t, tree, id+"/notes") {
		byText[it.Label] = it
	}
	linter := byText["run the linter first"]
	assert.Equal(t, "new", linter.Detail)
	assert.Contains(t, linter.Caption, "retro #1")
	assert.Empty(t, byText["ask before deleting"].Detail)

	_, err = e.event(id, actionNoteTranscript, linter.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{run}, e.fx.Opens)

	_, err = e.event(id, actionNoteUndo, map[string]string{"cursor": linter.ID})
	require.NoError(t, err)
	_, err = e.event(id, actionNoteAccept, byText["keep commits small"].ID)
	require.NoError(t, err)
	var texts []string
	for _, n := range e.memory(dev.ID) {
		assert.False(t, n.New)
		texts = append(texts, n.Text)
	}
	assert.ElementsMatch(t, []string{"keep commits small", "ask before deleting"}, texts)
}

func TestAgentCannotMoveAnAgentWithFallbacksOntoALiveBoard(t *testing.T) {
	e := newScreenEnv(t)
	e.board()
	fallbacks := []string{"question=user:local"}
	made := e.agent(agentWriteArgs{Name: "Spare", Roles: []string{"Spare"}, Fallbacks: &fallbacks})

	args := agentWriteArgs{Agent: made.ID, Name: "Spare", Roles: []string{"Developer"}}
	_, err := agentWriteCommand(e.a, t.Context(), agentCmd(args), args)

	assert.ErrorIs(t, err, errFallbackLive)
	got, _ := e.a.store.agent(testWS, made.ID)
	assert.Equal(t, []string{"Spare"}, got.Roles)
	_, err = agentWriteCommand(e.a, t.Context(), userCmd(args), args)
	assert.NoError(t, err)
}

func TestAgentWriteFallbacksAreCheckedAndUserOnlyOnALiveBoard(t *testing.T) {
	e := newScreenEnv(t)
	e.board()
	dev := e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}})
	set := func(cmd func(any) (any, error), list ...string) error {
		_, err := cmd(agentWriteArgs{Agent: dev.ID, Name: "Dev", Roles: []string{"Developer"}, Fallbacks: &list})
		return err
	}
	asUser := func(args any) (any, error) {
		return agentWriteCommand(e.a, t.Context(), userCmd(args), args.(agentWriteArgs))
	}
	asAgent := func(args any) (any, error) {
		return agentWriteCommand(e.a, t.Context(), agentCmd(args), args.(agentWriteArgs))
	}

	require.NoError(t, set(asUser, "question=model:fable"))
	got, _ := e.a.store.agent(testWS, dev.ID)
	assert.Equal(t, map[string]Address{"question": "model:fable"}, got.Fallbacks)
	assert.Error(t, set(asUser, "question=agent:fa_missing"))
	assert.Error(t, set(asUser, "later=user:local"))
	assert.EqualError(t, set(asAgent, "question=user:local"), errFallbackLive.Error())

	require.NoError(t, set(asUser, "question="))
	got, _ = e.a.store.agent(testWS, dev.ID)
	assert.Empty(t, got.Fallbacks)
}

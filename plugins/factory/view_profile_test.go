package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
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
	page := treeJSON(t, tree)
	assert.Contains(t, page, "from the retro on #1")
	assert.Contains(t, page, "U undo the new note")
	items := listItems(t, tree, id+"/notes")
	require.Len(t, items, 1)
	assert.Equal(t, "ask before deleting", items[0].Label)
	noteID := map[string]string{}
	for _, n := range e.memory(dev.ID) {
		noteID[n.Text] = n.ID
	}
	press := func(suffix, action, text string) {
		t.Helper()
		_, err := e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(id), NodeID: nodeByID(t, tree, id+suffix+noteID[text]).ID, Action: action})
		require.NoError(t, err)
	}

	press(transcriptSuffix, actionNoteTranscript, "run the linter first")
	assert.Equal(t, []string{run}, e.fx.Opens)

	press(keepSuffix, actionNoteAccept, "keep commits small")
	_, err = e.event(id, actionKey, "u")
	require.NoError(t, err)
	var texts []string
	for _, n := range e.memory(dev.ID) {
		assert.False(t, n.New)
		texts = append(texts, n.Text)
	}
	assert.ElementsMatch(t, []string{"keep commits small", "ask before deleting"}, texts)
}

func TestMarkAllReadKeepsEveryNoteAndClearsItsMark(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	c := e.card(b, "done", "Pick a store", time.Now())
	old := e.addNote(dev.ID, "old fact")
	run := e.startRetro(dev, c)
	_, err := e.applyRetro(run, retroApplyArgs{Agent: dev.ID, Card: c.ID, Add: []string{"new fact"}, Change: []string{old.ID + "|updated fact"}})
	require.NoError(t, err)
	id := agentPage(dev.ID, b.ID)
	e.show(id)
	tree, _ := e.ui.tree(viewSlot(id))

	_, err = e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(id), NodeID: nodeByID(t, tree, id+"/read-all").ID, Action: actionNotesAccept})
	require.NoError(t, err)

	var texts []string
	for _, n := range e.memory(dev.ID) {
		assert.False(t, freshNote(n))
		texts = append(texts, n.Text)
	}
	assert.ElementsMatch(t, []string{"updated fact", "new fact"}, texts)
	_, err = e.event(id, actionKey, "m")
	assert.NoError(t, err)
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

func TestInstructionsMarkToolsAndMentionsAndKeepTheLines(t *testing.T) {
	got := prose("Read factory_card first.\nAsk @Архитектор, not `factory_verdict @x` or docs/a_b.md")

	assert.Equal(t, "Read `factory_card` first.\nAsk **@Архитектор**, not `factory_verdict @x` or docs/a_b.md", got)
}

package main

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func (e *screenEnv) tap(shown, node, action string, value any) (any, error) {
	raw, err := json.Marshal(value)
	require.NoError(e.t, err)
	return e.a.uiEvent(e.t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: shown}, NodeID: node, Action: action, Value: raw})
}

func (e *screenEnv) followWithFinalGate(b Board) {
	_, err := e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error {
		for i, m := range b.Moves {
			if m.From == "architect" && !m.Back {
				b.Moves[i].To = "merge"
			}
		}
		for i, s := range b.Steps {
			if s.ID == "merge" {
				b.Steps[i].Gate = &Gate{Decider: userLocal, Final: true}
			}
		}
		return nil
	})
	require.NoError(e.t, err)
}

func TestTwoTapsAtOnceDecideOneGateAndNotTheNextOne(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, r := e.a.waitAtGate(t, b)
	e.followWithFinalGate(b)
	page := gatePage(b.ID, "architect", c.ID)
	button := page + "/approve/" + r.ID

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = e.tap(page, button, actionApprove, nil) })
	}
	wg.Wait()

	assert.Equal(t, []error{nil, nil}, errs)
	now, _ := e.a.store.card(testWS, c.ID)
	assert.Equal(t, "merge", now.Step)
	next, ok := e.a.waitingGate(testWS, now)
	require.True(t, ok)
	assert.NotEqual(t, r.ID, next.ID)
	verdicts := 0
	for _, entry := range e.a.tl.list(testWS, c.ID, 0, 50) {
		if entry.Kind == entryVerdict {
			verdicts++
		}
	}
	assert.Equal(t, 1, verdicts)
}

func TestAStorePhoneKeepsItsGatePage(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, r := e.a.waitAtGate(t, b)
	id := gatePage(b.ID, "architect", c.ID)
	_, ref := pageOf(id)
	same := func(name string) {
		t.Helper()
		slot := e.a.pageTree(t.Context(), testWS, id).ForSlot()
		require.Contains(t, slot.Props, sdui.NewerProp, name)
		delete(slot.Props, sdui.NewerProp)
		want, err := json.Marshal(e.a.gateTree(t.Context(), testWS, ref, false))
		require.NoError(t, err)
		got, err := json.Marshal(slot)
		require.NoError(t, err)
		assert.JSONEq(t, string(want), string(got), name)
	}

	same("open")
	e.a.setForm(testWS, id, pageForm{Kind: formBack})
	same("form")
	_, err := e.tap(id, id+"/approve/"+r.ID, actionApprove, nil)
	require.NoError(t, err)
	same("left")
	assert.Equal(t, "keys", e.a.pageTreeFor(t.Context(), testWS, id, true).Type, "the Mac keeps its page")
}

func TestASummaryKeepsItsTextUnderItsOwnHeadings(t *testing.T) {
	for _, c := range []struct {
		name, text, lead string
		parts            []headedPart
	}{
		{"no headings", "Done.\n\n```\n# not a heading\n```", "Done.\n\n```\n# not a heading\n```", nil},
		{"a title over parts", "# Report\nLead\n## One\na\n### Deeper\nb\n## Two\nc", "# Report\nLead", []headedPart{{"One", "a\n### Deeper\nb"}, {"Two", "c"}}},
		{"a verdict in bold, then parts", "**Land it after #17.**\n\n**One:**\na\n\n**Two**\nb", "**Land it after #17.**", []headedPart{{"One", "a"}, {"Two", "b"}}},
	} {
		lead, parts := headedParts(c.text)
		assert.Equal(t, c.lead, lead, c.name)
		assert.Equal(t, c.parts, parts, c.name)
	}
}

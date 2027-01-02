package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func TestALetterNeverApprovesWhileAFormIsOpen(t *testing.T) {
	e := newScreenEnv(t)
	c, r := e.a.waitAtGate(t, e.board())
	p := sdui.Params{paramCard: c.ID, "request": r.ID}
	press := func(combo string) {
		sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenGate, Params: p})
		require.NoError(t, err)
		result, err := e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenGate, Params: p, NodeID: sc.Tree.Children[0].ID, Action: actionKey, Value: json.RawMessage(`"` + combo + `"`)})
		require.NoError(t, err)
		if result.Nav != nil {
			p = result.Nav.Replace.Params
		}
	}
	press("q")
	press("a")
	_, open := e.a.store.openGateOf(testWS, c)
	assert.True(t, open)
	assert.Contains(t, p[paramForm], formAsk)
}

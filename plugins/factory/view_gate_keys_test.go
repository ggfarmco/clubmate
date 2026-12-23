package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func TestALetterNeverApprovesWhileAFormIsOpen(t *testing.T) {
	e := newScreenEnv(t)
	c, _ := e.a.waitAtGate(t, e.board())
	press := func(combo string) {
		_, err := e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(gatePage(c.Board, c.Step, c.ID)), Action: actionKey, Value: json.RawMessage(`"` + combo + `"`)})
		require.NoError(t, err)
	}
	press("q")
	press("a")
	_, open := e.a.openGateOf(testWS, c)
	assert.True(t, open)
	assert.Contains(t, e.ui.focused, viewSlot(gatePage(c.Board, c.Step, c.ID)))
}

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAskPageCountsItsSessionAsShown(t *testing.T) {
	t.Parallel()
	a := &app{ui: map[string]*workspaceUI{"w": {selected: askNodeID("s1", "ask-1"), restored: true}}, present: map[string]bool{"w": true}}

	on, err := a.macOn(t.Context(), "w", "s1")

	assert.NoError(t, err)
	assert.Equal(t, []any{true, map[string]bool{"s1": true}}, []any{on, a.shownSessions()})
}

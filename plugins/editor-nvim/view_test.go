package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/shortcuttest"
)

func TestStatusSendsTheCurrentReviewTab(t *testing.T) {
	n := statusView(status{Statusline: true}, nil)
	assert.Empty(t, n.Children)
	_, ok := findNode(n, sendNode)
	assert.False(t, ok)

	n = statusView(status{Statusline: true, Review: true, Open: 2}, nil)
	assert.Equal(t, reviewHint, n.Children[len(n.Children)-1].Props["text"])
	send, ok := findNode(n, sendNode)
	require.True(t, ok)
	assert.Equal(t, []any{sendShortcut, sendAction, nil}, []any{send.Props["shortcut"], send.Props["action"], send.Props["disabled"]})
	shortcuttest.RequireDeclared(t, n)

	send, _ = findNode(statusView(status{Review: true}, nil), sendNode)
	assert.Equal(t, true, send.Props["disabled"])
}

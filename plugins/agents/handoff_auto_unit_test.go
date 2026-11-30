package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/api"
)

func TestDefaultHandoffIsContextOnlyForOrdinarySessions(t *testing.T) {
	t.Parallel()
	got := []string{
		defaultHandoff(record{}),
		defaultHandoff(record{ParentSession: "p"}),
		defaultHandoff(record{Run: &api.Run{ID: "gr"}}),
		defaultHandoff(record{GateFor: &gateFor{}}),
		defaultHandoff(record{SystemPrompt: "voice"}),
	}

	assert.Equal(t, []string{handoffContext, handoffContext, "", "", ""}, got)
}

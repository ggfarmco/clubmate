package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/harness"
)

// The agent asks again after a restart, and that card must come as a card and not as a request for a doc.
func TestACardThatARestartClosedStartsNoChain(t *testing.T) {
	t.Parallel()
	card := func(id string, turn int, answer *harness.Answer) *entry {
		return &entry{Kind: entryElicitation, ID: id, Turn: turn, Elicitation: &elicitation{}, Response: answer}
	}
	open := func(id string) bool { return id == "now" }
	assert.False(t, chains(2, []*entry{card("before", 1, nil), card("now", 2, nil)}, open))
	assert.True(t, chains(2, []*entry{card("before", 1, &harness.Answer{}), card("now", 2, nil)}, open))
}

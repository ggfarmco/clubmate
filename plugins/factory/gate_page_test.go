package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/acp"
)

func TestContextCountsToTheHandoff(t *testing.T) {
	t.Parallel()
	u := &acp.UsageUpdate{Used: 71_000, Size: 1_000_000}
	tests := []struct {
		name  string
		rec   record
		u     *acp.UsageUpdate
		limit int
		fact  string
		row   string
		line  string
	}{
		{"over", record{Handoff: handoffContext}, u, 250_000, "28% · 71k / 250k", "at 250k, when a turn ends", "71k of 250k · hands off at 250k, when a turn ends · window 1000k"},
		{"either", record{Handoff: handoffEither}, u, 250_000, "28% · 71k / 250k", "at 250k or after landing", "71k of 250k · hands off at 250k or after landing · window 1000k"},
		{"landed", record{Handoff: handoffLanded}, u, 250_000, "7% · 71k / 1000k", "after landing", "71k of 1000k · hands off after landing"},
		{"off", record{}, u, 250_000, "7% · 71k / 1000k", "off", "71k of 1000k · no handoff"},
		{"never", record{Handoff: handoffContext}, u, -1, "7% · 71k / 1000k", "off (limit Never in Settings)", "71k of 1000k · no handoff (limit Never in Settings)"},
		{"past the limit", record{Handoff: handoffContext}, &acp.UsageUpdate{Used: 268_000, Size: 1_000_000}, 250_000, "100% · 268k / 250k", "at 250k, when a turn ends", "268k of 250k · hands off at 250k, when a turn ends · window 1000k"},
		{"small window", record{Handoff: handoffContext}, &acp.UsageUpdate{Used: 71_000, Size: 200_000}, 250_000, "36% · 71k / 200k", "the 200k window ends first", "71k of 200k · the window ends before the 250k handoff"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			end := handoffEnd(tt.rec, tt.limit)
			assert.Equal(t, tt.fact, contextFact(tt.u, end))
			assert.Equal(t, tt.row, handoffRow(tt.rec, tt.u, tt.limit))
			assert.Equal(t, tt.line, contextLine(tt.rec, tt.u, tt.limit))
		})
	}
}

package main

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/metrics"
)

var update = flag.Bool("update", false, "write the golden pages again")

const (
	slowFrom = 223
	fixedIn  = 238
)

func TestReportPages(t *testing.T) {
	slower := map[string]change{loaded: {from: slowFrom, by: 2.05}}
	for name, tt := range map[string]struct {
		sample
		jumps   int
		summary string
	}{
		"first": {sample: sample{days: 2}, summary: "2 days of use"},
		"mid":   {sample: sample{days: 16}, summary: "16 days of use"},
		"calm":  {sample: sample{days: 42}, summary: "No clear change"},
		"two":   {sample: sample{days: 42, changes: slower, quickDay: 21, quickBy: 1.46}, summary: "Faster: app window"},
		"back":  {sample: sample{days: 53, changes: map[string]change{loaded: {from: slowFrom, until: fixedIn, by: 2.05}}}, summary: "Back: session switch"},
		"month": {sample: sample{days: 62, changes: map[string]change{inputs: {tailFrom: 32, tailGrow: 6}}}, summary: "Still slow: input"},
		"new":   {sample: sample{days: 47, changes: map[string]change{newSession: {from: slowFrom, by: 2.5}}, perDay: map[string]float64{newSession: 14}}, jumps: 30, summary: "Still slow: new sessions"},
	} {
		t.Run(name, func(t *testing.T) {
			days := tt.useDays()
			for i := range days {
				if tt.jumps > 0 {
					days[i].rows[jump+frame] = []metrics.Row{{Version: "0.0.200", Action: jump + frame, Level: 2, Buckets: map[int]int{50: tt.jumps}}}
				}
			}
			n := len(days)
			before := advanceAll(nil, days[:n-1], 0)
			after := advanceAll(before, days, n-1)
			r := newReport(days, after, nil)

			assert.Equal(t, tt.summary, r.summary(before, newReport(days[:n-1], before, nil).startVerdicts()))
			golden := filepath.Join("testdata", "speed-"+name+".md")
			if *update {
				require.NoError(t, os.MkdirAll("testdata", 0o755))
				require.NoError(t, os.WriteFile(golden, []byte(plain(r.page())), 0o644))
			}
			want, err := os.ReadFile(golden)
			require.NoError(t, err)
			assert.Equal(t, string(want), plain(r.page()))
		})
	}
}

func TestSummaryFitsTheHistoryRow(t *testing.T) {
	for _, name := range followed() {
		for _, text := range []string{"Slower: " + name.Short, "Faster: " + name.Short, "Back: " + name.Short, "Still slow: " + name.Still} {
			assert.LessOrEqual(t, utf8.RuneCountInString(text), 24, text)
		}
		assert.True(t, metrics.Known(name.Action), name.Action)
	}
}

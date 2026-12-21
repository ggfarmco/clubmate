package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAClosedWeekKeepsItsRate(t *testing.T) {
	t.Parallel()
	reset := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	seen := func(used float64, resets time.Time) map[string]rateLimitWindow {
		return map[string]rateLimitWindow{windowSevenDay: {Utilization: used, ResetsAt: resets.Unix()}, windowFiveHour: {Utilization: used, ResetsAt: resets.Unix()}}
	}
	at := func(d time.Duration) time.Time { return reset.Add(d) }
	next := reset.Add(7 * 24 * time.Hour)
	spent := func(base, last float64) *shareState {
		s := &shareState{}
		s.see(seen(base, reset), at(-48*time.Hour))
		s.spend("a", "agt_1", 200, at(-24*time.Hour))
		s.see(seen(last, reset), at(-24*time.Hour))
		return s
	}
	for _, c := range []struct {
		name string
		s    *shareState
		end  func(*shareState)
		want []usageWeek
	}{
		{"at its reset, from the window's own start", spent(0, 0.1), func(s *shareState) { s.see(seen(0, next), at(time.Hour)) },
			[]usageWeek{{From: at(-7 * 24 * time.Hour).Unix(), To: reset.Unix(), ResetsAt: reset.Unix(), Rate: 0.0005}}},
		{"seen first mid-way, from that moment", spent(0.3, 0.4), func(s *shareState) { s.see(seen(0.1, reset), at(-time.Hour)) },
			[]usageWeek{{From: at(-48 * time.Hour).Unix(), To: at(-time.Hour).Unix(), ResetsAt: reset.Unix(), Rate: 0.0005}}},
		{"at an account switch", spent(0, 0.1), func(s *shareState) { s.closeWeek(at(-time.Hour)) },
			[]usageWeek{{From: at(-7 * 24 * time.Hour).Unix(), To: at(-time.Hour).Unix(), ResetsAt: reset.Unix(), Rate: 0.0005}}},
		{"not when nothing in it can be split", spent(0.1, 0.1), func(s *shareState) { s.see(seen(0, next), at(time.Hour)) }, nil},
	} {
		c.end(c.s)
		raw, err := json.Marshal(c.s)
		require.NoError(t, err, c.name)
		var stored shareState
		require.NoError(t, json.Unmarshal(raw, &stored), c.name)
		require.Len(t, stored.Weeks, len(c.want), c.name)
		for i, w := range c.want {
			assert.InDelta(t, w.Rate, stored.Weeks[i].Rate, 1e-9, c.name)
			stored.Weeks[i].Rate = w.Rate
		}
		assert.Equal(t, c.want, stored.Weeks, c.name)
	}

	s := spent(0, 0.1)
	s.see(seen(0, next), at(time.Hour))
	s.spend("a", "agt_1", 300, at(2*time.Hour))
	s.see(seen(0.1, reset), at(2*time.Hour))
	assert.Equal(t, next.Unix(), s.Windows[windowSevenDay].ResetsAt, "a late report of the old window does not end the new one")
	assert.InDelta(t, 100, s.Windows[windowSevenDay].Total, 1e-9)

	for i := range closedWeeksKept + 2 {
		start := next.Add(time.Duration(i) * 7 * 24 * time.Hour)
		s.see(seen(0, start.Add(7*24*time.Hour)), start.Add(time.Hour))
		s.spend("a", "agt_1", float64(1000*(i+1)), start.Add(2*time.Hour))
		s.see(seen(0.2, start.Add(7*24*time.Hour)), start.Add(2*time.Hour))
	}
	assert.Len(t, s.Weeks, closedWeeksKept)
}

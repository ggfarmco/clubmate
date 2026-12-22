package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/metrics"
)

type steady struct {
	perDay int
	ms     func(day int) float64
	level  func(day int) int
}

func (s steady) days(action string, n int) []useDay {
	out := make([]useDay, n)
	for i := range out {
		level := 1
		if s.level != nil {
			level = s.level(i + 1)
		}
		buckets := map[int]int{}
		if s.perDay > 0 && s.ms(i+1) > 0 {
			buckets[metrics.Bucket(s.ms(i+1))] = s.perDay
		}
		day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format(metrics.DayFormat)
		out[i] = useDay{Day: day, rows: map[string][]metrics.Row{action: {{Version: "0.0.1", Action: action, Level: level, Buckets: buckets}}}}
	}
	return out
}

func from(day int, before, after float64) func(int) float64 {
	return func(d int) float64 {
		if d >= day {
			return after
		}
		return before
	}
}

func TestAdvance(t *testing.T) {
	const kept, tooFew = "session.switch.kept", "session.switch.content"
	for name, tt := range map[string]struct {
		action string
		steady steady
		days   int
		alerts []int
		events []string
	}{
		"no change": {action: kept, days: 90, steady: steady{perDay: 60, ms: from(0, 0, 80)}},
		"twice as slow": {
			action: kept, days: 90, steady: steady{perDay: 60, ms: from(40, 80, 160)},
			alerts: []int{43}, events: []string{"41 slower", "71 gone"},
		},
		"two better days, slow again, better": {
			action: kept, days: 80,
			steady: steady{perDay: 60, ms: func(d int) float64 {
				if d >= 40 && d < 45 || d >= 48 && d < 56 {
					return 160
				}
				return 80
			}},
			alerts: []int{43, 51}, events: []string{"41 slower", "46 back", "49 slower", "57 back"},
		},
		"no uses for three days": {
			action: kept, days: 60,
			steady: steady{perDay: 60, ms: func(d int) float64 {
				switch {
				case d >= 42 && d < 45:
					return 0
				case d >= 40:
					return 160
				}
				return 80
			}},
			alerts: []int{43}, events: []string{"41 slower"},
		},
		"busy only now": {
			action: kept, days: 45,
			steady: steady{perDay: 60, ms: from(43, 80, 160), level: func(d int) int {
				if d >= 43 {
					return 2
				}
				return 1
			}},
		},
		"few new sessions": {action: newSession, days: 60, steady: steady{perDay: 15, ms: from(40, 14, 28)}, alerts: []int{44}, events: []string{"42 slower"}},
		"few loads":        {action: tooFew, days: 60, steady: steady{perDay: 15, ms: from(40, 160, 320)}},
		"faster after slow gives only back": {
			action: kept, days: 90,
			steady: steady{perDay: 60, ms: func(d int) float64 {
				switch {
				case d >= 50:
					return 60
				case d >= 40:
					return 160
				}
				return 80
			}},
			alerts: []int{43}, events: []string{"41 slower", "51 back"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSeries(tt.action, tt.steady.days(tt.action, tt.days))
			var alerts []int
			var events []string
			var state actionState
			for n := 1; n <= tt.days; n++ {
				next, alert := advance(state, s, n)
				switch {
				case state.Open == nil && next.Open != nil:
					events = append(events, fmt.Sprint(n, " ", map[bool]string{true: "slower", false: "faster"}[next.Open.Slow]))
				case state.Open != nil && next.Open == nil:
					events = append(events, fmt.Sprint(n, " ", map[bool]string{true: "back", false: "gone"}[next.Past != nil]))
				}
				if alert {
					alerts = append(alerts, n)
					next.Open.Notified = true
				}
				state = next
			}
			assert.Equal(t, tt.alerts, alerts)
			assert.Equal(t, tt.events, events)
		})
	}
}

type noise struct {
	spread, stays float64
	loads         bool
}

type usage struct {
	action              string
	med, spread, perDay float64
}

var alerted = []usage{{loaded, 84, .42, 74}, {withData, 168, .5, 26}, {newSession, 14, .45, 21}, {inputs, 7, .55, 5200}}

func noisyDays(seed uint64, a usage, nz noise, n int, factor func(day int) float64) []useDay {
	r := rand.New(rand.NewPCG(seed, 7))
	x := nz.spread * r.NormFloat64()
	days := make([]useDay, n)
	for i := range days {
		x = nz.stays*x + math.Sqrt(1-nz.stays*nz.stays)*nz.spread*r.NormFloat64()
		uses := a.perDay * math.Exp(.5*r.NormFloat64())
		if r.Float64() < .1 {
			uses *= .1
		}
		share := [4]float64{0, .15, .85, 0}
		if nz.loads {
			u := r.Float64()
			share = [4]float64{.1 * u, .9 * u, max(0, 1-u-.02), .02}
		}
		var rows []metrics.Row
		for level, slower := range [4]float64{.6, .75, 1, 1.4} {
			k := int(math.Round(uses * share[level]))
			weight := 1.0
			if k > 600 {
				weight, k = float64(k)/600, 600
			}
			med := a.med * math.Exp(x) * slower * factor(i)
			buckets := map[int]float64{}
			for range k {
				buckets[metrics.Bucket(med*math.Exp(a.spread*r.NormFloat64()))] += weight
			}
			if k > 0 {
				rows = append(rows, metrics.Row{Action: a.action, Level: level, Buckets: whole(buckets)})
			}
		}
		day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format(metrics.DayFormat)
		days[i] = useDay{Day: day, rows: map[string][]metrics.Row{a.action: rows}}
	}
	return days
}

func alertDays(action string, days []useDay) []int {
	s := newSeries(action, days)
	var out []int
	var state actionState
	for n := 1; n <= len(days); n++ {
		var alert bool
		if state, alert = advance(state, s, n); alert {
			out = append(out, n)
			state.Open.Notified = true
		}
	}
	return out
}

func TestFalseAlerts(t *testing.T) {
	const seeds, slowAt = 40, 60
	same := func(int) float64 { return 1 }
	slower := func(by float64) func(int) float64 {
		return func(d int) float64 {
			if d >= slowAt {
				return by
			}
			return 1
		}
	}
	for _, tt := range []struct {
		name  string
		noise noise
		most  float64
	}{
		{"3%", noise{spread: .03}, .1},
		{"10%", noise{spread: .1}, .4},
		{"10% drift", noise{spread: .1, stays: .8}, .4},
		{"20%", noise{spread: .2}, .4},
		{"20% drift", noise{spread: .2, stays: .8}, .6},
		{"3% loads", noise{spread: .03, loads: true}, .1},
		{"10% loads", noise{spread: .1, loads: true}, .4},
		{"10% drift, loads", noise{spread: .1, stays: .8, loads: true}, .4},
		{"20% loads", noise{spread: .2, loads: true}, .4},
		{"20% drift, loads", noise{spread: .2, stays: .8, loads: true}, .6},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var wg sync.WaitGroup
			wrong, third, double := 0, 0, 0
			for seed := range uint64(seeds) {
				wg.Go(func() {
					k := 0
					for i, a := range alerted {
						k += len(alertDays(a.action, noisyDays(seed*10+uint64(i), a, tt.noise, 91, same)))
					}
					hit := func(by float64) int {
						days := alertDays(loaded, noisyDays(seed*10+5, alerted[0], tt.noise, 76, slower(by)))
						if slices.ContainsFunc(days, func(n int) bool { return n > slowAt && n <= slowAt+14 }) {
							return 1
						}
						return 0
					}
					a, b := hit(1.3), hit(2)
					mu.Lock()
					defer mu.Unlock()
					wrong, third, double = wrong+k, third+a, double+b
				})
			}
			wg.Wait()
			assert.LessOrEqual(t, float64(wrong)/seeds, tt.most, "false alerts in 60 days")
			assert.GreaterOrEqual(t, float64(double)/seeds, .7, "twice as slow is found")
			if tt.noise.spread < .05 {
				assert.GreaterOrEqual(t, float64(third)/seeds, .85, "1.3 times slower is found")
			}
		})
	}
}

func TestReportsGoOnFromTheStoredState(t *testing.T) {
	days := sample{days: 45, changes: map[string]change{loaded: {from: slowFrom, by: 2.05}}}.useDays()
	body, err := json.Marshal(advanceAll(nil, days[:40], 0))
	require.NoError(t, err)
	var stored map[string]actionState
	require.NoError(t, json.Unmarshal(body, &stored))

	assert.Equal(t, advanceAll(nil, days, 0), advanceAll(stored, days, 40))
}

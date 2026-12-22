package main

import (
	"math"
	"slices"

	"clubmate/pkg/metrics"
)

const (
	median = "p50"
	tail   = "p95"

	baseBefore = "before"
	baseMonth  = "month"

	nowDays     = 3
	mostNowDays = 7
	beforeDays  = 7
	firstReport = 31
	fewestPast  = 21
	leastRatio  = 1.2
	leastMS     = 10
	usualTimes  = 5
	leastSpread = 0.04
	alertAfter  = 3
	openReports = 30
	pastReports = 7

	newSession = "session.new.local"
)

var (
	quantiles = map[string]float64{median: .5, tail: .95}
	enough    = map[string]float64{median: 50, tail: 200}
	alerting  = []string{"session.switch.kept", "session.switch.content", newSession, "input"}
)

type finding struct {
	Slow     bool      `json:"slow"`
	Quantile string    `json:"quantile"`
	Base     string    `json:"base"`
	Level    int       `json:"level"`
	Before   float64   `json:"before"`
	Now      float64   `json:"now"`
	Spread   float64   `json:"spread"`
	Window   [2]string `json:"window"`
	Since    [2]string `json:"since"`
	From     string    `json:"from"`
	Found    string    `json:"found"`
	Back     string    `json:"back,omitempty"`
	Age      int       `json:"age"`
	Reports  int       `json:"reports"`
	Notified bool      `json:"notified"`
}

type actionState struct {
	Open     *finding    `json:"open,omitempty"`
	Past     *finding    `json:"past,omitempty"`
	PastLeft int         `json:"pastLeft,omitempty"`
	Slow     [][2]string `json:"slow,omitempty"`
}

type window struct{ from, to, level int }

type stat struct {
	n     float64
	value map[string]float64
}

type series struct {
	action string
	days   []useDay
	stats  map[window]stat
}

func newSeries(action string, days []useDay) *series {
	return &series{action: action, days: days, stats: map[window]stat{}}
}

func advance(s actionState, days *series, n int) (next actionState, alert bool) {
	next = actionState{PastLeft: s.PastLeft, Slow: slices.Clone(s.Slow)}
	if s.Open != nil {
		next.Open = new(*s.Open)
		next.Open.Age++
	}
	if s.Past != nil {
		next.Past = new(*s.Past)
	}
	if n < firstReport {
		return next, false
	}
	next.Slow = slices.DeleteFunc(next.Slow, func(span [2]string) bool { return span[1] < days.days[0].Day })
	if next.Past != nil {
		if next.PastLeft--; next.PastLeft <= 0 {
			next.Past, next.PastLeft = nil, 0
		}
	}
	switch {
	case next.Open == nil && next.Past != nil:
		next.relapse(days, n)
	case next.Open == nil || next.Open.Quantile == tail:
		next.find(days, n)
	}
	if next.Open == nil {
		return next, false
	}
	next.confirm(days, n)
	return next, next.due(days.action)
}

func (s *actionState) due(action string) bool {
	return s.Open != nil && s.Open.Slow && s.Open.Reports >= alertAfter && !s.Open.Notified && slices.Contains(alerting, action)
}

func (s *actionState) relapse(days *series, n int) {
	f := *s.Past
	now := days.now(n, f)
	if now == 0 {
		return
	}
	first, last := days.days[days.nowFrom(n, f.Quantile, f.Level)].Day, days.days[n-1].Day
	f.Now, f.Window = now, [2]string{first, last}
	if !f.differs(now) {
		s.Past = &f
		return
	}
	f.From, f.Found, f.Age, f.Reports, f.Notified, f.Back = first, last, 0, 0, false, ""
	s.Open, s.Past, s.PastLeft = &f, nil, 0
}

func (s *actionState) find(days *series, n int) {
	f, ok := days.verdict(n, s.Open != nil)
	if !ok || !f.Slow && s.overlapsSlow(f.Since) || s.Open != nil && f.Slow != s.Open.Slow {
		return
	}
	if o := s.Open; o != nil {
		f.From, f.Found, f.Age, f.Reports, f.Notified = o.From, o.Found, o.Age, o.Reports, o.Notified
	}
	s.Open = &f
}

func (s *actionState) overlapsSlow(base [2]string) bool {
	return slices.ContainsFunc(s.Slow, func(span [2]string) bool { return span[0] <= base[1] && span[1] >= base[0] })
}

func (s *actionState) confirm(days *series, n int) {
	f := s.Open
	last := days.days[n-1].Day
	if now := days.now(n, *f); now > 0 {
		f.Now, f.Window = now, [2]string{days.days[days.nowFrom(n, f.Quantile, f.Level)].Day, last}
		if !f.differs(now) {
			s.close(last, true)
			return
		}
		if math.Abs(math.Log(now/f.Before)) >= usualTimes*f.Spread {
			f.Reports++
		} else {
			f.Reports = 0
		}
	}
	if f.Age >= openReports {
		s.close(last, false)
	}
}

func (s *actionState) close(last string, back bool) {
	f := s.Open
	s.Open = nil
	if !f.Slow {
		return
	}
	s.Slow = append(s.Slow, [2]string{f.From, last})
	if back {
		f.Back = f.Window[0]
		s.Past, s.PastLeft = f, pastReports
	}
}

func (f finding) differs(now float64) bool {
	if f.Slow {
		return now/f.Before >= leastRatio && now-f.Before >= leastMS
	}
	return now/f.Before <= 1/leastRatio && f.Before-now >= leastMS
}

func (s *series) verdict(n int, onlyMedian bool) (finding, bool) {
	for _, base := range []string{baseBefore, baseMonth} {
		for _, q := range []string{median, tail} {
			if onlyMedian && q == tail {
				continue
			}
			level := s.level(n, base, q)
			if level < 0 {
				continue
			}
			now, before, _ := s.pair(n, base, q, level)
			change := math.Log(now / before)
			if math.Abs(now-before) < leastMS || math.Abs(change) < math.Log(leastRatio) {
				continue
			}
			spread, ok := s.spread(n, base, q, level)
			if !ok || math.Abs(change) < usualTimes*spread {
				continue
			}
			from := s.nowFrom(n, q, level)
			since, until := baseWindow(n, from, base)
			return finding{
				Slow: change > 0, Quantile: q, Base: base, Level: level,
				Before: before, Now: now, Spread: spread,
				Window: [2]string{s.days[from].Day, s.days[n-1].Day},
				Since:  [2]string{s.days[since].Day, s.days[until-1].Day},
				From:   s.days[from].Day, Found: s.days[n-1].Day,
			}, true
		}
	}
	return finding{}, false
}

func (s *series) level(n int, base, q string) int {
	best, most := -1, 0.0
	for level := range metrics.MaxLevel + 1 {
		if _, _, ok := s.pair(n, base, q, level); !ok {
			continue
		}
		if count := s.stat(s.nowFrom(n, q, level), n, level).n; count > most {
			best, most = level, count
		}
	}
	return best
}

func (s *series) spread(n int, base, q string, level int) (float64, bool) {
	var past []float64
	for i := nowDays + beforeDays; i < n; i++ {
		if now, before, ok := s.pair(i, base, q, level); ok {
			past = append(past, math.Log(now/before))
		}
	}
	if len(past) < fewestPast {
		return 0, false
	}
	usual := middle(past)
	for i, x := range past {
		past[i] = math.Abs(x - usual)
	}
	return max(middle(past), leastSpread), true
}

func (s *series) pair(n int, base, q string, level int) (now, before float64, ok bool) {
	from := s.nowFrom(n, q, level)
	since, until := baseWindow(n, from, base)
	if since < 0 {
		return 0, 0, false
	}
	now, before = s.stat(from, n, level).value[q], s.stat(since, until, level).value[q]
	return now, before, now > 0 && before > 0
}

func (s *series) now(n int, f finding) float64 {
	return s.stat(s.nowFrom(n, f.Quantile, f.Level), n, f.Level).value[f.Quantile]
}

func (s *series) nowFrom(n int, q string, level int) int {
	if q == tail || s.action != newSession {
		return n - nowDays
	}
	for k := nowDays; k < mostNowDays; k++ {
		if n >= k && s.stat(n-k, n, level).n >= enough[q] {
			return n - k
		}
	}
	return n - mostNowDays
}

func (s *series) stat(from, to, level int) stat {
	if from < 0 {
		return stat{}
	}
	key := window{from, to, level}
	if known, ok := s.stats[key]; ok {
		return known
	}
	h := merge(s.days[from:to], s.action, level, "")
	st := stat{n: h.N(), value: map[string]float64{}}
	for q, p := range quantiles {
		if st.n >= enough[q] {
			st.value[q] = h.Quantile(p)
		}
	}
	s.stats[key] = st
	return st
}

func baseWindow(n, nowFrom int, base string) (from, to int) {
	if base == baseBefore {
		return nowFrom - beforeDays, nowFrom
	}
	return n - 35, n - 28
}

func middle(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	m := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[m]
	}
	return (sorted[m-1] + sorted[m]) / 2
}

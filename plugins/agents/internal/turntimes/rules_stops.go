package turntimes

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	realTurn  = 10 * time.Second
	stopsJoin = time.Minute
)

type StopSpan struct {
	Stop
	To      time.Time
	Open    bool
	Unknown bool
}

type StopGroup struct {
	Limit   agentsapi.Limit
	Members []StopSpan
}

func ResolveStops(stops, all []Stop, rows []Row, now time.Time, pending func(Stop) bool) []StopSpan {
	stopped := stoppedTurns(all, rows)
	out := make([]StopSpan, 0, len(stops))
	for _, s := range stops {
		through := time.Time{}
		if s.Unplanned() {
			through = letThrough(s, rows, stopped)
		}
		m := StopSpan{Stop: s}
		m.To, m.Open, m.Unknown = EndOf(s, through, now, pending(s))
		out = append(out, m)
	}
	return out
}

func (s Stop) Unplanned() bool {
	return s.Session != "" && s.Next.IsZero()
}

func EndOf(s Stop, through, now time.Time, pending bool) (to time.Time, open, unknown bool) {
	switch {
	case s.Why == WhyCancelled || s.Why == WhyClosed:
		to = earliest(s.End, s.Reset)
	case !s.End.IsZero():
		to = s.End
	case pending:
		return latest(now, s.From), true, false
	default:
		to = s.Reset
	}
	to = earliest(to, through)
	if to.IsZero() {
		return s.From, false, true
	}
	to = latest(to, s.From)
	if to.After(now) {
		return latest(now, s.From), true, false
	}
	return to, false, false
}

func GroupStops(members []StopSpan) []StopGroup {
	members = slices.Clone(members)
	named := slices.DeleteFunc(slices.Clone(members), func(m StopSpan) bool { return m.Name == "" })
	for i, m := range members {
		if m.Name == "" {
			members[i].Name = nameBeside(m, named)
		}
	}
	slices.SortStableFunc(members, func(a, b StopSpan) int { return cmp.Or(a.From.Compare(b.From), cmp.Compare(a.ID, b.ID)) })
	var out []StopGroup
	ends := []time.Time{}
	for _, m := range members {
		i := len(out) - 1
		for i >= 0 && (out[i].Limit.Runtime != m.Agent || out[i].Limit.Name != m.Name) {
			i--
		}
		if i < 0 || m.From.After(ends[i].Add(stopsJoin)) {
			out, ends = append(out, StopGroup{Limit: m.Limit()}), append(ends, m.To)
			i = len(out) - 1
		}
		g := &out[i]
		g.Members, ends[i] = append(g.Members, m), latest(ends[i], m.To)
		g.Limit.Reset = latest(g.Limit.Reset, m.Reset)
	}
	return out
}

func SplitReset(g StopGroup) (before, after time.Duration, known bool) {
	whole := lengthOf(g.spans())
	held, known := g.held()
	if !known {
		return 0, 0, false
	}
	b := lengthOf(held)
	return ms(b), ms(whole - b), true
}

func (g StopGroup) spans() []span {
	out := make([]span, 0, len(g.Members))
	for _, m := range g.Members {
		out = append(out, m.span())
	}
	return union(out)
}

func (g StopGroup) held() ([]span, bool) {
	if g.Limit.Reset.IsZero() {
		return nil, false
	}
	var out []span
	for _, m := range g.Members {
		limit := m.Limit()
		if limit.Reset.IsZero() {
			limit.Reset = g.resetBeside(m)
		}
		before, _, _ := limit.Split(m.From, m.To)
		out = append(out, span{from: m.span().from, to: m.span().from + before.Milliseconds()})
	}
	return union(out), true
}

func (g StopGroup) resetBeside(m StopSpan) time.Time {
	var reset time.Time
	for _, o := range g.Members {
		if m.span().overlap(o.span()) > 0 {
			reset = latest(reset, o.Reset)
		}
	}
	if reset.IsZero() {
		return g.Limit.Reset
	}
	return reset
}

func (m StopSpan) span() span {
	return span{from: m.From.UnixMilli(), to: m.To.UnixMilli()}
}

func nameBeside(m StopSpan, named []StopSpan) string {
	name, most := "", int64(0)
	for _, o := range named {
		if ms := m.span().overlap(o.span()); o.Agent == m.Agent && (m.Model == "" || o.stops(m.Model)) && ms > most {
			name, most = o.Name, ms
		}
	}
	return name
}

func stoppedTurns(stops []Stop, rows []Row) map[turnKey]bool {
	out := map[turnKey]bool{}
	for _, r := range rows {
		if r.Limit > 0 {
			out[r.key()] = true
		}
	}
	for _, s := range stops {
		if s.Session != "" {
			out[turnKey{session: s.Session, turn: s.Turn}] = true
		}
	}
	return out
}

func letThrough(s Stop, rows []Row, stopped map[turnKey]bool) time.Time {
	var first time.Time
	for _, r := range rows {
		if r.Agent != s.Agent || !r.From.After(s.From) || !first.IsZero() && !r.From.Before(first) || stopped[r.key()] || !r.real() || !s.stops(r.Model) {
			continue
		}
		first = r.From
	}
	return first
}

func (s Stop) stops(model string) bool {
	switch s.Name {
	case "", agentsapi.LimitWeekly, agentsapi.LimitSession:
		return true
	}
	family, _, _ := strings.Cut(model, " ")
	return slices.ContainsFunc(strings.Fields(s.Name), func(w string) bool { return strings.EqualFold(w, family) })
}

func (r Row) real() bool {
	if r.Tokens != nil {
		return r.Tokens.Out > 0
	}
	return r.To.Sub(r.From) >= realTurn
}

func (r Row) key() turnKey {
	return turnKey{session: r.Session, turn: r.Turn}
}

func limitRows(stops []Stop, rows []Row) []Stop {
	var out []Stop
	for _, r := range rows {
		if r.Limit <= 0 {
			continue
		}
		wait := span{from: r.To.UnixMilli(), to: r.To.UnixMilli() + r.Limit}
		if slices.ContainsFunc(stops, func(s Stop) bool { return s.Session == r.Session && (s.Turn == r.Turn || s.covers(wait)) }) {
			continue
		}
		end := r.To.Add(ms(r.Limit))
		out = append(out, Stop{ID: r.ID, Workspace: r.Workspace, Session: r.Session, Turn: r.Turn, Hidden: r.Hidden, Agent: r.Agent, Model: r.Model, From: r.To, Next: end, End: end})
	}
	return out
}

func (s Stop) covers(o span) bool {
	return s.From.UnixMilli() < o.to && (s.End.IsZero() || s.End.UnixMilli() > o.from)
}

func lengthOf(list []span) int64 {
	sum := int64(0)
	for _, s := range list {
		sum += s.to - s.from
	}
	return sum
}

func ms(n int64) time.Duration {
	return time.Duration(n) * time.Millisecond
}

func earliest(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

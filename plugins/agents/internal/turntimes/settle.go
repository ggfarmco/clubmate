package turntimes

import (
	"cmp"
	"slices"
	"time"
)

const idleLeast = 60_000

type shape int

const (
	shapeEstimate shape = iota + 1
	shapeExact
	shapeNever
	shapeUnknown
	shapeStopped
	shapeLost
)

type measured struct {
	*call
	shape  shape
	open   span
	runs   span
	own    []span
	line   []span
	away   []span
	run    int64
	waiter bool
	behind bool
}

func (t *turn) settle(agent string, to int64) {
	from := t.row.From.UnixMilli()
	to = max(to, from)
	t.row.To = time.UnixMilli(to).UTC()
	t.row.Model = t.model()
	if t.stored {
		return
	}
	calls := t.measure(agent, span{from: from, to: to})
	t.row.Parts, t.row.Idle = t.divide(calls, span{from: from, to: to})
	t.row.Tools, t.row.Inner = t.tally(calls)
}

func (t *turn) measure(agent string, whole span) []*measured {
	calls := make([]*measured, 0, len(t.calls))
	for _, c := range t.calls {
		m := &measured{call: c, open: span{from: c.from, to: c.to}, waiter: c.label() == waitTool}
		if !c.done {
			m.open.to = max(whole.to, c.from)
		}
		if !c.inner {
			m.open = m.open.within(whole)
		}
		for _, a := range t.asks {
			if a.call == c.id {
				m.own = append(m.own, a.upTo(whole.to))
			}
		}
		for _, l := range t.lines {
			if l.call == c.id {
				m.line = append(m.line, l.span)
			}
		}
		switch {
		case c.launched:
			t.launched(m, whole)
		case c.recorded:
			m.exact()
		case c.fate != 0:
			m.shape = c.fate
		case agent == agentClaude && !c.done && c.from < t.passed:
			m.shape = shapeLost
		case t.exact && c.failed && c.name != advisorTool:
			m.shape = shapeNever
		case agent != agentClaude && c.done && m.open.to-m.open.from < togetherMs:
			m.shape = shapeUnknown
		default:
			m.shape = shapeEstimate
		}
		calls = append(calls, m)
	}
	return calls
}

func (t *turn) launched(m *measured, whole span) {
	ran := span{from: m.from, to: m.to}
	if !m.done {
		ran.to = m.open.to
	}
	m.shape, m.runs, m.run = shapeExact, m.open, ran.to-ran.from
	for _, a := range union(m.own) {
		m.run -= ran.overlap(a)
	}
	if m.inner || !t.behind(m.call, ran) {
		return
	}
	m.behind = true
	m.away = t.works(span{from: m.open.from, to: min(m.open.to, whole.to)})
}

func (t *turn) behind(c *call, ran span) bool {
	if c.replied > 0 && ran.to-c.replied > replyGap {
		return true
	}
	asked := int64(-1)
	for _, k := range t.marks {
		if k.kind == markUsage && k.at > c.from && (asked < 0 || k.at < asked) {
			asked = k.at
		}
	}
	return asked >= 0 && slices.ContainsFunc(t.marks, func(k mark) bool {
		return (k.kind == markWork || k.kind == markText) && k.at >= asked && k.at < ran.to
	})
}

func (t *turn) works(in span) []span {
	marks := slices.Clone(t.marks)
	slices.SortStableFunc(marks, func(a, b mark) int { return cmp.Compare(a.at, b.at) })
	var out []span
	from, busy := in.from, true
	for _, k := range marks {
		if k.kind == markUsage || k.at <= in.from || k.at >= in.to || busy == (k.kind != markText) {
			continue
		}
		if busy {
			out = append(out, span{from: from, to: k.at})
		}
		from, busy = k.at, !busy
	}
	if busy {
		out = append(out, span{from: from, to: in.to})
	}
	return out
}

func (m *measured) exact() {
	m.shape = shapeExact
	end := m.ranAt
	if m.done {
		end = min(end, m.open.to)
	}
	window := span{from: end - m.ran, to: end}
	m.run = m.ran
	for _, a := range union(m.own) {
		m.run -= window.overlap(a)
	}
	m.runs = window.within(m.open)
}

func (t *turn) divide(calls []*measured, whole span) (Parts, [][2]int64) {
	outer := slices.DeleteFunc(slices.Clone(calls), func(m *measured) bool { return m.inner })
	slices.SortStableFunc(outer, func(a, b *measured) int { return int(a.open.from - b.open.from) })
	asks := make([]span, 0, len(t.asks))
	for _, a := range t.asks {
		asks = append(asks, a.upTo(whole.to))
	}
	var slots, gates, unknown []span
	for _, l := range t.lines {
		if l.kind == WaitGate {
			gates = append(gates, l.span)
			continue
		}
		slots = append(slots, l.span)
	}
	points := []int64{whole.from, whole.to}
	for _, list := range [][]span{asks, slots, gates} {
		for _, s := range list {
			points = append(points, s.from, s.to)
		}
	}
	for _, m := range outer {
		points = append(points, m.open.from, m.open.to, m.runs.from, m.runs.to)
		for _, a := range m.away {
			points = append(points, a.from, a.to)
		}
		if m.shape == shapeUnknown {
			u := span{from: min(m.before, m.open.from), to: m.open.to}
			unknown = append(unknown, u)
			points = append(points, u.from)
		}
	}
	slices.Sort(points)
	points = slices.Compact(points)
	var p Parts
	var idle []span
	for i := range len(points) - 1 {
		s := span{from: points[i], to: points[i+1]}
		if s.from < whole.from || s.to > whole.to {
			continue
		}
		ms := s.to - s.from
		tool, waiter, known := runner(outer, s)
		if owner := firstOf(tool, waiter); owner != nil && owner.shape == shapeEstimate {
			owner.run += ms
		}
		switch {
		case tool != nil:
			p.Tools += ms
		case covers(asks, s):
			p.User += ms
			idle = append(idle, s)
		case covers(slots, s):
			p.Slot += ms
		case covers(gates, s):
			p.Gate += ms
		case waiter != nil:
			p.Child += ms
			idle = append(idle, s)
		case known:
			p.Checks += ms
		case covers(unknown, s):
			p.Unknown += ms
		default:
			p.Model += ms
		}
	}
	return p, idleOf(idle, whole.from)
}

func idleOf(list []span, from int64) [][2]int64 {
	var out [][2]int64
	for _, s := range union(list) {
		if s.to-s.from >= idleLeast {
			out = append(out, [2]int64{s.from - from, s.to - from})
		}
	}
	return out
}

func runner(calls []*measured, s span) (tool, waiter *measured, known bool) {
	var ahead []*measured
	for _, m := range calls {
		if !m.open.covers(s) || covers(m.away, s) {
			continue
		}
		known = known || m.shape == shapeExact || m.shape == shapeNever
		if !m.running(s) {
			if m.waits(s) {
				ahead = append(ahead, m)
			}
			continue
		}
		if m.queued(ahead) {
			continue
		}
		switch {
		case m.waiter && waiter == nil:
			waiter = m
		case !m.waiter && (tool == nil || tool.launched && !m.launched):
			tool = m
		}
	}
	return tool, waiter, known
}

func (m *measured) running(s span) bool {
	switch m.shape {
	case shapeExact:
		return m.runs.covers(s) && !covers(m.own, s)
	case shapeEstimate:
		return !covers(m.own, s) && !covers(m.line, s)
	case shapeNever, shapeUnknown, shapeStopped, shapeLost:
	}
	return false
}

func (m *measured) waits(s span) bool {
	switch m.shape {
	case shapeNever:
		return true
	case shapeEstimate, shapeExact:
		return covers(m.own, s) || covers(m.line, s)
	case shapeUnknown, shapeStopped, shapeLost:
	}
	return false
}

func (m *measured) queued(ahead []*measured) bool {
	return m.shape == shapeEstimate && m.name != advisorTool && slices.ContainsFunc(ahead, func(a *measured) bool { return a.open.to <= m.open.to })
}

func (t *turn) tally(calls []*measured) (tools, inner []Tool) {
	outer, inside := map[string]*Tool{}, map[string]*Tool{}
	for _, m := range calls {
		set, name := outer, m.label()
		if m.inner {
			set = inside
			if m.shape == shapeEstimate {
				m.run = m.open.to - m.open.from
			}
		}
		row := set[name]
		if row == nil {
			row = &Tool{Name: name}
			set[name] = row
		}
		row.take(m)
	}
	return sorted(outer), sorted(inside)
}

func (t *Tool) take(m *measured) {
	if m.failed {
		t.Failed++
	}
	if !m.done {
		t.Cut++
	}
	if m.background || m.behind {
		t.Background++
	}
	t.Tokens += m.tokens
	if m.shape != shapeStopped && m.shape != shapeLost {
		t.Wait += max(0, m.open.to-m.open.from-m.run)
	}
	switch m.shape {
	case shapeUnknown, shapeLost:
		t.NotMeasured++
		return
	case shapeNever, shapeStopped:
		t.NeverRan++
		return
	case shapeExact:
		t.Exact = append(t.Exact, m.run)
	case shapeEstimate:
		t.Estimated = append(t.Estimated, m.run)
	}
	for _, l := range union(m.line) {
		t.Line += l.to - l.from
	}
	if t.Top == nil || m.run > t.Top.Run {
		t.Top = &Top{Call: m.id, Run: m.run, Estimated: m.shape == shapeEstimate}
	}
}

func sorted(set map[string]*Tool) []Tool {
	if len(set) == 0 {
		return nil
	}
	out := make([]Tool, 0, len(set))
	for _, t := range set {
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b Tool) int {
		if a.Name < b.Name {
			return -1
		}
		return 1
	})
	return out
}

func firstOf(calls ...*measured) *measured {
	for _, c := range calls {
		if c != nil {
			return c
		}
	}
	return nil
}

func covers(list []span, s span) bool {
	return slices.ContainsFunc(list, func(x span) bool { return x.covers(s) })
}

func union(list []span) []span {
	list = slices.Clone(list)
	slices.SortFunc(list, func(a, b span) int { return int(a.from - b.from) })
	var out []span
	for _, s := range list {
		if n := len(out); n > 0 && s.from <= out[n-1].to {
			out[n-1].to = max(out[n-1].to, s.to)
			continue
		}
		out = append(out, s)
	}
	return out
}

func (s span) covers(o span) bool {
	return s.from <= o.from && s.to >= o.to
}

func (s span) overlap(o span) int64 {
	return max(0, min(s.to, o.to)-max(s.from, o.from))
}

func (s span) within(o span) span {
	from := min(max(s.from, o.from), o.to)
	return span{from: from, to: max(from, min(s.to, o.to))}
}

func (a *ask) upTo(end int64) span {
	if a.to < 0 {
		return span{from: a.from, to: max(a.from, end)}
	}
	return a.span
}

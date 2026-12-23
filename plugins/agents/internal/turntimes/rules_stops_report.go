package turntimes

import (
	"cmp"
	"slices"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	refusedShort = time.Minute
	shareJoin    = 0.001
)

type StopReport struct {
	Clock      int64      `json:"clock"`
	Sum        int64      `json:"sum"`
	Units      int        `json:"units"`
	Before     *int64     `json:"before,omitempty"`
	After      *int64     `json:"after,omitempty"`
	Others     *int64     `json:"others,omitempty"`
	KnownSince *time.Time `json:"knownSince,omitempty"`
	List       []StopItem `json:"list"`
	Counted    StopUnits  `json:"-"`
	Days       []StopDay  `json:"-"`
}

type StopUnits struct{ Sessions, Cards int }

type stopUnit struct {
	id   string
	card bool
}

type StopItem struct {
	ID         string       `json:"-"`
	From       time.Time    `json:"from"`
	To         time.Time    `json:"to"`
	Open       bool         `json:"open,omitempty"`
	UnknownEnd bool         `json:"unknownEnd,omitempty"`
	Agent      string       `json:"agent"`
	Name       string       `json:"name,omitempty"`
	Reset      *time.Time   `json:"reset,omitempty"`
	Clock      int64        `json:"clock"`
	Sum        int64        `json:"sum"`
	Before     *int64       `json:"before,omitempty"`
	After      *int64       `json:"after,omitempty"`
	Others     *int64       `json:"others,omitempty"`
	All        bool         `json:"all,omitempty"`
	Members    []StopMember `json:"members"`
	Counted    StopUnits    `json:"-"`

	spans []span
	held  []span
}

type StopMember struct {
	ID         string    `json:"-"`
	Session    string    `json:"session,omitempty"`
	Turn       int       `json:"turn,omitempty"`
	Card       string    `json:"card,omitempty"`
	Number     int       `json:"number,omitempty"`
	Part       int       `json:"part,omitempty"`
	Title      string    `json:"title,omitempty"`
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	Open       bool      `json:"open,omitempty"`
	UnknownEnd bool      `json:"unknownEnd,omitempty"`
	Why        string    `json:"why,omitempty"`
	Hidden     bool      `json:"-"`
	Left       bool      `json:"-"`
}

type StripPart struct {
	Limit bool
	Share
}

type StopDay struct {
	Day       time.Time
	Work      int64
	Stopped   int64
	WorkSpans []Share
	StopSpans []Share
}

type Share struct{ From, To float64 }

func WithLimitRows(stops []Stop, rows []Row) []Stop {
	return append(slices.Clone(stops), limitRows(stops, rows)...)
}

func SessionStops(members []StopSpan) *StopReport {
	r := stopsIn(members, nil, span{})
	if len(r.List) == 0 {
		return nil
	}
	return r
}

func StopsOf(members []StopSpan, rows []Row, f Filter, k Clock) *StopReport {
	period := span{from: f.From(k.Now).UnixMilli(), to: k.Now.UnixMilli()}
	stopped := map[turnKey]bool{}
	var taken []StopSpan
	for _, m := range members {
		if m.Session != "" {
			stopped[turnKey{session: m.Session, turn: m.Turn}] = true
		}
		if f.takes(m.Agent, m.Model) {
			taken = append(taken, m)
		}
	}
	work := workOf(rows, stopped, Filter{}, period)
	r := stopsIn(taken, work, period)
	if !k.Stops.IsZero() {
		r.KnownSince = &k.Stops
	}
	if len(r.List) > 0 {
		r.Days = stopDays(workOf(rows, stopped, f, period), r.spans(), period, k.Zone)
	}
	return r
}

func (r *StopReport) WithoutHidden(caller string) *StopReport {
	if r == nil {
		return nil
	}
	out := *r
	out.List = slices.Clone(r.List)
	for i := range out.List {
		members := slices.Clone(out.List[i].Members)
		for j, m := range members {
			if m.Hidden && m.Session != caller {
				members[j].Session, members[j].Turn = "", 0
			}
		}
		out.List[i].Members = members
	}
	return &out
}

func stopsIn(members []StopSpan, work []span, period span) *StopReport {
	cut := period.to > period.from
	var inside []StopSpan
	for _, m := range members {
		if cut {
			at := m.span()
			if at.to < period.from || at.from > period.to || at.to == period.from && at.from < at.to {
				continue
			}
			at = at.within(period)
			m.From, m.To = clockTime(at.from), clockTime(at.to)
		}
		inside = append(inside, m)
	}
	r := &StopReport{List: []StopItem{}}
	var counted []StopSpan
	var held []span
	parts := true
	for _, g := range GroupStops(inside) {
		g.Members = longEnough(g.Members)
		if len(g.Members) == 0 {
			continue
		}
		item := itemOf(g, work, cut)
		if !item.UnknownEnd && ms(item.Clock) < agentsapi.LimitLeast {
			continue
		}
		counted = append(counted, g.Members...)
		if item.Clock > 0 {
			held, parts = append(held, item.held...), parts && item.Before != nil
		}
		r.List = append(r.List, item)
	}
	slices.SortStableFunc(r.List, func(a, b StopItem) int { return cmp.Or(b.From.Compare(a.From), b.To.Compare(a.To)) })
	whole, units := r.spans(), byUnit(counted)
	r.Clock, r.Units = lengthOf(whole), len(units)
	r.Sum, r.Counted = sumOfUnits(units)
	if parts && r.Clock > 0 {
		r.Before, r.After = splitAt(union(held), r.Clock)
	}
	if cut {
		r.Others = new(common(work, whole))
	}
	return r
}

func itemOf(g StopGroup, work []span, workspace bool) StopItem {
	item := StopItem{ID: g.Members[0].ID, Agent: g.Limit.Runtime, Name: g.Limit.Name, From: g.Members[0].From, UnknownEnd: true, spans: g.spans()}
	if !g.Limit.Reset.IsZero() {
		item.Reset = &g.Limit.Reset
	}
	for _, m := range g.Members {
		item.To = latest(item.To, m.To)
		item.Open = item.Open || m.Open
		item.UnknownEnd = item.UnknownEnd && m.Unknown
	}
	for _, m := range oneForCard(g.Members) {
		item.Members = append(item.Members, StopMember{
			ID: m.ID, Session: m.Session, Turn: m.Turn, Card: m.Card, Number: m.Number, Part: m.Part, Title: m.Title,
			From: m.From, To: m.To, Open: m.Open, UnknownEnd: m.Unknown, Why: m.Why, Hidden: m.Hidden, Left: m.left(),
		})
	}
	item.Clock = lengthOf(item.spans)
	item.Sum, item.Counted = sumOfUnits(byUnit(g.Members))
	if held, known := g.held(); known && !item.UnknownEnd {
		item.held = held
		item.Before, item.After = splitAt(held, item.Clock)
	}
	if workspace && !item.UnknownEnd {
		item.Others = new(common(work, item.spans))
		item.All = ms(*item.Others) < agentsapi.LimitLeast
	}
	return item
}

func (s StopSpan) left() bool {
	given := s.End.IsZero() || s.Why == WhyCancelled || s.Why == WhyClosed
	return given && s.Session != "" && !s.Open && !s.Unknown
}

func StripOf(rows []Row, r *StopReport) []StripPart {
	if r == nil {
		return nil
	}
	turns := make([]span, 0, len(rows))
	for _, row := range rows {
		turns = append(turns, span{from: row.From.UnixMilli(), to: row.To.UnixMilli()})
	}
	turns = union(turns)
	stops := outside(r.spans(), turns)
	whole := float64(lengthOf(turns) + lengthOf(stops))
	if lengthOf(stops) == 0 {
		return nil
	}
	var out []StripPart
	at := int64(0)
	for len(turns)+len(stops) > 0 {
		limit := len(turns) == 0 || len(stops) > 0 && stops[0].from < turns[0].from
		list := &turns
		if limit {
			list = &stops
		}
		from := at
		at += (*list)[0].to - (*list)[0].from
		*list = (*list)[1:]
		if n := len(out); n > 0 && out[n-1].Limit == limit {
			out[n-1].To = float64(at) / whole
			continue
		}
		out = append(out, StripPart{Limit: limit, Share: Share{From: float64(from) / whole, To: float64(at) / whole}})
	}
	return out
}

func outside(list, cut []span) []span {
	var out []span
	for _, s := range list {
		for _, c := range cut {
			if s.overlap(c) == 0 {
				continue
			}
			if c.from > s.from {
				out = append(out, span{from: s.from, to: c.from})
			}
			s.from = min(c.to, s.to)
		}
		if s.from < s.to {
			out = append(out, s)
		}
	}
	return out
}

func byUnit(members []StopSpan) map[stopUnit][]span {
	units := map[stopUnit][]span{}
	for _, m := range members {
		if !m.Unknown {
			units[m.unit()] = append(units[m.unit()], m.span())
		}
	}
	return units
}

func sumOfUnits(units map[stopUnit][]span) (sum int64, counted StopUnits) {
	for u, list := range units {
		sum += lengthOf(union(list))
		if u.card {
			counted.Cards++
		} else {
			counted.Sessions++
		}
	}
	return sum, counted
}

func longEnough(members []StopSpan) []StopSpan {
	units := byUnit(members)
	return slices.DeleteFunc(members, func(m StopSpan) bool {
		return !m.Unknown && ms(lengthOf(union(units[m.unit()]))) < agentsapi.LimitLeast
	})
}

func oneForCard(members []StopSpan) []StopSpan {
	var out, cards []StopSpan
	for _, m := range members {
		if m.Session == "" {
			cards = append(cards, m)
			continue
		}
		out = append(out, m)
	}
	for _, c := range cards {
		i := slices.IndexFunc(out, func(m StopSpan) bool {
			return m.Session != "" && m.Card == c.Card && !m.From.After(c.To) && !c.From.After(m.To)
		})
		if i < 0 {
			out = append(out, c)
			continue
		}
		out[i] = out[i].withCard(c)
	}
	slices.SortStableFunc(out, func(a, b StopSpan) int { return a.From.Compare(b.From) })
	return out
}

func (s StopSpan) withCard(c StopSpan) StopSpan {
	if c.From.Before(s.From) {
		s.From = c.From
	}
	if s.Unknown {
		s.To, s.Open, s.Unknown = c.To, c.Open, c.Unknown
		return s
	}
	s.To, s.Open = latest(s.To, c.To), s.Open || c.Open
	return s
}

func (r *StopReport) spans() []span {
	var out []span
	for _, i := range r.List {
		out = append(out, i.spans...)
	}
	return union(out)
}

func splitAt(held []span, whole int64) (before, after *int64) {
	b := lengthOf(held)
	return &b, new(whole - b)
}

func workOf(rows []Row, stopped map[turnKey]bool, f Filter, period span) []span {
	var out []span
	for _, r := range rows {
		whole := span{from: r.From.UnixMilli(), to: r.To.UnixMilli()}
		if whole.to <= period.from || whole.from >= period.to || !f.takes(r.Agent, r.Model) || r.refused(stopped) {
			continue
		}
		at := whole.from
		for _, idle := range r.Idle {
			out = append(out, span{from: at, to: whole.from + idle[0]}.within(period))
			at = whole.from + idle[1]
		}
		out = append(out, span{from: at, to: max(at, whole.to)}.within(period))
	}
	return union(slices.DeleteFunc(out, func(s span) bool { return s.from >= s.to }))
}

func (r Row) refused(stopped map[turnKey]bool) bool {
	wrote := r.Tokens != nil && r.Tokens.Out > 0
	return stopped[r.key()] && !r.Own && !wrote && r.To.Sub(r.From) < refusedShort
}

func common(a, b []span) int64 {
	sum := int64(0)
	for _, x := range a {
		for _, y := range b {
			sum += x.overlap(y)
		}
	}
	return sum
}

func stopDays(work, stops []span, period span, zone *time.Location) []StopDay {
	if zone == nil {
		zone = time.UTC
	}
	var out []StopDay
	first := clockTime(period.from).In(zone)
	for d := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, zone); d.UnixMilli() < period.to; {
		next := time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, zone)
		whole := span{from: d.UnixMilli(), to: next.UnixMilli()}
		day := StopDay{Day: d}
		day.Work, day.WorkSpans = sharesOf(work, whole)
		day.Stopped, day.StopSpans = sharesOf(stops, whole)
		out = append(out, day)
		d = next
	}
	return out
}

func sharesOf(list []span, whole span) (int64, []Share) {
	sum, length := int64(0), float64(whole.to-whole.from)
	var out []Share
	for _, s := range list {
		if s.overlap(whole) == 0 {
			continue
		}
		s = s.within(whole)
		sum += s.to - s.from
		share := Share{From: float64(s.from-whole.from) / length, To: float64(s.to-whole.from) / length}
		if n := len(out); n > 0 && share.From-out[n-1].To < shareJoin {
			out[n-1].To = share.To
			continue
		}
		out = append(out, share)
	}
	return sum, out
}

func clockTime(at int64) time.Time {
	return time.UnixMilli(at).UTC()
}

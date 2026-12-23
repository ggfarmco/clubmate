package turntimes

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"
)

const (
	day            = 24 * time.Hour
	closedLogs     = 30 * day
	p95Calls       = 20
	sharePoints    = 10
	maxNames       = 300
	estimatedShare = 10

	WhyOtherMeasure = "measured in another way before"

	PartTools   = "tools"
	PartModel   = "model"
	PartUser    = "user"
	PartChild   = "child"
	PartQueue   = "queue"
	PartChecks  = "checks"
	PartUnknown = "unknown"
)

type Filter struct {
	Days  int
	Agent string
	Model string
}

type Clock struct {
	Now   time.Time
	Since time.Time
	First time.Time
	Stops time.Time
	Zone  *time.Location
}

type Report struct {
	From       time.Time   `json:"from"`
	To         time.Time   `json:"to"`
	Turns      int         `json:"turns"`
	Sessions   int         `json:"sessions"`
	Total      int64       `json:"total"`
	Parts      Parts       `json:"parts"`
	Estimated  bool        `json:"estimated"`
	Exact      int         `json:"exactCalls"`
	Guessed    int         `json:"estimatedCalls"`
	Limit      int64       `json:"limit,omitempty"`
	Tools      []ToolStat  `json:"tools"`
	Inner      []ToolStat  `json:"inner,omitempty"`
	InnerCalls int         `json:"innerCalls,omitempty"`
	Tokens     *Tokens     `json:"tokens,omitempty"`
	Known      int         `json:"known"`
	KnownWas   int         `json:"knownWas,omitempty"`
	Cut        int         `json:"cut,omitempty"`
	CutTurns   []int       `json:"cutTurns,omitempty"`
	Prev       *Previous   `json:"prev,omitempty"`
	First      *time.Time  `json:"first,omitempty"`
	Stops      *StopReport `json:"stops,omitempty"`
	Standing   bool        `json:"-"`
	Strip      []StripPart `json:"-"`
	TurnList   []TurnRef   `json:"-"`
	Agents     []string    `json:"-"`
	Models     []string    `json:"-"`
}

type ToolStat struct {
	Name        string    `json:"name"`
	Calls       int       `json:"calls"`
	Estimated   int       `json:"estimated,omitempty"`
	Total       *int64    `json:"total,omitempty"`
	Median      *int64    `json:"median,omitempty"`
	P95         *int64    `json:"p95,omitempty"`
	Longest     *Longest  `json:"longest,omitempty"`
	Wait        int64     `json:"wait,omitempty"`
	Failed      int       `json:"failed"`
	Unfinished  int       `json:"unfinished,omitempty"`
	Background  int       `json:"background,omitempty"`
	NotMeasured int       `json:"notMeasured,omitempty"`
	NeverRan    int       `json:"neverRan,omitempty"`
	Tokens      int64     `json:"tokens,omitempty"`
	Was         *ToolStat `json:"was,omitempty"`
	Why         string    `json:"why,omitempty"`
}

type Longest struct {
	Session   string `json:"session,omitempty"`
	Turn      int    `json:"turn,omitempty"`
	Call      string `json:"call,omitempty"`
	Ms        int64  `json:"ms"`
	Estimated bool   `json:"estimated,omitempty"`
	Hidden    bool   `json:"-"`
}

type Previous struct {
	Ready   bool      `json:"ready"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to,omitzero"`
	Turns   int       `json:"turns,omitempty"`
	Total   int64     `json:"total,omitempty"`
	Parts   *Parts    `json:"parts,omitempty"`
	Tokens  *Tokens   `json:"tokens,omitempty"`
	Differs []string  `json:"differs,omitempty"`
	Why     string    `json:"why,omitempty"`
}

type TurnRef struct {
	Turn int
	Live bool
}

type tally struct {
	Tool
	runs []int64
	est  int
	top  *Longest
}

type total struct {
	rows     []Row
	parts    Parts
	ms       int64
	limit    int64
	tokens   *Tokens
	turns    map[turnKey]bool
	known    map[turnKey]bool
	cut      map[turnKey]bool
	sessions map[string]bool
	tools    map[string]*tally
	inner    map[string]*tally
}

type turnKey struct {
	session string
	turn    int
}

func Session(rows []Row, turn int, live *Row) Report {
	rows = slices.Clone(rows)
	if live != nil {
		rows = append(rows, *live)
	}
	slices.SortStableFunc(rows, func(a, b Row) int { return a.From.Compare(b.From) })
	var list []TurnRef
	for _, r := range rows {
		isLive := live != nil && r.ID == live.ID
		if i := slices.IndexFunc(list, func(t TurnRef) bool { return t.Turn == r.Turn }); i >= 0 {
			list[i].Live = list[i].Live || isLive
			continue
		}
		list = append(list, TurnRef{Turn: r.Turn, Live: isLive})
	}
	if turn > 0 {
		rows = slices.DeleteFunc(rows, func(r Row) bool { return r.Turn != turn })
	}
	r := sumOf(rows).report()
	r.TurnList = list
	agents, models := map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		agents[row.Agent], models[row.Model] = true, true
	}
	delete(agents, "")
	delete(models, "")
	r.Agents, r.Models = slices.Sorted(maps.Keys(agents)), slices.Sorted(maps.Keys(models))
	if len(rows) > 0 {
		r.From = rows[0].From
		r.To = slices.MaxFunc(rows, func(a, b Row) int { return a.To.Compare(b.To) }).To
	}
	return r
}

func Period(rows []Row, f Filter, k Clock) Report {
	now, since := k.Now, k.Since
	span := f.span()
	from, before := f.From(now), f.From(now).Add(-span)
	first := now
	if !k.First.IsZero() {
		first = k.First
	}
	agents, models := map[string]bool{}, map[string]bool{}
	var current, previous []Row
	for _, r := range rows {
		if r.From.Before(first) {
			first = r.From
		}
		here := !r.From.Before(from) && !r.From.After(now)
		if here && r.Agent != "" {
			agents[r.Agent] = true
		}
		if here && r.Model != "" {
			models[r.Model] = true
		}
		if !f.takes(r.Agent, r.Model) {
			continue
		}
		switch {
		case here:
			current = append(current, r)
		case !r.From.Before(before) && r.From.Before(from):
			previous = append(previous, r)
		}
	}
	for name, set := range map[string]map[string]bool{f.Agent: agents, f.Model: models} {
		if name != "" {
			set[name] = true
		}
	}
	cur := sumOf(current)
	r := cur.report()
	r.CutTurns = nil
	r.From, r.To, r.First = from, now, &first
	r.Agents, r.Models = slices.Sorted(maps.Keys(agents)), slices.Sorted(maps.Keys(models))
	r.compare(cur, previous, before, comparisonStart(first, since, span), since)
	return r
}

func (f Filter) From(now time.Time) time.Time {
	return now.Add(-f.span())
}

func (f Filter) span() time.Duration {
	return time.Duration(f.Days) * day
}

func (f Filter) takes(agent, model string) bool {
	return (f.Agent == "" || agent == f.Agent) && (f.Model == "" || model == f.Model)
}

func comparisonStart(first, since time.Time, span time.Duration) time.Time {
	if kept := since.Add(-closedLogs); kept.After(first) {
		first = kept
	}
	return first.Add(2 * span)
}

func (r *Report) compare(cur *total, previous []Row, before, ready, since time.Time) {
	r.Prev = &Previous{From: before, To: r.From}
	if ready.After(r.To) {
		r.Prev = &Previous{From: ready, Why: "no earlier period yet"}
		return
	}
	old := sumOf(previous)
	was := old.report()
	r.Prev.Ready, r.Prev.Turns, r.Prev.Total, r.Prev.Parts, r.Prev.Tokens = true, was.Turns, was.Total, &was.Parts, was.Tokens
	r.KnownWas = was.Known
	lineKnown := !before.Before(since)
	if was.Turns > 0 {
		if !sameMeasure(r.Exact, r.Guessed, was.Exact, was.Guessed) {
			r.Prev.Differs = append(r.Prev.Differs, PartTools, PartChecks)
		}
		if !lineKnown && r.Parts.Slot+r.Parts.Gate > 0 {
			r.Prev.Differs = append(r.Prev.Differs, PartQueue)
		}
	}
	for i := range r.Tools {
		t := &r.Tools[i]
		j := slices.IndexFunc(was.Tools, func(o ToolStat) bool { return o.Name == t.Name })
		if j < 0 {
			continue
		}
		o := was.Tools[j]
		o.Longest = o.Longest.bare()
		timed, oldTimed := t.Timed(), o.Timed()
		held := cur.tools[t.Name] != nil && cur.tools[t.Name].Line > 0
		if timed > 0 && oldTimed > 0 && (!sameMeasure(timed-t.Estimated, t.Estimated, oldTimed-o.Estimated, o.Estimated) || held && !lineKnown) {
			o.Total, o.Median, o.P95, o.Longest, o.Wait = nil, nil, nil, nil, 0
			t.Why = WhyOtherMeasure
		}
		t.Was = &o
	}
}

func (r Report) Live() bool {
	return slices.ContainsFunc(r.TurnList, func(t TurnRef) bool { return t.Live })
}

func (l *Longest) bare() *Longest {
	if l == nil {
		return nil
	}
	return &Longest{Ms: l.Ms, Estimated: l.Estimated}
}

func sameMeasure(exact, guessed, wasExact, wasGuessed int) bool {
	if exact+guessed == 0 || wasExact+wasGuessed == 0 {
		return true
	}
	share := func(a, b int) float64 { return 100 * float64(a) / float64(a+b) }
	return math.Abs(share(exact, guessed)-share(wasExact, wasGuessed)) <= sharePoints
}

func (t ToolStat) Timed() int {
	return t.Calls - t.NotMeasured - t.NeverRan
}

func (t ToolStat) Guess() bool {
	return t.Estimated*100 > estimatedShare*t.Calls
}

func sumOf(rows []Row) *total {
	s := &total{rows: rows, turns: map[turnKey]bool{}, known: map[turnKey]bool{}, cut: map[turnKey]bool{}, sessions: map[string]bool{}, tools: map[string]*tally{}, inner: map[string]*tally{}}
	for _, r := range rows {
		key := turnKey{session: r.Session, turn: r.Turn}
		s.turns[key], s.sessions[r.Session] = true, true
		if r.Cut {
			s.cut[key] = true
		}
		s.ms += r.To.Sub(r.From).Milliseconds()
		s.limit += r.Limit
		s.parts.add(r.Parts)
		if r.Tokens != nil {
			s.known[key] = true
			if s.tokens == nil {
				s.tokens = &Tokens{}
			}
			s.tokens.add(*r.Tokens)
		}
		gather(s.tools, r, r.Tools)
		gather(s.inner, r, r.Inner)
	}
	return s
}

func gather(set map[string]*tally, r Row, tools []Tool) {
	for _, t := range tools {
		x := set[t.Name]
		if x == nil {
			x = &tally{Tool: Tool{Name: t.Name}}
			set[t.Name] = x
		}
		x.merge(t, len(t.Estimated), append(slices.Clone(t.Exact), t.Estimated...))
		if t.Top != nil && (x.top == nil || t.Top.Run > x.top.Ms) {
			x.top = &Longest{Session: r.Session, Turn: r.Turn, Call: t.Top.Call, Ms: t.Top.Run, Estimated: t.Top.Estimated, Hidden: r.Hidden}
		}
	}
}

func (t *tally) merge(o Tool, estimated int, runs []int64) {
	t.runs = append(t.runs, runs...)
	t.est += estimated
	t.Wait += o.Wait
	t.Line += o.Line
	t.Failed += o.Failed
	t.Cut += o.Cut
	t.Background += o.Background
	t.NotMeasured += o.NotMeasured
	t.NeverRan += o.NeverRan
	t.Tokens += o.Tokens
}

func (s *total) report() Report {
	r := Report{Turns: len(s.turns), Sessions: len(s.sessions), Total: s.ms, Parts: s.parts, Limit: s.limit, Tokens: s.tokens, Known: len(s.known), Cut: len(s.cut)}
	for key := range s.cut {
		r.CutTurns = append(r.CutTurns, key.turn)
	}
	slices.Sort(r.CutTurns)
	for name, t := range s.tools {
		if name != waitTool {
			r.Exact += len(t.runs) - t.est
			r.Guessed += t.est
		}
	}
	r.Estimated = r.Guessed*100 > estimatedShare*(r.Exact+r.Guessed)
	r.Tools = stats(s.tools)
	r.Inner = stats(s.inner)
	for _, t := range r.Inner {
		r.InnerCalls += t.Calls
	}
	return r
}

func stats(set map[string]*tally) []ToolStat {
	out := make([]ToolStat, 0, len(set))
	for name, t := range set {
		if name != waitTool {
			out = append(out, t.stat())
		}
	}
	slices.SortFunc(out, ByTotal)
	if len(out) <= maxNames {
		return out
	}
	rest := &tally{Tool: Tool{Name: nameOther}}
	kept := make([]ToolStat, 0, maxNames)
	for _, t := range out {
		if t.Name != nameOther && len(kept) < maxNames-1 {
			kept = append(kept, t)
			continue
		}
		x := set[t.Name]
		rest.merge(x.Tool, x.est, x.runs)
		if x.top != nil && (rest.top == nil || x.top.Ms > rest.top.Ms) {
			rest.top = x.top
		}
	}
	out = append(kept, rest.stat())
	slices.SortFunc(out, ByTotal)
	return out
}

func ByTotal(a, b ToolStat) int {
	if (a.Total == nil) != (b.Total == nil) {
		if a.Total == nil {
			return 1
		}
		return -1
	}
	if a.Total != nil && *a.Total != *b.Total {
		return cmp.Compare(*b.Total, *a.Total)
	}
	return cmp.Or(cmp.Compare(b.Calls, a.Calls), cmp.Compare(a.Name, b.Name))
}

func (t *tally) stat() ToolStat {
	s := ToolStat{Name: t.Name, Calls: len(t.runs) + t.NotMeasured + t.NeverRan, Estimated: t.est, Wait: t.Wait, Failed: t.Failed, Unfinished: t.Cut, Background: t.Background, NotMeasured: t.NotMeasured, NeverRan: t.NeverRan, Tokens: t.Tokens, Longest: t.top}
	if len(t.runs) == 0 {
		return s
	}
	runs := slices.Sorted(slices.Values(t.runs))
	sum := int64(0)
	for _, ms := range runs {
		sum += ms
	}
	s.Total, s.Median = &sum, rank(runs, 0.5)
	if len(runs) >= p95Calls {
		s.P95 = rank(runs, 0.95)
	}
	return s
}

func rank(sorted []int64, p float64) *int64 {
	i := int(math.Ceil(p*float64(len(sorted)))) - 1
	return &sorted[max(0, i)]
}

package main

import (
	"clubmate/plugins/internal/agentsapi"
	"cmp"
	"math"
	"slices"
	"time"
)

type spendPlacer struct {
	board Board
	times cardTime
	final string
	lands map[string]bool
	byID  map[string]spendSession
	runs  []string
	talks map[string][]string
	now   time.Time
}

// cardSpend is what the sessions of a card cost. It takes the rows in three passes: who belongs to what, each piece to its step and agent, then the totals and shares.
func cardSpend(b Board, c Card, tm cardTime, sessions []spendSession, lands map[string]bool, weeks []agentsapi.SpendWeek, now time.Time) spendView {
	t := newSpendTally(placeSpend(b, tm, sessions, lands, now), weeks)
	for _, s := range sessions {
		t.add(s)
	}
	return t.total(c, sessions)
}

func placeSpend(b Board, tm cardTime, sessions []spendSession, lands map[string]bool, now time.Time) spendPlacer {
	p := spendPlacer{board: b, times: tm, lands: lands, byID: make(map[string]spendSession, len(sessions)), talks: map[string][]string{}, now: now}
	for _, s := range b.Steps {
		if s.Gate != nil && s.Gate.Final {
			p.final = s.ID
		}
	}
	for _, s := range sessions {
		p.byID[s.Session] = s
	}
	for _, s := range slices.SortedFunc(slices.Values(sessions), func(x, y spendSession) int { return x.CreatedAt.Compare(y.CreatedAt) }) {
		switch {
		case s.Step == retroStep:
			if p.retroRun(s) == s.Session {
				p.runs = append(p.runs, s.Session)
			}
		case aside(s.Step):
			p.talks[s.Step] = append(p.talks[s.Step], s.Session)
		}
	}
	return p
}

// spendTally gathers the pieces of a card by step and by agent.
type spendTally struct {
	p      spendPlacer
	weeks  []agentsapi.SpendWeek
	steps  map[string]*spendStep
	agents map[Address]*spendAgent
	visits map[Address]map[spendPlace]bool
	own    map[string]bool
	view   spendView
}

func newSpendTally(p spendPlacer, weeks []agentsapi.SpendWeek) *spendTally {
	return &spendTally{p: p, weeks: weeks, steps: map[string]*spendStep{}, agents: map[Address]*spendAgent{}, visits: map[Address]map[spendPlace]bool{}, own: map[string]bool{}, view: spendView{Weekly: true}}
}

func (t *spendTally) step(id, stored string) *spendStep {
	if t.steps[id] == nil {
		group, ok := groupOf(t.p.board, id)
		if !ok {
			group = cmp.Or(stored, groupCode)
		}
		visits := len(t.p.times.of(id))
		if aside(id) {
			visits = len(t.p.runsOf(id))
		}
		t.steps[id] = &spendStep{ID: id, Group: group, Visits: make([]amount, visits), Sessions: make([][]string, visits), Held: make([][]spendSession, visits)}
	}
	return t.steps[id]
}

func (t *spendTally) agent(by Address) *spendAgent {
	if t.agents[by] == nil {
		t.agents[by], t.visits[by] = &spendAgent{By: by}, map[spendPlace]bool{}
	}
	return t.agents[by]
}

func (t *spendTally) add(s spendSession) {
	by := t.p.ranBy(s)
	if s.Under == agentsapi.SpendHandoff && by != ranRetros {
		s.By = by
	}
	t.agent(by)
	if by == ranReviewers && s.Under == agentsapi.SpendGate || (by == ranRetros || by == ranTalks) && s.Parent == "" {
		t.visits[by][spendPlace{Step: s.Session}] = true
	}
	if at := t.p.place(s, s.CreatedAt, s.CreatedAt); at.linked() && s.rooted() {
		t.step(at.Step, s.Group).keep(at, s)
	}
	for _, piece := range s.Pieces {
		t.addPiece(s, by, piece)
	}
	t.addUnpriced(s)
}

func (t *spendTally) addPiece(s spendSession, by Address, piece agentsapi.SpendPiece) {
	at := t.p.place(s, piece.From, piece.At)
	step := t.step(at.Step, s.Group)
	step.take(at, piece)
	step.hold(at, s)
	step.keep(at, s)
	t.own[at.Step] = t.own[at.Step] || s.Under != agentsapi.SpendChild
	t.agent(by).USD += piece.USD
	if at.Part != placeAgain && by != ranReviewers && by != ranRetros && by != ranTalks {
		t.visits[by][spendPlace{Step: at.Step, Visit: at.Visit}] = true
	}
	rate, known := rateAt(t.weeks, piece.At)
	t.view.Week += piece.USD * rate
	t.view.Weekly = t.view.Weekly && known
	t.view.USD += piece.USD
}

// unpriced says why work of a session has no price. No price is never a zero: the step names it, and its sum stays without it.
type unpriced int

const (
	pricedAll unpriced = iota
	priceNotReported
	priceComes
	priceLost
)

func (s spendSession) unpriced() unpriced {
	switch {
	case s.Open.IsZero() && !(s.Missing && len(s.Pieces) == 0):
		return pricedAll
	case !s.Reports:
		return priceNotReported
	case !s.Closed && !s.Gone:
		return priceComes
	}
	return priceLost
}

func (t *spendTally) addUnpriced(s spendSession) {
	why := s.unpriced()
	if why == pricedAll {
		return
	}
	from := s.Open
	if from.IsZero() {
		from = s.CreatedAt
	}
	to := from
	if !s.Closed && !s.Gone {
		to = later(t.p.now, from)
	}
	at := t.p.place(s, from, to)
	step := t.step(at.Step, s.Group)
	step.hold(at, s)
	step.keep(at, s)
	step.miss(why, s)
}

func (s *spendStep) miss(why unpriced, run spendSession) {
	seat := 0
	if run.Seat {
		seat = 1
	}
	switch why {
	case priceNotReported:
		if !slices.Contains(s.Silent, run.Agent) {
			s.Silent = append(s.Silent, run.Agent)
		}
	case priceComes:
		s.Running++
		s.Seats.Running += seat
	case priceLost:
		s.Lost++
		s.Seats.Lost += seat
	}
}

func (t *spendTally) total(c Card, sessions []spendSession) spendView {
	if retro := t.steps[retroStep]; retro != nil {
		retro.Runs, retro.Spans = len(t.p.runs), t.p.runSpans(sessions)
	}
	for id, runs := range t.p.talks {
		if t.steps[id] != nil {
			t.steps[id].Runs = len(runs)
		}
	}
	view := t.view
	view.Known = view.USD > 0
	view.Shares = view.Known && c.State == stateDone
	for id, s := range t.steps {
		s.Children = s.USD > 0 && !t.own[id]
		view.Shares = view.Shares && s.Running == 0 && s.Lost == 0
		view.Steps = append(view.Steps, *s)
	}
	sortSteps(view.Steps, spendOrder(t.p.board))
	for by, a := range t.agents {
		if a.Visits = len(t.visits[by]); a.USD > 0 {
			view.Agents = append(view.Agents, *a)
		}
	}
	sortAgents(view.Agents)
	view.round()
	return view
}

// sortSteps puts the steps in the order of the board. A step that the board no longer has comes just before the last one, the retro.
func sortSteps(steps []spendStep, order []string) {
	rank := func(id string) int {
		if i := slices.Index(order, id); i >= 0 {
			return 2 * i
		}
		return 2*len(order) - 3
	}
	slices.SortFunc(steps, func(x, y spendStep) int { return cmp.Or(cmp.Compare(rank(x.ID), rank(y.ID)), cmp.Compare(x.ID, y.ID)) })
}

func spendOrder(b Board) []string {
	var out []string
	for _, id := range routeOrder(b) {
		out = append(out, id, agentsapi.TalkStep(id))
	}
	return append(out, retroStep)
}

func (p spendPlacer) runsOf(step string) []string {
	if step == retroStep {
		return p.runs
	}
	return p.talks[step]
}

func (p spendPlacer) ranBy(s spendSession) Address {
	for {
		switch {
		case s.Step == retroStep:
			return ranRetros
		case aside(s.Step):
			return ranTalks
		case s.Under == agentsapi.SpendGate:
			return ranReviewers
		}
		parent, ok := p.byID[s.Parent]
		if !ok {
			return s.By
		}
		s = parent
	}
}

func (p spendPlacer) retroRun(s spendSession) string {
	for {
		parent, ok := p.byID[s.Parent]
		if !ok || parent.Step != retroStep {
			return s.Session
		}
		s = parent
	}
}

func (p spendPlacer) runSpans(sessions []spendSession) []timePart {
	out := make([]timePart, len(p.runs))
	for _, s := range sessions {
		i := slices.Index(p.runs, p.retroRun(s))
		if s.Step != retroStep || i < 0 {
			continue
		}
		for _, piece := range s.Pieces {
			if out[i].From.IsZero() || piece.From.Before(out[i].From) {
				out[i].From = piece.From
			}
			out[i].To = later(out[i].To, piece.At)
		}
	}
	return out
}

func (p spendPlacer) place(s spendSession, from, to time.Time) spendPlace {
	parent, ok := p.byID[s.Parent]
	switch {
	case s.Step == retroStep:
		return spendPlace{Step: retroStep, Part: placeVisit, Visit: max(slices.Index(p.runs, p.retroRun(s)), 0)}
	case aside(s.Step) && !ok:
		return spendPlace{Step: s.Step, Part: placeVisit, Visit: max(slices.Index(p.talks[s.Step], s.Session), 0)}
	case !ok:
		return p.own(s, from, to)
	case s.Under == agentsapi.SpendHandoff:
		return p.place(parent, from, to)
	}
	held, until := s.CreatedAt, s.CreatedAt
	if i := slices.IndexFunc(parent.Pieces, func(q agentsapi.SpendPiece) bool { return !q.At.Before(s.CreatedAt) }); i >= 0 {
		held, until = parent.Pieces[i].From, parent.Pieces[i].At
	} else if !parent.Open.IsZero() {
		held, until = parent.Open, later(p.now, parent.Open)
	}
	at := p.place(parent, held, until)
	if s.Under == agentsapi.SpendGate && at.Part == placeLanding {
		at.Part = placeReview
	}
	return at
}

func (p spendPlacer) own(s spendSession, from, to time.Time) spendPlace {
	if i := overlapping(p.times.of(s.Step), from, to); i >= 0 {
		return spendPlace{Step: s.Step, Part: placeVisit, Visit: i}
	}
	if p.landed(s) && p.final != "" {
		if i := overlapping(p.times.of(p.final), from, to); i >= 0 {
			return spendPlace{Step: p.final, Part: placeLanding, Visit: i}
		}
	}
	return spendPlace{Step: s.Step, Part: placeAgain}
}

func (p spendPlacer) landed(s spendSession) bool {
	if len(p.lands) > 0 {
		return p.lands[s.Session]
	}
	group, ok := groupOf(p.board, s.Step)
	return ok && group == groupCode
}

func overlapping(visits []timeVisit, from, to time.Time) int {
	best, most := -1, time.Duration(0)
	for i, v := range visits {
		shared := earlier(to, v.To).Sub(later(from, v.From))
		if shared < 0 || shared == 0 && to.After(from) || best >= 0 && shared <= most {
			continue
		}
		best, most = i, shared
	}
	return best
}

func (s *spendStep) take(at spendPlace, piece agentsapi.SpendPiece) {
	s.USD += piece.USD
	switch at.Part {
	case placeVisit:
		s.Visits[at.Visit].USD += piece.USD
	case placeAgain:
		s.Again.USD += piece.USD
		s.Asks = append(s.Asks, piece.From)
	case placeLanding:
		s.Landing.USD += piece.USD
	case placeReview:
		s.Review.USD += piece.USD
	}
}

func (s *spendStep) hold(at spendPlace, run spendSession) {
	if at.Part != placeVisit || !run.rooted() {
		return
	}
	for _, id := range []string{run.Parent, run.Session} {
		if id != "" && !slices.Contains(s.Sessions[at.Visit], id) {
			s.Sessions[at.Visit] = append(s.Sessions[at.Visit], id)
		}
	}
}

func (s *spendStep) keep(at spendPlace, run spendSession) {
	if !at.linked() || !run.rooted() || slices.ContainsFunc(s.Held[at.Visit], func(h spendSession) bool { return h.Session == run.Session }) {
		return
	}
	s.Held[at.Visit] = append(s.Held[at.Visit], run)
}

func (s spendSession) rooted() bool {
	return s.Parent == "" || s.Under == agentsapi.SpendHandoff
}

func rateAt(weeks []agentsapi.SpendWeek, at time.Time) (float64, bool) {
	sec := at.Unix()
	for _, w := range weeks {
		if sec >= w.From && sec < max(w.To, w.From+1) {
			return w.Rate, true
		}
	}
	return 0, false
}

func (v *spendView) round() {
	v.Tenths = int(math.Round(v.USD * 10))
	v.Groups = map[string]amount{}
	parts := make([]*amount, 0, len(spendGroups))
	groups := map[string]*amount{}
	for _, g := range spendGroups {
		groups[g] = &amount{}
		parts = append(parts, groups[g])
	}
	for i := range v.Steps {
		groups[v.Steps[i].Group].USD += v.Steps[i].USD
	}
	if v.USD > 0 {
		v.Percent = 100
	}
	shareOut(v.amount, parts)
	for _, g := range spendGroups {
		if groups[g].USD > 0 {
			v.Groups[g] = *groups[g]
		}
		var steps []*amount
		for i := range v.Steps {
			if v.Steps[i].Group == g {
				steps = append(steps, &v.Steps[i].amount)
			}
		}
		shareOut(*groups[g], steps)
	}
	for i := range v.Steps {
		v.Steps[i].round()
		v.Repeat.USD += v.Steps[i].Repeat.USD
		v.Repeat.Tenths += v.Steps[i].Repeat.Tenths
	}
	v.Repeat.Percent = percentOf(v.Repeat.USD, v.USD)
	agents := make([]*amount, 0, len(v.Agents))
	for i := range v.Agents {
		agents = append(agents, &v.Agents[i].amount)
	}
	shareOut(v.amount, agents)
}

func (s *spendStep) round() {
	parts := make([]*amount, 0, len(s.Visits)+3)
	for i := range s.Visits {
		parts = append(parts, &s.Visits[i])
	}
	shareOut(s.amount, append(parts, &s.Again, &s.Landing, &s.Review))
	if len(s.Visits) < 2 || aside(s.ID) {
		return
	}
	for _, v := range s.Visits[1:] {
		s.Repeat.USD += v.USD
		s.Repeat.Tenths += v.Tenths
		s.Repeat.Percent += v.Percent
	}
}

func shareOut(whole amount, parts []*amount) {
	raw := make([]float64, 0, len(parts))
	for _, p := range parts {
		raw = append(raw, p.USD)
	}
	tenths, percents := apportion(whole.Tenths, raw), apportion(whole.Percent, raw)
	for i, p := range parts {
		p.Tenths, p.Percent = tenths[i], percents[i]
	}
}

func apportion(whole int, raw []float64) []int {
	out := make([]int, len(raw))
	sum := 0.0
	for _, r := range raw {
		sum += r
	}
	if sum <= 0 {
		return out
	}
	rest := make([]float64, len(raw))
	order := make([]int, len(raw))
	left := whole
	for i, r := range raw {
		exact := r / sum * float64(whole)
		out[i] = int(math.Floor(exact + 1e-9))
		rest[i] = math.Max(exact-float64(out[i]), 0)
		order[i] = i
		left -= out[i]
	}
	slices.SortStableFunc(order, func(x, y int) int {
		if math.Abs(rest[x]-rest[y]) > 1e-9 {
			return cmp.Compare(rest[y], rest[x])
		}
		return cmp.Compare(raw[y], raw[x])
	})
	for _, i := range order {
		if left <= 0 {
			break
		}
		if raw[i] > 0 {
			out[i]++
			left--
		}
	}
	return out
}

func sortAgents(agents []spendAgent) {
	last := []Address{ranTalks, ranReviewers, ranRetros}
	slices.SortFunc(agents, func(x, y spendAgent) int {
		return cmp.Or(cmp.Compare(slices.Index(last, x.By), slices.Index(last, y.By)), cmp.Compare(y.USD, x.USD), cmp.Compare(x.By, y.By))
	})
}

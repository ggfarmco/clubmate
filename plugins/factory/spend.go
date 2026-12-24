package main

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	placeVisit   = "visit"
	placeAgain   = "again"
	placeLanding = "landing"
	placeReview  = "review"

	ranReviewers Address = "reviewers"
	ranRetros    Address = "retros"
	ranTalks     Address = "discussions"
)

var spendGroups = []string{groupPlanning, groupCode, groupChecks, groupRetro}

type amount struct {
	USD     float64
	Tenths  int
	Percent int
}

type spendPlace struct {
	Step  string
	Part  string
	Visit int
}

func (at spendPlace) linked() bool { return at.Part == placeVisit || at.Part == placeLanding }

type seatTurns struct{ Running, Lost int }

type spendStep struct {
	ID    string
	Group string
	amount
	Visits  []amount
	Again   amount
	Landing amount
	Review  amount
	Repeat  amount

	Asks     []time.Time
	Spans    []timePart
	Runs     int
	Running  int
	Lost     int
	Seats    seatTurns
	Silent   []string
	Children bool
	Sessions [][]string
	Held     [][]spendSession
}

func (s spendStep) timesOf(visit int) string {
	if visit >= len(s.Sessions) || len(s.Sessions[visit]) != 1 {
		return ""
	}
	return timesPage + s.Sessions[visit][0]
}

type spendAgent struct {
	By Address
	amount
	Visits int
}

type spendView struct {
	amount
	Known  bool
	Shares bool
	Groups map[string]amount
	Steps  []spendStep
	Agents []spendAgent
	Repeat amount
	Week   float64
	Weekly bool
}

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

func cardSpend(b Board, c Card, tm cardTime, sessions []spendSession, lands map[string]bool, weeks []agentsapi.SpendWeek, now time.Time) spendView {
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
		if s.Step == retroStep && p.retroRun(s) == s.Session {
			p.runs = append(p.runs, s.Session)
		}
		if s.Step != retroStep && aside(s.Step) {
			p.talks[s.Step] = append(p.talks[s.Step], s.Session)
		}
	}
	steps := map[string]*spendStep{}
	stepAt := func(id, stored string) *spendStep {
		if steps[id] == nil {
			group, ok := groupOf(b, id)
			if !ok {
				group = cmp.Or(stored, groupCode)
			}
			visits := len(tm.of(id))
			if aside(id) {
				visits = len(p.runsOf(id))
			}
			steps[id] = &spendStep{ID: id, Group: group, Visits: make([]amount, visits), Sessions: make([][]string, visits), Held: make([][]spendSession, visits)}
		}
		return steps[id]
	}
	agents := map[Address]*spendAgent{}
	seen := map[Address]map[spendPlace]bool{}
	own := map[string]bool{}
	view := spendView{Weekly: true}
	for _, s := range sessions {
		by := p.ranBy(s)
		if s.Under == agentsapi.SpendHandoff && by != ranRetros {
			s.By = by
		}
		if agents[by] == nil {
			agents[by], seen[by] = &spendAgent{By: by}, map[spendPlace]bool{}
		}
		if by == ranReviewers && s.Under == agentsapi.SpendGate || (by == ranRetros || by == ranTalks) && s.Parent == "" {
			seen[by][spendPlace{Step: s.Session}] = true
		}
		if at := p.place(s, s.CreatedAt, s.CreatedAt); at.linked() && s.rooted() {
			stepAt(at.Step, s.Group).keep(at, s)
		}
		for _, piece := range s.Pieces {
			at := p.place(s, piece.From, piece.At)
			stepAt(at.Step, s.Group).take(at, piece)
			stepAt(at.Step, s.Group).hold(at, s)
			stepAt(at.Step, s.Group).keep(at, s)
			own[at.Step] = own[at.Step] || s.Under != agentsapi.SpendChild
			agents[by].USD += piece.USD
			if at.Part != placeAgain && by != ranReviewers && by != ranRetros && by != ranTalks {
				seen[by][spendPlace{Step: at.Step, Visit: at.Visit}] = true
			}
			rate, known := rateAt(weeks, piece.At)
			view.Week += piece.USD * rate
			view.Weekly = view.Weekly && known
			view.USD += piece.USD
		}
		if !s.pending() {
			continue
		}
		from, live := s.Open, !s.Closed && !s.Gone
		if from.IsZero() {
			from = s.CreatedAt
		}
		to := from
		if live {
			to = later(now, from)
		}
		place := p.place(s, from, to)
		at := stepAt(place.Step, s.Group)
		at.hold(place, s)
		at.keep(place, s)
		switch {
		case !s.Reports:
			if !slices.Contains(at.Silent, s.Agent) {
				at.Silent = append(at.Silent, s.Agent)
			}
		case live:
			at.Running++
			if s.Seat {
				at.Seats.Running++
			}
		default:
			at.Lost++
			if s.Seat {
				at.Seats.Lost++
			}
		}
	}
	if retro := steps[retroStep]; retro != nil {
		retro.Runs, retro.Spans = len(p.runs), p.runSpans(sessions)
	}
	for id := range p.talks {
		if steps[id] != nil {
			steps[id].Runs = len(p.talks[id])
		}
	}
	view.Known = view.USD > 0
	view.Shares = view.Known && c.State == stateDone
	for id, s := range steps {
		s.Children = s.USD > 0 && !own[id]
		view.Shares = view.Shares && s.Running == 0 && s.Lost == 0
		view.Steps = append(view.Steps, *s)
	}
	order := spendOrder(b)
	rank := func(id string) int {
		if i := slices.Index(order, id); i >= 0 {
			return 2 * i
		}
		return 2*len(order) - 3
	}
	slices.SortFunc(view.Steps, func(x, y spendStep) int { return cmp.Or(cmp.Compare(rank(x.ID), rank(y.ID)), cmp.Compare(x.ID, y.ID)) })
	for by, a := range agents {
		if a.Visits = len(seen[by]); a.USD > 0 {
			view.Agents = append(view.Agents, *a)
		}
	}
	sortAgents(view.Agents)
	view.round()
	return view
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

func (s spendSession) pending() bool {
	return !s.Open.IsZero() || s.Missing && len(s.Pieces) == 0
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

func percentOf(part, whole float64) int {
	if whole <= 0 {
		return 0
	}
	return int(math.Round(part / whole * 100))
}

func (v spendView) step(id string) (spendStep, bool) {
	if i := slices.IndexFunc(v.Steps, func(s spendStep) bool { return s.ID == id }); i >= 0 {
		return v.Steps[i], true
	}
	return spendStep{}, false
}

func (v spendView) partial() bool {
	return slices.ContainsFunc(v.Steps, func(s spendStep) bool { return s.Running+s.Lost+len(s.Silent) > 0 })
}

func (v spendView) turnMissing() bool {
	return slices.ContainsFunc(v.Steps, func(s spendStep) bool { return s.Running+s.Lost > 0 })
}

type periodSpend struct {
	amount
	Cards   int
	Shared  int
	Partial bool
	Shares  bool
	Groups  map[string]amount
	Steps   []spendStep
	Agents  []spendAgent
	Repeat  amount
}

func sumSpend(b Board, views []spendView) periodSpend {
	out := periodSpend{Cards: len(views), Groups: map[string]amount{}}
	steps := map[string]*spendStep{}
	agents := map[Address]*spendAgent{}
	shared := amount{}
	groups := map[string]*amount{}
	for _, g := range spendGroups {
		groups[g] = &amount{}
	}
	for _, v := range views {
		out.Tenths += v.Tenths
		out.Partial = out.Partial || v.partial() || !v.Known
		if !v.Shares {
			continue
		}
		out.Shared++
		shared.USD += float64(v.Tenths)
		out.Repeat.Tenths += v.Repeat.Tenths
		for g, a := range v.Groups {
			groups[g].USD += float64(a.Tenths)
		}
		for _, s := range v.Steps {
			if steps[s.ID] == nil {
				steps[s.ID] = &spendStep{ID: s.ID, Group: s.Group}
			}
			steps[s.ID].USD += s.USD
			steps[s.ID].Runs += s.Runs
		}
		for _, a := range v.Agents {
			if agents[a.By] == nil {
				agents[a.By] = &spendAgent{By: a.By}
			}
			agents[a.By].USD += a.USD
			agents[a.By].Visits += a.Visits
		}
	}
	out.Shares = shared.USD > 0
	if !out.Shares {
		return out
	}
	shared.Percent, shared.Tenths = 100, int(shared.USD)
	parts := make([]*amount, 0, len(spendGroups))
	for _, g := range spendGroups {
		parts = append(parts, groups[g])
	}
	shareOut(shared, parts)
	for _, id := range spendOrder(b) {
		if s := steps[id]; s != nil {
			out.Steps = append(out.Steps, *s)
			delete(steps, id)
		}
	}
	gone := map[string]*spendStep{}
	for _, s := range steps {
		if gone[s.Group] == nil {
			gone[s.Group] = &spendStep{ID: removedSteps, Group: s.Group}
		}
		gone[s.Group].USD += s.USD
	}
	for _, g := range spendGroups {
		if gone[g] != nil {
			out.Steps = append(out.Steps, *gone[g])
		}
		if groups[g].USD > 0 {
			out.Groups[g] = *groups[g]
		}
		var in []*amount
		for i := range out.Steps {
			if out.Steps[i].Group == g {
				in = append(in, &out.Steps[i].amount)
			}
		}
		shareOut(*groups[g], in)
	}
	out.Repeat.Percent = percentOf(float64(out.Repeat.Tenths), shared.USD)
	var all []*amount
	for _, a := range agents {
		out.Agents = append(out.Agents, *a)
	}
	sortAgents(out.Agents)
	for i := range out.Agents {
		all = append(all, &out.Agents[i].amount)
	}
	shareOut(shared, all)
	return out
}

type spendMark struct {
	Build string
	Text  string
}

var spendMarks = []spendMark{
	{Build: "0.0.175", Text: "New sessions start without the advisor. One team retro per card now replaces separate retros. Compare earlier cards separately."},
}

func markedAt(m spendMark, cards []cardSpending) (time.Time, bool) {
	var at time.Time
	for _, c := range cards {
		for _, s := range c.Sessions {
			if buildSince(s.Build, m.Build) && (at.IsZero() || s.CreatedAt.Before(at)) {
				at = s.CreatedAt
			}
		}
	}
	return at, !at.IsZero()
}

func buildSince(build, since string) bool {
	number := func(text string) (n [3]int, ok bool) {
		text, _, _ = strings.Cut(text, " ")
		parts := strings.Split(text, ".")
		if len(parts) != len(n) {
			return n, false
		}
		for i, p := range parts {
			v, err := strconv.Atoi(p)
			if err != nil {
				return n, false
			}
			n[i] = v
		}
		return n, true
	}
	b, ok := number(build)
	s, _ := number(since)
	return ok && slices.Compare(b[:], s[:]) >= 0
}

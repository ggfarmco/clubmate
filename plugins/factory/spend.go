package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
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

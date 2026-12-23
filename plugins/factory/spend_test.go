package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

type realSpend struct {
	Agents   []Agent        `json:"agents"`
	Sessions []spendSession `json:"sessions"`
}

func loadRealSpend(t *testing.T) realSpend {
	raw, err := os.ReadFile("testdata/spend.json")
	require.NoError(t, err)
	var out realSpend
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func (r realSpend) of(card string) []spendSession {
	return slices.DeleteFunc(slices.Clone(r.Sessions), func(s spendSession) bool { return s.Card != card })
}

func realSpends(t *testing.T) (Board, []spendView) {
	real, spend := loadRealTimes(t), loadRealSpend(t)
	var out []spendView
	for _, c := range real.Cards {
		tm := cardTimes(real.Board, c.Card, nil, c.Moves, c.Requests, real.Now)
		out = append(out, cardSpend(real.Board, c.Card, tm, spend.of(withID(c.Card).ID), nil, nil, real.Now))
	}
	return real.Board, out
}

func (a amount) text() string {
	return fmt.Sprintf("%.1f %d%%", float64(a.Tenths)/10, a.Percent)
}

func groupLine(all amount, groups map[string]amount) string {
	words := []string{all.text()}
	for _, g := range spendGroups {
		if a, ok := groups[g]; ok {
			words = append(words, g+" "+a.text())
		}
	}
	return strings.Join(words, " | ")
}

func addsUp(t *testing.T, whole amount, parts []amount) {
	t.Helper()
	tenths, percent := 0, 0
	for _, p := range parts {
		tenths += p.Tenths
		percent += p.Percent
	}
	assert.Equal(t, []int{whole.Tenths, whole.Percent}, []int{tenths, percent})
}

func TestSpendOfTheRealCards(t *testing.T) {
	board, views := realSpends(t)
	one, two, three := views[0], views[1], views[2]

	assert.Equal(t, "64.5 100% | planning 8.6 13% | code 20.1 31% | checks 25.2 39% | retro 10.6 17%", groupLine(one.amount, one.Groups))
	assert.Equal(t, "84.2 100% | planning 3.0 3% | code 42.6 51% | checks 30.0 36% | retro 8.6 10%", groupLine(two.amount, two.Groups))
	assert.Equal(t, []string{"1.6 2%", "11.7 14%"}, []string{one.Repeat.text(), two.Repeat.text()})
	assert.True(t, one.Shares && two.Shares)
	assert.False(t, one.partial() || two.partial())

	spend := loadRealSpend(t)
	for i, v := range views {
		pieces := 0.0
		for _, s := range spend.of(fmt.Sprintf("fc_real%d", i+1)) {
			pieces += spent(s.Pieces)
		}
		assert.InDelta(t, pieces, v.USD, 1e-6, "each session once")
		var groups, steps []amount
		for _, g := range v.Groups {
			groups = append(groups, g)
		}
		for _, s := range v.Steps {
			steps = append(steps, s.amount)
			addsUp(t, s.amount, append(slices.Clone(s.Visits), s.Again, s.Landing, s.Review))
		}
		addsUp(t, v.amount, groups)
		addsUp(t, v.amount, steps)
	}

	dev, _ := two.step("dev")
	assert.Equal(t, "42.6 51%", dev.text())
	assert.Equal(t, "8.8 11%", dev.Repeat.text())
	merge, _ := two.step("merge")
	assert.Equal(t, []string{"5.3 6%", "3.0 3%", "2.3 3%"}, []string{merge.text(), merge.Landing.text(), merge.Review.text()})
	retro, _ := two.step(retroStep)
	assert.Equal(t, 5, retro.Runs)

	assert.Equal(t, 579, three.Tenths)
	assert.True(t, three.partial())
	plan, _ := three.step("dev-plan")
	assert.Equal(t, []int{76, 57, 48}, []int{plan.Visits[0].Tenths, plan.Visits[1].Tenths, plan.Again.Tenths})
	assert.Len(t, plan.Asks, 4)
	code, _ := three.step("dev")
	assert.True(t, code.Children && code.Running == 1)

	both := sumSpend(board, views[:2])
	assert.Equal(t, "148.7 0% | planning 11.6 8% | code 62.7 42% | checks 55.2 37% | retro 19.2 13%", groupLine(both.amount, both.Groups))
	assert.Equal(t, "13.3 9%", both.Repeat.text())
	assert.Equal(t, []string{"dev-1 8 33%", "dev-3 9 16%", "dev-2 3 16%", "arch-2 3 9%", "default 4 5%", "qa 4 3%", "arch-1 1 2%", "reviewers 2 3%", "retros 12 13%"}, agentLines(both.Agents))
}

func agentLines(agents []spendAgent) []string {
	var out []string
	for _, a := range agents {
		name := string(a.By)[strings.LastIndexAny(string(a.By), ":/")+1:]
		out = append(out, fmt.Sprintf("%s %d %d%%", name, a.Visits, a.Percent))
	}
	return out
}

type spendCase struct {
	board Board
	card  Card
	times cardTime
	lands map[string]bool
	now   time.Time
}

func newSpendCase() spendCase {
	b := developmentBoard()
	c := spendCase{board: b, card: Card{Step: "done", State: stateDone}, now: spendMinute(200)}
	for _, v := range []struct {
		step     string
		from, to int
	}{{"dev", 0, 30}, {"qa", 30, 40}, {"dev", 40, 60}, {"qa", 60, 70}, {"merge", 70, 100}} {
		c.times.Visits = append(c.times.Visits, timeVisit{Step: v.step, From: spendMinute(v.from), To: spendMinute(v.to)})
	}
	return c
}

func spendMinute(n int) time.Time {
	return time.Date(2026, 12, 21, 12, n, 0, 0, time.UTC)
}

func spendPiece(from, at int, usd float64) agentsapi.SpendPiece {
	return agentsapi.SpendPiece{From: spendMinute(from), At: spendMinute(at), USD: usd}
}

func spendOn(id, step string, start int, pieces ...agentsapi.SpendPiece) spendSession {
	return spendSession{SpendSession: agentsapi.SpendSession{Session: id, Step: step, Agent: runtimeClaude, Reports: true, Closed: true, CreatedAt: spendMinute(start), Pieces: pieces}, By: "agent:" + Address(id)}
}

func under(parent, kind string, s spendSession) spendSession {
	s.Parent, s.Under, s.By = parent, kind, ""
	return s
}

func (c spendCase) of(sessions ...spendSession) spendView {
	return cardSpend(c.board, c.card, c.times, sessions, c.lands, nil, c.now)
}

func TestSpendStandsWhereTheWorkWasDone(t *testing.T) {
	c := newSpendCase()
	v := c.of(
		spendOn("dev", "dev", 0, spendPiece(1, 35, 10), spendPiece(41, 59, 4), spendPiece(75, 95, 3), spendPiece(150, 160, 2)),
		under("dev", agentsapi.SpendChild, spendOn("child", "dev", 10, spendPiece(10, 90, 1))),
		under("child", agentsapi.SpendChild, spendOn("grandchild", "dev", 45, spendPiece(45, 50, 1))),
		under("dev", agentsapi.SpendChild, spendOn("aside", "dev", 38, spendPiece(38, 39, 0.5))),
		under("dev", agentsapi.SpendGate, spendOn("inside", "dev", 42, spendPiece(42, 43, 0.25))),
		under("dev", agentsapi.SpendGate, spendOn("reviewer", "dev", 80, spendPiece(80, 85, 5))),
		under("dev", agentsapi.SpendHandoff, spendOn("next", "dev", 96, spendPiece(96, 99, 7))),
		spendOn("qa", "qa", 31, spendPiece(31, 39, 2), spendPiece(75, 80, 6)),
		spendOn("decider", "merge", 71, spendPiece(71, 72, 8)),
	)

	dev, _ := v.step("dev")
	assert.InDeltaSlice(t, []float64{12, 4.75}, []float64{dev.Visits[0].USD, dev.Visits[1].USD}, 1e-9, "a late report, a child of a child, an aside in a pause, a landing inside the step")
	assert.InDelta(t, 2, dev.Again.USD, 1e-9)
	merge, _ := v.step("merge")
	assert.InDeltaSlice(t, []float64{8, 10, 5}, []float64{merge.Visits[0].USD, merge.Landing.USD, merge.Review.USD}, 1e-9)
	qa, _ := v.step("qa")
	assert.InDeltaSlice(t, []float64{2, 0, 6}, []float64{qa.Visits[0].USD, qa.Visits[1].USD, qa.Again.USD}, 1e-9)
	for _, a := range v.Agents {
		if a.By == "agent:dev" {
			assert.InDelta(t, 28.5, a.USD, 1e-9, "with its children and its handoff")
			assert.Equal(t, 3, a.Visits)
		}
	}
}

func TestStepTimeOpensItsSession(t *testing.T) {
	c := newSpendCase()
	dev := spendOn("one", "dev", 0, spendPiece(1, 29, 10), spendPiece(41, 45, 4), spendPiece(75, 95, 3), spendPiece(150, 160, 2))
	child := under("one", agentsapi.SpendChild, spendOn("child", "dev", 10, spendPiece(10, 20, 1)))
	next := under("one", agentsapi.SpendHandoff, spendOn("next", "dev", 46, spendPiece(46, 55, 7)))
	codex := spendOn("silent", "qa", 31)
	codex.Agent, codex.Reports, codex.Missing = runtimeCodex, false, true
	links := func(v spendView, id string) []string {
		s, _ := v.step(id)
		visits := c.times.of(id)
		step := sdui.RouteStep{Visits: make([]sdui.TimeVisit, len(visits))}
		s.linkTimes(&step, len(visits))
		out := []string{step.Times}
		for _, visit := range step.Visits {
			out = append(out, visit.Times)
		}
		return out
	}

	v := c.of(dev, child, codex)
	assert.Equal(t, []string{"", "times:one", "times:one"}, links(v, "dev"), "a child does not count, two visits have no link on the step")
	assert.Equal(t, []string{"", "times:silent", ""}, links(v, "qa"), "a visit that no session worked in")
	assert.Equal(t, []string{"", "times:one", ""}, links(c.of(dev, next), "dev"), "a session that was handed off")
	assert.Equal(t, []string{"", "", "times:one"}, links(c.of(dev, spendOn("two", "dev", 5, spendPiece(5, 9, 1))), "dev"), "two sessions")

	many := newSpendCase()
	many.times.Visits = nil
	for i := range stepVisits + 2 {
		many.times.Visits = append(many.times.Visits, timeVisit{Step: "dev", From: spendMinute(i), To: spendMinute(i + 1)})
	}
	s, _ := many.of(spendOn("one", "dev", 0, spendPiece(0, 1, 1), spendPiece(2, 3, 1))).step("dev")
	step := sdui.RouteStep{Visits: waiter(plainYou).visitLines(many.times.Visits, false)}
	s.linkTimes(&step, len(many.times.Visits))
	assert.Equal(t, []string{"", "times:one", ""}, []string{step.Visits[0].Times, step.Visits[1].Times, step.Visits[2].Times}, "a sum of early visits")
}

func TestOnlyTheRunsAskedToLandStandInMerge(t *testing.T) {
	c := newSpendCase()
	c.lands = map[string]bool{"qa": true}
	v := c.of(
		spendOn("dev", "dev", 0, spendPiece(1, 29, 10), spendPiece(72, 74, 4)),
		spendOn("qa", "qa", 61, spendPiece(61, 69, 2), spendPiece(75, 77, 0.25), spendPiece(90, 92, 0.5)),
		under("qa", agentsapi.SpendGate, spendOn("reviewer", "qa", 76, spendPiece(76, 89, 1.5))),
	)
	merge, _ := v.step("merge")
	qa, _ := v.step("qa")
	dev, _ := v.step("dev")
	assert.InDeltaSlice(t, []float64{0.75, 1.5, 0, 4}, []float64{merge.Landing.USD, merge.Review.USD, qa.Again.USD, dev.Again.USD}, 1e-9)
}

func TestWhatIsNotCountedIsNeverZero(t *testing.T) {
	c := newSpendCase()
	qa := spendOn("qa", "qa", 31, spendPiece(31, 39, 2))
	open := func(from int, change func(*spendSession)) spendSession {
		s := spendOn("x", "dev", 0)
		s.Open = spendMinute(from)
		change(&s)
		return s
	}
	for name, tt := range map[string]struct {
		session spendSession
		step    string
		want    spendStep
		shares  bool
	}{
		"a turn runs":             {open(150, func(s *spendSession) { s.Closed = false }), "dev", spendStep{Running: 1}, false},
		"a turn ended unreported": {open(80, func(*spendSession) {}), "merge", spendStep{Lost: 1}, false},
		"the session is gone":     {open(10, func(s *spendSession) { s.Closed, s.Gone = false, true }), "dev", spendStep{Lost: 1}, false},
		"Codex":                   {open(10, func(s *spendSession) { s.Agent, s.Reports = runtimeCodex, false }), "dev", spendStep{Silent: []string{runtimeCodex}}, true},
	} {
		v := c.of(qa, tt.session)
		got, _ := v.step(tt.step)
		assert.Equal(t, []any{tt.want.Running, tt.want.Lost, tt.want.Silent}, []any{got.Running, got.Lost, got.Silent}, name)
		assert.True(t, v.partial(), name)
		assert.Equal(t, tt.shares, v.Shares, name)
	}
	assert.False(t, c.of(qa).partial())
}

func TestRoundedPartsAddUp(t *testing.T) {
	assert.Equal(t, []int{34, 33, 33}, apportion(100, []float64{1, 1, 1}))
	assert.Equal(t, []int{0, 37, 63}, apportion(100, []float64{0, 3, 5}), "a tie goes to the larger part")
	assert.Equal(t, []int{0, 0}, apportion(100, []float64{0, 0}))
}

func TestWeeksOfACardAddUp(t *testing.T) {
	c := newSpendCase()
	first := agentsapi.SpendWeek{From: spendMinute(0).Unix(), To: spendMinute(50).Unix(), Rate: 0.01}
	second := agentsapi.SpendWeek{From: spendMinute(50).Unix(), To: spendMinute(300).Unix(), Rate: 0.02, Open: true}
	dev := spendOn("dev", "dev", 0, spendPiece(0, 20, 1), spendPiece(41, 59, 2))

	v := cardSpend(c.board, c.card, c.times, []spendSession{dev}, nil, []agentsapi.SpendWeek{first, second}, c.now)
	assert.True(t, v.Weekly)
	assert.InDelta(t, 0.05, v.Week, 1e-9)
	assert.False(t, cardSpend(c.board, c.card, c.times, []spendSession{dev}, nil, []agentsapi.SpendWeek{second}, c.now).Weekly, "a part of it in a week that is not known")
}

func TestTheMarkStartsWithTheFirstSessionOfItsBuild(t *testing.T) {
	session := func(build string, start int) spendSession {
		s := spendOn("s", "dev", start)
		s.Build = build
		return s
	}
	old := []cardSpending{{Sessions: []spendSession{session("0.0.99 (a)", 1), session("0.0.174 (7f471bd)", 2), session("0.0.0-dev", 3), session("", 4)}}}
	mark := spendMark{Build: "0.0.175"}

	_, ok := markedAt(mark, old)
	assert.False(t, ok)
	at, ok := markedAt(mark, append(old, cardSpending{Sessions: []spendSession{session("0.1.0", 9), session("0.0.175 (b)", 7)}}))
	assert.True(t, ok)
	assert.Equal(t, spendMinute(7), at)
}

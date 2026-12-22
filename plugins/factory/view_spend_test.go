package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func barLines(n sdui.Node) []string {
	out := []string{joinWords([]string{n.Props["title"].(string), n.Props["span"].(string)})}
	if note, ok := n.Props["note"].(string); ok {
		out = append(out, note)
	}
	for _, r := range n.Props["rows"].([]sdui.TimeRow) {
		out = append(out, joinWords([]string{r.Label, r.Value, r.Amount}))
	}
	if foot, ok := n.Props["foot"].(*sdui.TimeLine); ok {
		out = append(out, foot.Label+" | "+foot.Value)
	}
	return out
}

func spendLines(steps []sdui.RouteStep) map[string][]string {
	out := map[string][]string{}
	for _, s := range steps {
		if s.Spend == "" && s.Usage == "" {
			continue
		}
		out[s.ID] = append(out[s.ID], joinWords([]string{s.Time, s.Count, s.Spend, s.Share, s.Usage}))
		for _, v := range s.Visits {
			out[s.ID] = append(out[s.ID], joinWords([]string{v.Span, v.Value, v.Spend, v.Share}))
		}
		for _, l := range append(s.Tail, s.Parts...) {
			out[s.ID] = append(out[s.ID], joinWords([]string{l.Label, l.Value, l.Spend, l.Share}))
		}
	}
	return out
}

func TestCardPageShowsWhatRealCardsCost(t *testing.T) {
	e, _, _, cards := newRealEnv(t)
	two, three := cardPage(cards[1].ID), cardPage(cards[2].ID)
	page := e.page(two)

	assert.Equal(t, []string{
		"$84.2 at API rates | Weekly share not recorded",
		"Planning | 3% | $3.0", "Code | 51% | $42.6", "Checks and merge | 36% | $30.0", "Retro | 10% | $8.6",
		"Includes repeat visits | $11.7 · 14%",
	}, barLines(nodeByID(t, page, two+spendSuffix)))
	route := nodeByID(t, page, two+routeSuffix)
	assert.Equal(t, []string{"Time", "API ($)", "Share"}, route.Props["columns"])
	lines := spendLines(route.Props["steps"].([]sdui.RouteStep))
	assert.Equal(t, []string{
		"1 h 54 min | 5 visits | 42.6 | 51%",
		"23:52–01:14 | 1 h 22 min | 33.8 | 40%", "01:21–01:45 | 24 min | 6.1 | 7%", "01:52–01:56 | 4 min | 1.4 | 2%", "02:02–02:04 | 2 min | 0.6 | 1%", "02:05–02:07 | 2 min | 0.7 | 1%",
		"4 repeat visits | 32 min | 8.8 | 11%",
	}, lines["dev"])
	assert.Equal(t, []string{"9 h 18 min | 5.3 | 6%", "Waited for you · 02:26–10:51 | 8 h 25 min", "Landing | 53 min | 3.0 | 3%", "Merge review | 2.3 | 3%"}, lines["merge"])
	assert.Equal(t, "5 runs | 8.6 | 10%", lines[retroStep][0])
	assert.Len(t, lines[retroStep], 6)

	page = e.page(three)
	assert.Equal(t, []string{
		"At least $57.9 at API rates | Weekly share not recorded", "Developer: code is still running.",
		"Planning | $34.8", "Code | $16.4", "Checks and merge | $6.7", "Includes repeat visits | $6.8",
	}, barLines(nodeByID(t, page, three+spendSuffix)))
	lines = spendLines(nodeByID(t, page, three+routeSuffix).Props["steps"].([]sdui.RouteStep))
	assert.Equal(t, "Asked again · 4 times | 4.8", lines["dev-plan"][3])
	assert.Equal(t, []string{"5 h 54 min | 16.4 | Child sessions only · current turn not counted yet"}, lines["dev"])
}

func TestThePagesOnlyReadWhatIsStored(t *testing.T) {
	e, _, b, cards := newRealEnv(t)
	require.NoError(t, e.a.store.ensure(t.Context(), testWS))
	e.a.stopWork()
	before, calls := maps.Clone(e.kv.data), slices.Clone(e.host.calls)
	e.page(journalPage(b.ID, journalFilter{}))
	e.page(cardPage(cards[1].ID))
	assert.Equal(t, before, e.kv.data)
	assert.Equal(t, calls, e.host.calls)
}

func tableLines(n sdui.Node) []string {
	var out []string
	for _, l := range n.Props["table"].(*sdui.PathTable).Lines {
		words := append([]string{l.Kind, l.Tag, l.Time, l.Waited}, l.Shares...)
		if l.Tag == "" {
			words[1] = l.Title
		}
		out = append(out, joinWords(append(words, l.Note, l.Amount)))
	}
	return out
}

func sideLines(side *sdui.PathSide) []string {
	out := []string{side.Title}
	for _, r := range side.Rows {
		out = append(out, joinWords([]string{fmt.Sprint(r.Row), r.Count, r.Value}))
	}
	return out
}

func TestJournalShowsWhereTheSpendOfAPeriodGoes(t *testing.T) {
	e, clk, b, cards := newRealEnv(t)
	page := journalPage(b.ID, journalFilter{})
	paths := pathsOf(t, e.page(page))

	assert.Equal(t, []string{
		"card | #1 | 12 h 50 min | 9 h 56 min | 13% | 31% | 39% | 17% | $64.5",
		"card | #2 | 13 h 9 min | 8 h 25 min | 3% | 51% | 36% | 10% | $84.2",
		"total | 2 finished cards | 8% | 42% | 37% | 13% | $148.7",
		"open | #3 | 6 h 54 min | In progress · Developer: code | at least $57.9",
	}, tableLines(paths))
	assert.Equal(t, "Repeat visits · $13.3 · 9% of recorded usage", paths.Props["repeat"])
	assert.Equal(t, "Largest step · Developer: code · 7 visits · 42%", paths.Props["largest"])
	assert.Equal(t, []string{
		"Share · finished cards", "0 | 2 visits | 2%", "1 | 1 visit | 2%", "2 | 1 visit | 3%", "5 | 2 visits | 4%", "6 | 2 visits | 6%", "7 | 7 visits | 42%",
		"8 | 7 visits | 10%", "9 | 4 visits | 3%", "10 | 2 visits | 6%", "11 | 2 visits | 3%", "12 | 2 visits | 6%", "14 | 12 runs | 13%",
	}, sideLines(paths.Props["side"].(*sdui.PathSide)))
	agents := paths.Props["agents"].(*sdui.PathAgents)
	assert.Equal(t, "Dev-1 · 8 visits · 33%", agents.Line)
	assert.Equal(t, sdui.PathAgent{Label: "Retro runs", Count: "12 runs", Bar: agents.Rows[8].Bar, Value: "13%"}, agents.Rows[8])
	three := paths.Props["cards"].([]sdui.PathCard)[2]
	assert.Equal(t, "#3 · Developer: code includes child sessions only. The current turn is not counted yet.", three.Note)
	assert.Equal(t, []string{"API ($) of #3", "0 | 1 visit | 3.7", "3 | 1 visit | 13.0", "5 | 2 visits | 18.1", "6 | 2 visits | 6.7", "7 | 1 visit | 16.4"}, sideLines(three.Side))

	one := pathsOf(t, e.page(journalPage(b.ID, journalFilter{Card: cards[2].ID})))
	assert.Equal(t, "At least $57.9 at API rates", one.Props["summary"].(*sdui.PathSummary).Span)
	assert.NotContains(t, one.Props, "table")
	assert.NotContains(t, one.Props, "period")

	clk.advance(8 * 24 * time.Hour)
	_, err := e.event(page, actionKey, "p")
	require.NoError(t, err)
	assert.Len(t, tableLines(pathsOf(t, e.page(page))), 4, "all time")
	_, err = e.phoneEvent(page, actionJournalPeriod, periodWeek)
	require.NoError(t, err)
	week := pathsOf(t, e.page(page))
	assert.Equal(t, "1 card", week.Props["count"])
	assert.Equal(t, periodWeek, week.Props["period"].(*sdui.PathPeriod).Value)

	again := newTestAppOn(t, e.kv, clk.now)
	require.NoError(t, again.store.ensure(t.Context(), testWS))
	assert.Equal(t, periodWeek, again.store.period(testWS).id)
	_, err = e.phoneEvent(page, actionJournalPeriod, "90d")
	assert.ErrorIs(t, err, errPeriod)
}

func (e *screenEnv) changeSpend(card string, change func([]spendSession) []spendSession) {
	e.a.store.mu.Lock()
	defer e.a.store.mu.Unlock()
	st := e.a.store.state[testWS]
	st.spends[card] = cardSpending{Card: card, Sessions: change(slices.Clone(st.spends[card].Sessions))}
}

func TestWhatWasNotReportedIsInWords(t *testing.T) {
	e, clk, b, cards := newRealEnv(t)
	require.NoError(t, e.a.store.ensure(t.Context(), testWS))
	one, two, three := cards[0].ID, cards[1].ID, cards[2].ID
	start, end := clk.now().Add(-72*time.Hour).Unix(), clk.now().Add(72*time.Hour).Unix()
	e.a.store.state[testWS].weeks = []agentsapi.SpendWeek{{From: start, To: end, ResetsAt: end, Rate: 0.0004, Used: 0.18, Open: true}}
	at := e.a.timesOf(testWS, b, cards[1]).of("qa")[0].From
	silent := spendSession{SpendSession: agentsapi.SpendSession{Session: "quiet", Card: two, Step: "qa", Agent: "codex", CreatedAt: at, Open: at, Closed: true}, By: "agent:x"}
	e.changeSpend(two, func(s []spendSession) []spendSession { return append(s, silent) })
	lost := silent
	lost.Session, lost.Card, lost.Agent, lost.Reports = "lost", one, "claude", true
	lost.CreatedAt = e.a.timesOf(testWS, b, cards[0]).of("qa")[0].From
	lost.Open = lost.CreatedAt
	e.changeSpend(one, func(s []spendSession) []spendSession { return append(s, lost) })
	e.changeSpend(three, func(s []spendSession) []spendSession {
		for i := range s {
			s[i].Build = "0.0.175"
		}
		return s
	})

	bar := func(card string) []string {
		return barLines(nodeByID(t, e.page(cardPage(card)), cardPage(card)+spendSuffix))
	}
	assert.Equal(t, []string{"At least 3% of Claude’s weekly limit | at least $64.5 at API rates", "Usage excludes one QA turn.", "Planning | $8.6"}, bar(one)[:3])
	assert.Equal(t, []string{"≈3% of Claude’s weekly limit | at least $84.2 at API rates", "Shares cover Claude only · without QA (Codex).", "Planning | 3% | $3.0"}, bar(two)[:3])
	paths := pathsOf(t, e.page(journalPage(b.ID, journalFilter{})))
	assert.Equal(t, []string{
		"card | #1 | 12 h 50 min | 9 h 56 min | QA · one turn without a report | at least $64.5",
		"card | #2 | 13 h 9 min | 8 h 25 min | 3% | 51% | 36% | 10% | at least $84.2",
		"total | 2 finished cards | 3% | 51% | 36% | 10% | at least $148.7",
		"note | From 21 Dec · " + spendMarks[0].Text,
		"open | #3 | 6 h 54 min | In progress · Developer: code | at least $57.9",
	}, tableLines(paths))
	assert.Equal(t, []string{"#2 · Claude only, without QA (Codex)", "Shares from 1 of 2 cards. The total includes the recorded part of #1."}, paths.Props["notes"])
	assert.Equal(t, "This week · ≈8% of Claude’s limit on this board, 18% in all.", paths.Props["week"])
}

func TestTheDateLineDividesTheCardsByTheirStart(t *testing.T) {
	early, late := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	full := "From 21 Dec · " + spendMarks[0].Text
	for name, tt := range map[string]struct {
		early, late []int
		open        []int
		want        []string
	}{
		"the early card ended first":        {early: []int{0}, late: []int{1, 2}, want: []string{"#1", full, "#2", "total", "#3"}},
		"the early card ended last":         {early: []int{1}, late: []int{0, 2}, want: []string{"#2", full, "#1", "total", "#3"}},
		"an early card is still open":       {early: []int{0, 2}, late: []int{1}, want: []string{"#1", full, "#2", "total", "Started before 21 Dec", "#3"}},
		"no finished card is new":           {early: []int{0, 1}, late: []int{2}, want: []string{"#1", "#2", "total", full, "#3"}},
		"open cards on both sides":          {early: []int{1, 2}, late: []int{0}, open: []int{0, 1}, want: []string{"#2", "#3", full, "#1"}},
		"every card started before the day": {early: []int{0, 1, 2}, want: []string{"#1", "#2", "total", "#3", full}},
	} {
		t.Run(name, func(t *testing.T) {
			e, _, b, cards := newRealEnv(t)
			require.NoError(t, e.a.store.ensure(t.Context(), testWS))
			start := func(i int, at time.Time, build string) {
				e.changeSpend(cards[i].ID, func(s []spendSession) []spendSession {
					for n := range s {
						s[n].Build, s[n].CreatedAt = build, at
					}
					return s
				})
			}
			for _, i := range tt.early {
				start(i, early, "0.0.174")
			}
			for _, i := range tt.late {
				start(i, late, "0.0.176")
			}
			if len(tt.late) == 0 {
				e.changeSpend(cards[0].ID, func(s []spendSession) []spendSession {
					s[len(s)-1].Build, s[len(s)-1].CreatedAt = "0.0.176", late
					return s
				})
			}
			for _, i := range tt.open {
				_, err := e.a.store.mutateCard(t.Context(), testWS, cards[i].ID, func(c *Card) error { c.State = stateWorking; return nil })
				require.NoError(t, err)
			}
			var got []string
			for _, l := range pathsOf(t, e.page(journalPage(b.ID, journalFilter{}))).Props["table"].(*sdui.PathTable).Lines {
				if l.Kind == sdui.PathLineTotal {
					l.Title = l.Kind
				}
				got = append(got, cmp.Or(l.Tag, l.Title))
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTheFoldHidesTheCardsThatEndedFirstAndNeverTheDateLine(t *testing.T) {
	early, late := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	full := "From 21 Dec · " + spendMarks[0].Text
	for name, tt := range map[string]struct {
		ended, open string
		want        []string
	}{
		"early cards end last": {
			ended: "nnnnnnnnoo",
			want:  []string{"#9", "#10", full, "(#1)", "(#2)", "#3", "#4", "#5", "#6", "#7", "#8", "total"},
		},
		"every early card is folded": {
			ended: "ooonnnnnnnnn", open: "n",
			want: []string{"(#1)", "(#2)", "(#3)", full, "(#4)", "#5", "#6", "#7", "#8", "#9", "#10", "#11", "#12", "total", "#13"},
		},
		"only an open card is early": {
			ended: "nnnnnnnnnn", open: "o",
			want: []string{full, "(#1)", "(#2)", "#3", "#4", "#5", "#6", "#7", "#8", "#9", "#10", "total", "Started before 21 Dec", "#11"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, _, b, _ := newRealEnv(t)
			require.NoError(t, e.a.store.ensure(t.Context(), testWS))
			var h cardHistory
			for i, side := range tt.ended + tt.open {
				d := pathDraft{tag: fmt.Sprintf("#%d", i+1), card: Card{ID: fmt.Sprintf("fc_fold%d", i+1), Board: b.ID, State: stateDone}}
				if i >= len(tt.ended) {
					d.card.State = stateWorking
				}
				s := spendSession{SpendSession: agentsapi.SpendSession{Session: d.card.ID, Card: d.card.ID, Build: "0.0.176", CreatedAt: late}}
				if side == 'o' {
					s.Build, s.CreatedAt = "0.0.174", early
				}
				e.changeSpend(d.card.ID, func([]spendSession) []spendSession { return []spendSession{s} })
				d.spend.Steps = []spendStep{{}}
				e.a.store.state[testWS].cards[d.card.ID] = d.card
				if i < len(tt.ended) {
					h.finished = append(h.finished, d)
				} else {
					h.others = append(h.others, d)
				}
			}
			table := e.a.historyTable(testWS, b, h, periodSpend{})
			var got []string
			for _, l := range table.Lines {
				if l.Kind == sdui.PathLineTotal {
					l.Title = l.Kind
				}
				text := cmp.Or(l.Tag, l.Title)
				if l.Early {
					text = "(" + text + ")"
				}
				got = append(got, text)
			}
			assert.Equal(t, tt.want, got)
			assert.Equal(t, countNoun(len(tt.ended)-finishedShown, "earlier card")+" · included in the total", table.Early)
		})
	}
}

func TestACardThatOnlyWaitsInLineIsANoteNotARow(t *testing.T) {
	e, _, b, cards := newRealEnv(t)
	require.NoError(t, e.a.store.ensure(t.Context(), testWS))
	e.changeSpend(cards[2].ID, func([]spendSession) []spendSession { return nil })
	_, err := e.a.store.mutateCard(t.Context(), testWS, cards[2].ID, func(c *Card) error { c.State = stateQueued; return nil })
	require.NoError(t, err)
	paths := pathsOf(t, e.page(journalPage(b.ID, journalFilter{})))
	assert.Len(t, tableLines(paths), 3)
	assert.Contains(t, paths.Props["notes"], "No usage yet for #3.")

	e.changeSpend(cards[2].ID, func([]spendSession) []spendSession {
		at := cards[2].Since
		return []spendSession{{SpendSession: agentsapi.SpendSession{Session: "quiet", Card: cards[2].ID, Step: "dev", Agent: "codex", CreatedAt: at, Open: at}}}
	})
	assert.Equal(t, "open | #3 | 6 h 54 min | In line · Developer: code", tableLines(pathsOf(t, e.page(journalPage(b.ID, journalFilter{}))))[3])
}

func TestAnOpenCardSaysWhatHoldsIt(t *testing.T) {
	e, _, b, cards := newRealEnv(t)
	require.NoError(t, e.a.store.ensure(t.Context(), testWS))
	for _, tt := range []struct {
		state   string
		landing *Landing
		want    string
		narrow  string
	}{
		{state: stateWorking, want: "In progress", narrow: "in Developer: code"},
		{state: stateQueued, want: "In line"},
		{state: stateQueued, landing: &Landing{Go: true}, want: "Landing"},
		{state: stateWorking, landing: &Landing{Go: true, Asked: true}, want: "Landing"},
		{state: stateBlocked, landing: &Landing{Go: true}, want: "Blocked"},
		{state: stateWaitsForLimit, want: "Waits for the limit"},
	} {
		_, err := e.a.store.mutateCard(t.Context(), testWS, cards[2].ID, func(c *Card) error { c.State, c.Landing = tt.state, tt.landing; return nil })
		require.NoError(t, err)
		paths := pathsOf(t, e.page(journalPage(b.ID, journalFilter{})))
		line := paths.Props["table"].(*sdui.PathTable).Lines[3]
		assert.Equal(t, tt.want+" · Developer: code", line.Note)
		assert.Equal(t, "6 h 54 min so far · "+cmp.Or(tt.narrow, tt.want+" · Developer: code"), line.Detail)
	}
}

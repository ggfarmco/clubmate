package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func newRealEnv(t *testing.T) (*screenEnv, *syncClock, Board, []Card) {
	inParis(t)
	real := loadRealTimes(t)
	clk := &syncClock{at: real.Now}
	e := newScreenEnvAt(t, clk.now)
	e.a.stopWork()
	b, err := e.a.store.addBoard(t.Context(), testWS, real.Board)
	require.NoError(t, err)
	var cards []Card
	for _, r := range real.Cards {
		c := r.Card
		c.Board = b.ID
		require.NoError(t, e.kv.StorageSet(t.Context(), cardKey(testWS, fmt.Sprintf("fc_real%d", c.Number)), withID(c)))
		for i, req := range r.Requests {
			req.ID, req.Card = fmt.Sprintf("fr_real%d_%d", c.Number, i), withID(c).ID
			require.NoError(t, e.kv.StorageSet(t.Context(), reqKey(testWS, req.ID), req))
		}
		cards = append(cards, withID(c))
	}
	spend := loadRealSpend(t)
	for _, ag := range spend.Agents {
		require.NoError(t, e.kv.StorageSet(t.Context(), agentKey(testWS, ag.ID), ag))
	}
	for _, c := range cards {
		require.NoError(t, e.kv.StorageSet(t.Context(), spendKey(testWS, c.ID), cardSpending{Card: c.ID, Sessions: spend.of(c.ID)}))
	}
	a := newTestAppOn(t, e.kv, clk.now)
	a.wire(e.fx, e.host)
	a.uiHost = e.ui
	e.a = a
	for i, r := range real.Cards {
		for _, m := range r.Moves {
			m.By = userLocal
			_, err := a.tl.append(t.Context(), testWS, cards[i].ID, m)
			require.NoError(t, err)
		}
	}
	return e, clk, b, cards
}

func withID(c Card) Card {
	c.ID = fmt.Sprintf("fc_real%d", c.Number)
	c.Requester, c.BroughtBy = userLocal, userLocal
	return c
}

func (e *screenEnv) page(id string) sdui.Node {
	e.a.prepare(e.t.Context(), testWS, id)
	return e.a.pageTree(e.t.Context(), testWS, id)
}

func stepLines(steps []sdui.RouteStep) []string {
	var out []string
	for _, s := range steps {
		words := []string{s.ID, s.State, s.Time, s.Count, s.Split, s.Fold, s.Note, s.Gate}
		for _, p := range s.Parts {
			words = append(words, p.Label+" = "+p.Value)
		}
		out = append(out, joinWords(words))
	}
	return out
}

func joinWords(words []string) string {
	var kept []string
	for _, w := range words {
		if w != "" {
			kept = append(kept, w)
		}
	}
	return strings.Join(kept, " | ")
}

func TestCardPageShowsTheTimeOfRealCards(t *testing.T) {
	e, _, _, cards := newRealEnv(t)
	one, two, three := cardPage(cards[0].ID), cardPage(cards[1].ID), cardPage(cards[2].ID)

	bar := nodeByID(t, e.page(one), one+timeSuffix)
	assert.Equal(t, "12 h 50 min in all", bar.Props["title"])
	assert.Equal(t, "Dec 20 22:34 – Dec 21 11:24", bar.Props["span"])
	assert.Equal(t, []sdui.TimeRow{
		{Shape: sdui.ShapeWaited, Label: "Waited for you", Value: "9 h 56 min"},
		{Shape: sdui.ShapeUnknown, Label: "Not recorded separately", Value: "2 h 54 min"},
	}, bar.Props["rows"])
	assert.Equal(t, []string{
		"analyst | done | 1 h 10 min",
		"architect | done | 5 min",
		"arch-challenge | done | 5 min",
		"designer | unvisited | 2 steps not visited",
		"design-challenge | unvisited | 2 steps not visited",
		"dev-plan | done | 4 min",
		"plan-challenge | done | 6 min",
		"dev | done | 31 min | 2 visits",
		"code-challenge | done | 9 min | 2 visits",
		"qa | done | 5 min",
		"arch-review | done | 4 min",
		"accept | done | 2 min",
		"merge | done | 10 h 29 min | Waited for you · 00:55–10:51 = 9 h 56 min | Landing = 33 min | Merge review = ",
		"done | done",
		"retro | done | 7 runs | After Done · excluded from time",
	}, stepLines(nodeByID(t, e.page(one), one+routeSuffix).Props["steps"].([]sdui.RouteStep)))

	steps := nodeByID(t, e.page(two), two+routeSuffix).Props["steps"].([]sdui.RouteStep)
	assert.Equal(t, sdui.TimeVisit{Span: "23:52–01:14", Value: "1 h 22 min", Spend: "33.8", Share: "40%", Times: "times:agt_07"}, steps[7].Visits[0])
	assert.Equal(t, sdui.TimeVisit{Span: "01:56:06 – 01:56:31", Value: "less than 1 min", Spend: "0.4", Share: "<1%", Times: "times:agt_16"}, steps[8].Visits[2])

	bar = nodeByID(t, e.page(three), three+timeSuffix)
	assert.Equal(t, "Dec 21 11:10 – now 18:04", bar.Props["span"])
	assert.Equal(t, []sdui.TimeRow{{Shape: sdui.ShapeUnknown, Label: textNothingKept}}, bar.Props["rows"])
}

func TestAWaitingCardNamesItsPartsAndSinceWhenItWaits(t *testing.T) {
	inParis(t)
	e, clk := newClockEnv(t)
	e.a.stopWork()
	b := e.a.testBoard(t)
	c := e.card(b, "dev", "card", clk.now())
	clk.advance(2 * time.Minute)
	e.a.setState(t, c.ID, stateWorking)
	clk.advance(12 * time.Minute)
	_, _, err := e.a.advance(t.Context(), testWS, c.ID, "qa", architect, "")
	require.NoError(t, err)
	e.a.setState(t, c.ID, stateWorking)
	clk.advance(14 * time.Minute)
	e.a.setState(t, c.ID, stateBlocked)
	clk.advance(18 * time.Minute)
	e.a.setState(t, c.ID, stateAsksYou)
	clk.advance(6 * time.Minute)

	now := e.cardNow(c.ID)
	steps := stepLines(e.a.routeSteps(testWS, b, now, e.a.timesOf(testWS, b, now), spendView{}))

	assert.Equal(t, "dev | done | 14 min | 12 min work · 2 min in line", steps[2])
	assert.Equal(t, "qa | waits | 38 min | waiting for you | Since 03:46 = 6 min | Work = 14 min | Blocked = 18 min", steps[3])
	bar, ok := waiter(plainYou).timeBar("x", e.a.timesOf(testWS, b, now))
	require.True(t, ok)
	assert.Contains(t, bar.Props["rows"], sdui.TimeRow{Shape: sdui.ShapePause, Label: "Other pauses", Value: "20 min", Detail: "18 min blocked · 2 min in line"})
}

func TestAStepThatOnlyWaitedForTheUserSaysSo(t *testing.T) {
	inParis(t)
	clk := &syncClock{at: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)}
	e := newScreenEnvAt(t, clk.now)
	e.a.stopWork()
	b := e.a.testBoard(t)
	c := e.card(b, "dev", "card", clk.now())
	clk.advance(time.Second)
	e.a.setState(t, c.ID, stateAsksYou)
	clk.advance(30 * time.Minute)
	_, _, err := e.a.advance(t.Context(), testWS, c.ID, "qa", architect, "")
	require.NoError(t, err)
	clk.advance(30 * time.Minute)

	now := e.cardNow(c.ID)
	tm := e.a.timesOf(testWS, b, now)
	assert.Equal(t, "dev | done | 30 min | waiting for you", stepLines(e.a.routeSteps(testWS, b, now, tm, spendView{}))[2])
	page := cardPage(c.ID)
	row := nodeByID(t, e.page(page).ForSlot(), page+routeSuffix).Props["items"].([]sdui.Item)[3]
	assert.Equal(t, []string{"Developer", "30 min", "waiting for you"}, []string{row.Label, row.Detail, row.Caption})
	assert.Equal(t, "waiting for you", waiter(plainYou).visitLines(slices.Repeat(tm.Visits[:1], stepVisits+1), false)[0].Split)

	bar := barSegments(tm)
	require.Len(t, bar, 2, "the second in line at the start have no part of their own")
	assert.Zero(t, bar[0].From)
	assert.Equal(t, sdui.ShapeWaited, bar[0].Shape)
}

func pathsOf(t *testing.T, page sdui.Node) sdui.Node {
	t.Helper()
	found := findNodes(page, func(n sdui.Node) bool { return n.Type == "cardpaths" })
	require.Len(t, found, 1)
	return found[0]
}

func TestJournalDrawsHowTheCardsWentThroughTheSteps(t *testing.T) {
	e, _, b, cards := newRealEnv(t)

	paths := pathsOf(t, e.page(journalPage(b.ID, journalFilter{})))

	assert.Equal(t, "3 cards", paths.Props["count"])
	assert.Equal(t, &sdui.TimeLine{Label: "20–21 Dec · 3 cards", Value: "as of 18:04"}, paths.Props["caption"])
	assert.Len(t, paths.Props["steps"], 14)
	cuts := paths.Props["cuts"].([]sdui.PathCut)
	require.Len(t, cuts, 2)
	assert.Equal(t, []string{"8 h 25 min", "02:26–10:51", "#1 and #2 at Merge"}, []string{cuts[0].Value, cuts[0].Span, cuts[0].Note})
	assert.Equal(t, []string{"5 h 54 min", "12:10–18:04", "#3 at Developer: code"}, []string{cuts[1].Value, cuts[1].Span, cuts[1].Note})
	drawn := paths.Props["cards"].([]sdui.PathCard)
	require.Len(t, drawn, 3)
	assert.Equal(t, []string{"9 h 56 min waited for you", "8 h 25 min waited for you", "in Developer: code"}, []string{drawn[0].Detail, drawn[1].Detail, drawn[2].Detail})
	assert.Equal(t, []int{0, 2, 1, 2, 0, 1}, []int{drawn[0].Lane, drawn[0].Lanes, drawn[1].Lane, drawn[1].Lanes, drawn[2].Lane, drawn[2].Lanes})
	back := drawn[1].Visits[5]
	assert.Equal(t, []any{"#2 Developer: code · visit 2 of 5", "01:21–01:45", "24 min", "no breakdown", true}, []any{back.Title, back.Span, back.Value, back.Split, back.Back})
	assert.Equal(t, []string{"6.1", "7%"}, []string{back.Spend, back.Share})
	assert.Contains(t, drawn[1].Sums, sdui.PathSum{Row: 7, Value: "1 h 54 min", Detail: "5 visits · sent back 4 times · API rates in $", Spend: "42.6", Share: "51%", Tail: []sdui.TimeLine{{Label: "4 repeat visits", Value: "32 min", Spend: "8.8", Share: "11%"}}})
	require.NotNil(t, drawn[1].End)
	assert.Equal(t, 13, drawn[1].End.Row)
	assert.Nil(t, drawn[2].End)
	assert.InDelta(t, 1, drawn[2].Visits[6].To, 0)

	assert.Equal(t, "1 card", pathsOf(t, e.page(journalPage(b.ID, journalFilter{Card: cards[2].ID}))).Props["count"])
	assert.Equal(t, "3 cards", pathsOf(t, e.page(journalPage(b.ID, journalFilter{Kind: "back"}))).Props["count"])
	assert.Contains(t, treeJSON(t, e.page(journalPage(b.ID, journalFilter{}))), "F show posts · H history · P period")

	for i := range 3 {
		e.card(b, "dev", fmt.Sprintf("later %d", i), e.a.now().Add(-time.Hour))
	}
	paths = pathsOf(t, e.page(journalPage(b.ID, journalFilter{})))
	assert.Equal(t, "6 cards", paths.Props["count"])
	assert.Equal(t, []string{"No usage yet for #4, #5 and #6. The chart shows the last 4 cards."}, paths.Props["notes"])
	assert.Equal(t, "#3", paths.Props["cards"].([]sdui.PathCard)[0].Tag)
}

func TestJournalKeepsTheRowOfACardBeforeThePicture(t *testing.T) {
	inParis(t)
	clk := &syncClock{at: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)}
	e := newScreenEnvAt(t, clk.now)
	e.a.stopWork()
	b := e.a.testBoard(t)
	move := func(c Card, step, state string) {
		clk.advance(time.Hour)
		_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
			c.Step, c.State = step, state
			return nil
		})
		require.NoError(t, err)
	}
	move(e.card(b, "dev", "early", clk.now()), "done", stateDone)
	late := e.card(b, "dev", "late", clk.now())
	for i := range 20 {
		move(late, []string{"qa", "dev"}[i%2], stateWorking)
	}

	paths := pathsOf(t, e.page(journalPage(b.ID, journalFilter{})))

	early := paths.Props["cards"].([]sdui.PathCard)[0]
	assert.Equal(t, "before this picture", early.Detail)
	assert.Equal(t, []sdui.PathVisit{}, early.Visits)
}

func TestTimePagesGiveAStorePhoneRows(t *testing.T) {
	e, _, b, cards := newRealEnv(t)
	rows := func(page, node string) []string {
		old := nodeByID(t, e.page(page).ForSlot(), node)
		if old.Type == "stack" {
			old = old.Children[1]
		}
		require.Equal(t, "list", old.Type)
		var out []string
		for _, i := range old.Props["items"].([]sdui.Item) {
			out = append(out, joinWords([]string{i.Label, i.Detail, i.Caption}))
		}
		return out
	}

	two := cardPage(cards[1].ID)
	assert.Equal(t, []string{"13 h 9 min in all | Dec 20 22:35 – Dec 21 11:44", "8 h 25 min waited for you", "4 h 44 min not recorded separately"}, rows(two, two+timeSuffix))
	route := rows(two, two+routeSuffix)
	assert.Equal(t, []string{"Route", "Analyst | 1 h 7 min · $0.5 · <1%", "Architect: design | Not visited"}, route[:3])
	assert.Contains(t, route, "Developer: code | 1 h 54 min · $42.6 · 51% · 5 visits")
	assert.Contains(t, route, "Visit 2 · 01:21–01:45 | 24 min · $6.1 · 7%")
	assert.Equal(t, []string{"Merge · Requester | 9 h 18 min · $5.3 · 6%", "Waited for you · 02:26–10:51 | 8 h 25 min", "Landing | 53 min · $3.0 · 3%", "Merge review | $2.3 · 3%", "Done | done", "Retro · 5 runs | $8.6 · 10% | After Done · excluded from time"}, route[len(route)-11:len(route)-5])
	history := rows(journalPage(b.ID, journalFilter{}), kindJournal+":"+b.ID+pathsSuffix)
	assert.Equal(t, []string{
		"$148.7 at API rates | 2 finished cards",
		"Planning | 8% · $11.6", "Code | 42% · $62.7", "Checks and merge | 37% · $55.2", "Retro | 13% · $19.2",
		"Includes repeat visits | $13.3 · 9%",
		"Cards",
		"#1 #2075 Factory: agent fallback model | 12 h 50 min in all · 9 h 56 min waited for you | $64.5 at API rates",
		"Planning 13% · Code 31% | Checks and merge 39% · Retro 17%",
		"#2 Agent memory plugin on SQLite | 13 h 9 min in all · 8 h 25 min waited for you | $84.2 at API rates",
		"Planning 3% · Code 51% | Checks and merge 36% · Retro 10%",
		"#3 Agent secrets | 6 h 54 min so far · in Developer: code | at least $57.9 at API rates",
		"Steps · 2 finished cards",
	}, history[:13])
	assert.Equal(t, "Retro runs | 12 runs · 13%", history[len(history)-1])
}

func TestPathAxisCutsOnlyLongQuietGaps(t *testing.T) {
	at := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	visit := func(from, to time.Duration) timeVisit { return timeVisit{From: at.Add(from), To: at.Add(to)} }
	const h = time.Hour

	long := newPathAxis([]timeVisit{visit(0, 4*h), visit(h, 2*h), visit(2*h, 3*h), visit(4*h, 7*h)}, 0)
	assert.Equal(t, []timeSpan{{From: at.Add(4 * h), To: at.Add(7 * h)}}, newPathAxis([]timeVisit{visit(0, h), visit(4*h, 7*h)}, 0).Cuts[1:], "a gap longer than 90 min is cut")
	assert.Empty(t, long.Cuts, "a quiet visit of 3 h is not drawn shorter than a whole one of 4 h")

	late := newPathAxis([]timeVisit{visit(0, h), visit(h, 2*h), visit(40*h, 41*h), visit(41*h, 42*h), visit(42*h, 53*h+30*time.Minute)}, 4*h)
	assert.Equal(t, at.Add(40*h), late.From, "a window that starts in a cut starts at its end")
	assert.InDelta(t, 1, late.at(at.Add(100*h)), 0)
	assert.InDelta(t, 0, late.at(at), 0)
}

func TestOnlyAShownOpenCardIsRenewedEachMinute(t *testing.T) {
	e, clk, b, cards := newRealEnv(t)
	board, journal, done, open := boardPage(b.ID), journalPage(b.ID, journalFilter{}), cardPage(cards[0].ID), cardPage(cards[2].ID)
	e.show(board, journal, done, open)
	e.a.touchClock(testWS)
	e.a.flush(t.Context(), testWS)
	before := len(e.ui.rendered())

	clk.advance(10 * time.Second)
	e.a.touchClock(testWS)
	assert.False(t, e.a.ui.pages(testWS).dirty.clock)
	clk.advance(time.Minute)
	e.a.touchClock(testWS)
	e.a.flush(t.Context(), testWS)

	assert.ElementsMatch(t, []string{viewSlot(journal), viewSlot(open)}, e.ui.rendered()[before:])
	tree, _ := e.ui.tree(viewSlot(open))
	assert.Equal(t, "Dec 21 11:10 – now 18:05", nodeByID(t, tree, open+timeSuffix).Props["span"])
}

func TestTheLargestTimesFitTheTree(t *testing.T) {
	inParis(t)
	clk := &syncClock{at: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)}
	e := newScreenEnvAt(t, clk.now)
	e.a.stopWork()
	wide := developmentBoard()
	for i := range 57 {
		id := fmt.Sprintf("extra%d", i)
		wide.Steps = append(wide.Steps, Step{ID: id, Title: strings.Repeat("Long step ", 6) + id, Role: "developer", Column: columnProgress})
	}
	b, err := e.a.store.addBoard(t.Context(), testWS, wide)
	require.NoError(t, err)
	var cards []Card
	for i := range pathCards {
		cards = append(cards, e.card(b, "dev", fmt.Sprintf("card %d", i), clk.now()))
	}
	for i := range maxSpells {
		clk.advance(3 * time.Hour)
		for _, c := range cards {
			_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
				c.Step = wide.Steps[[]int{2, 3, 7 + i%57}[i%3]].ID
				c.State = []string{stateWorking, stateAsksYou, stateBlocked, stateWaitsForLimit}[i%4]
				return nil
			})
			require.NoError(t, err)
		}
	}
	e.a.store.state[testWS].weeks = []agentsapi.SpendWeek{{From: 0, To: clk.now().Unix() + 3600, ResetsAt: clk.now().Unix() + 3600, Rate: 0.0001, Used: 0.4, Open: true}}
	for i := range finishedRows + otherRows + 20 {
		c := e.card(b, "dev", fmt.Sprintf("a finished card %d", i), clk.now())
		if i < finishedRows+10 {
			_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.State = stateDone; return nil })
			require.NoError(t, err)
		}
		cards = append(cards, c)
	}
	for i, c := range cards {
		e.changeSpend(c.ID, func([]spendSession) []spendSession {
			var out []spendSession
			for n := range 30 {
				step := wide.Steps[n%len(wide.Steps)]
				at := clk.now().Add(-time.Duration(n) * time.Hour)
				row := agentsapi.SpendSession{Session: fmt.Sprintf("agt_%d_%d", i, n), Card: c.ID, Step: step.ID, Agent: "claude", Reports: true, CreatedAt: at, Closed: true, Pieces: []agentsapi.SpendPiece{{From: at, At: at.Add(time.Minute), USD: 1.5}}}
				if n%7 == 3 {
					row.Agent, row.Reports, row.Pieces, row.Open = "codex", false, nil, at
				}
				out = append(out, spendSession{SpendSession: row, By: Address(fmt.Sprintf("agent:a%d", (i+n)%90)), Group: groupCode})
			}
			return out
		})
	}

	for _, id := range []string{journalPage(b.ID, journalFilter{}), journalPage(b.ID, journalFilter{Card: cards[0].ID}), cardPage(cards[0].ID)} {
		page := e.page(id)
		assert.NoError(t, internalsdui.Validate(page.ForSlot()), id)
		_, err := internalsdui.CompileScreen(sdui.Screen{Tree: page}, nil, nil)
		assert.NoError(t, err, id)
	}
}

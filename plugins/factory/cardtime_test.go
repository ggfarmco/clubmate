package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type realCard struct {
	Card
	Moves    []Entry   `json:"moves"`
	Requests []Request `json:"requests"`
}

type realTimes struct {
	Now   time.Time  `json:"now"`
	Board Board      `json:"board"`
	Cards []realCard `json:"cards"`
}

func loadRealTimes(t *testing.T) realTimes {
	raw, err := os.ReadFile("testdata/times.json")
	require.NoError(t, err)
	var out realTimes
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func inParis(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	old := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = old })
}

func timeLines(tm cardTime) []string {
	lines := []string{"all " + sumsText(tm.sums())}
	for _, v := range tm.Visits {
		line := v.Step
		if v.Back {
			line += " back"
		}
		if v.Open {
			line += " open"
		}
		for _, p := range v.Parts {
			kind := p.Kind
			if p.Landing {
				kind = "landing " + kind
			}
			line += " | " + kind + " " + p.From.In(time.Local).Format(clockLayout) + "–" + p.To.In(time.Local).Format(clockLayout)
		}
		lines = append(lines, line)
	}
	return lines
}

func sumsText(s timeSums) string {
	var parts []string
	for _, kind := range []string{partWaited, partWork, partQueued, partLimit, partBlocked, partUnknown} {
		if d, ok := s[kind]; ok {
			parts = append(parts, kind+" "+awayDuration(d))
		}
	}
	return awayDuration(s.total()) + ": " + strings.Join(parts, ", ")
}

func TestTimesOfTheRealCards(t *testing.T) {
	inParis(t)
	real := loadRealTimes(t)
	of := func(i int) cardTime {
		c := real.Cards[i]
		return cardTimes(real.Board, c.Card, nil, c.Moves, c.Requests, real.Now)
	}

	one, two, three := of(0), of(1), of(2)

	assert.Equal(t, "12 h 50 min: waited 9 h 56 min, unknown 2 h 54 min", sumsText(one.sums()))
	assert.Equal(t, "merge | waited 00:55–10:51 | landing unknown 10:51–11:24", timeLines(one)[13])
	assert.Len(t, one.of("dev"), 2)
	assert.Equal(t, 31*time.Minute, totalOf(one.of("dev")))

	assert.Equal(t, "13 h 9 min: waited 8 h 25 min, unknown 4 h 44 min", sumsText(two.sums()))
	assert.Len(t, two.of("dev"), 5)
	assert.Equal(t, time.Hour+54*time.Minute, totalOf(two.of("dev")))
	assert.Len(t, two.of("qa"), 3)
	assert.Equal(t, 14*time.Minute, totalOf(two.of("qa")))

	assert.Equal(t, []string{
		"all 6 h 54 min: unknown 6 h 54 min",
		"analyst | unknown 11:10–11:17",
		"designer | unknown 11:17–11:35",
		"dev-plan | unknown 11:35–11:45",
		"plan-challenge | unknown 11:45–11:58",
		"dev-plan back | unknown 11:58–12:09",
		"plan-challenge | unknown 12:09–12:10",
		"dev open | unknown 12:10–18:04",
	}, timeLines(three))
}

func TestOldTimeCallsOnlyYourOwnWaitAWait(t *testing.T) {
	inParis(t)
	b := developmentBoard()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	after := func(n int) time.Time { return at.Add(time.Duration(n) * time.Minute) }
	c := Card{Step: "done", State: stateDone, Since: at, Updated: after(200)}
	entries := []Entry{
		{Kind: entryMove, At: after(10), From: "analyst", To: "architect"},
		{Kind: entryMark, At: after(80), Step: "architect", Text: markNoFallback + "not signed in"},
		{Kind: entryMove, At: after(100), From: "architect", To: "gone"},
		{Kind: entryMove, At: after(120), From: "gone", To: "merge"},
		{Kind: entryMove, At: after(130), From: "merge", To: "done"},
	}
	gate := Request{Kind: requestGate, Step: "architect", To: userLocal, Created: after(20), Verdict: &Verdict{Kind: verdictApprove, At: after(100)}}
	model, back := gate, gate
	model.To = "model:fable"
	back.GivenBack = true

	tm := cardTimes(b, c, nil, entries, []Request{gate}, after(500))
	assert.Equal(t, []string{
		"all 2 h 10 min: waited 20 min, unknown 1 h 50 min",
		"analyst | unknown 10:00–10:10",
		"architect | unknown 10:10–11:20 | waited 11:20–11:40",
		"gone | unknown 11:40–12:00",
		"merge | landing unknown 12:00–12:10",
	}, timeLines(tm))
	assert.Equal(t, 20*time.Minute, totalOf(tm.removed(b)))
	assert.NotContains(t, cardTimes(b, c, nil, entries, []Request{model, back}, after(500)).sums(), partWaited)
}

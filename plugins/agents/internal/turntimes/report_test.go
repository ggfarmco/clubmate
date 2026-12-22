package turntimes_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/turntimes"
)

const day = 24 * time.Hour

var now = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func row(id string, age time.Duration, tools ...turntimes.Tool) turntimes.Row {
	from := now.Add(-age)
	r := turntimes.Row{ID: id, Session: "agt_" + id, Workspace: "ws", Agent: "claude", Model: "Opus 5.6", Turn: 1, From: from, To: from.Add(100 * time.Second), Tools: tools}
	for _, t := range tools {
		for _, ms := range append(append([]int64{}, t.Exact...), t.Estimated...) {
			r.Parts.Tools += ms
		}
	}
	r.Parts.Model = 100_000 - r.Parts.Tools
	return r
}

func stat(t *testing.T, r turntimes.Report, name string) turntimes.ToolStat {
	t.Helper()
	for _, s := range r.Tools {
		if s.Name == name {
			return s
		}
	}
	require.Fail(t, "no tool", name)
	return turntimes.ToolStat{}
}

func TestPeriodComparesOnlyTheSameMeasure(t *testing.T) {
	t.Parallel()
	since := now.Add(-60 * day)
	old := row("old", 70*day)
	exact := turntimes.Tool{Name: "make", Exact: []int64{4_000}, Failed: 1, Tokens: 10}
	guess := turntimes.Tool{Name: "make", Estimated: []int64{9_000}, Failed: 2, Tokens: 20}
	week := turntimes.Filter{Days: 7}

	mixed := turntimes.Period([]turntimes.Row{old, row("a", 10*day, guess), row("b", day, exact)}, week, turntimes.Clock{Now: now, Since: since})
	same := turntimes.Period([]turntimes.Row{old, row("a", 10*day, exact), row("b", day, exact)}, week, turntimes.Clock{Now: now, Since: since})

	require.True(t, mixed.Prev.Ready)
	was := stat(t, mixed, "make")
	assert.Nil(t, was.Was.Total)
	assert.Nil(t, was.Was.Median)
	assert.NotEmpty(t, was.Why)
	assert.Equal(t, []int64{1, 2, 20}, []int64{int64(was.Was.Calls), int64(was.Was.Failed), was.Was.Tokens})
	assert.Contains(t, mixed.Prev.Differs, "tools")
	assert.NotContains(t, mixed.Prev.Differs, "model")
	assert.Equal(t, new(int64(4_000)), stat(t, same, "make").Was.Total)
	assert.Empty(t, same.Prev.Differs)
}

func TestRefusedCallsDoNotStopTheComparison(t *testing.T) {
	t.Parallel()
	refused := turntimes.Tool{Name: "go test", Estimated: []int64{9_000}, NeverRan: 1}
	r := turntimes.Period([]turntimes.Row{row("old", 70*day), row("a", 10*day, refused), row("b", day, turntimes.Tool{Name: "go test", Estimated: []int64{4_000}})}, turntimes.Filter{Days: 7}, turntimes.Clock{Now: now, Since: now.Add(-60 * day)})
	got := stat(t, r, "go test")
	assert.Empty(t, got.Why)
	assert.Equal(t, new(int64(9_000)), got.Was.Median)
	assert.Equal(t, 1, got.Was.NeverRan)
}

func TestLineWaitsAreComparedOnlyAfterTheUpdate(t *testing.T) {
	t.Parallel()
	held := turntimes.Tool{Name: "make", Estimated: []int64{4_000}, Line: 1_000}
	free := turntimes.Tool{Name: "make", Estimated: []int64{4_000}}
	old := row("old", 70*day)
	waited := row("b", day, held)
	waited.Parts.Slot, waited.Parts.Model = 1_000, waited.Parts.Model-1_000
	rows := []turntimes.Row{old, row("a", 10*day, free), waited}

	before := turntimes.Period(rows, turntimes.Filter{Days: 7}, turntimes.Clock{Now: now, Since: now.Add(-8 * day)})
	after := turntimes.Period(rows, turntimes.Filter{Days: 7}, turntimes.Clock{Now: now, Since: now.Add(-15 * day)})

	assert.Contains(t, before.Prev.Differs, "queue")
	assert.Nil(t, stat(t, before, "make").Was.Total)
	assert.NotContains(t, after.Prev.Differs, "queue")
	assert.NotNil(t, stat(t, after, "make").Was.Total)
}

func TestPercentiles(t *testing.T) {
	t.Parallel()
	of := func(n int) turntimes.ToolStat {
		ms := make([]int64, 0, n)
		for i := n; i > 0; i-- {
			ms = append(ms, int64(i))
		}
		return stat(t, turntimes.Session([]turntimes.Row{row("a", day, turntimes.Tool{Name: "x", Exact: ms})}, 0, nil), "x")
	}

	assert.Equal(t, new(int64(10)), of(19).Median)
	assert.Nil(t, of(19).P95)
	assert.Equal(t, new(int64(10)), of(20).Median)
	assert.Equal(t, new(int64(19)), of(20).P95)
}

func TestComparisonStart(t *testing.T) {
	t.Parallel()
	since := now.Add(-day)
	rows := []turntimes.Row{row("ancient", 200*day), row("a", day)}

	got := turntimes.Period(rows, turntimes.Filter{Days: 30}, turntimes.Clock{Now: now, Since: since}).Prev

	assert.False(t, got.Ready)
	assert.Equal(t, since.Add(30*day), got.From)
	assert.True(t, turntimes.Period([]turntimes.Row{row("first", 14*day), row("a", day)}, turntimes.Filter{Days: 7}, turntimes.Clock{Now: now, Since: since}).Prev.Ready)
	assert.False(t, turntimes.Period([]turntimes.Row{row("first", 13*day), row("a", day)}, turntimes.Filter{Days: 7}, turntimes.Clock{Now: now, Since: since}).Prev.Ready)
}

func TestTurnBelongsToTheDayItBegan(t *testing.T) {
	t.Parallel()
	edge, cut := row("edge", 7*day+time.Second), row("a", 7*day-time.Second)
	cut.Cut = true
	rows := []turntimes.Row{row("first", 40*day), edge, cut}

	r := turntimes.Period(rows, turntimes.Filter{Days: 7}, turntimes.Clock{Now: now, Since: now.Add(-20 * day)})

	assert.Equal(t, 1, r.Turns)
	assert.Equal(t, 1, r.Prev.Turns)
	assert.Equal(t, 1, r.Cut)
	assert.Empty(t, r.CutTurns, "a turn number says nothing without its session")
}

func TestFilterKeepsTheChosenName(t *testing.T) {
	t.Parallel()
	codex := row("c", 20*day)
	codex.Agent, codex.Model = "codex", "6.3 Astra"
	r := turntimes.Period([]turntimes.Row{row("a", day), codex}, turntimes.Filter{Days: 7, Agent: "codex", Model: "6.3 Astra"}, turntimes.Clock{Now: now, Since: now})

	assert.Zero(t, r.Turns)
	assert.Equal(t, []string{"claude", "codex"}, r.Agents)
	assert.Equal(t, []string{"6.3 Astra", "Opus 5.6"}, r.Models)
}

func TestManyNamesFoldIntoOther(t *testing.T) {
	t.Parallel()
	tools := make([]turntimes.Tool, 0, 400)
	for i := range 400 {
		tools = append(tools, turntimes.Tool{Name: fmt.Sprintf("mcp__s__t%d", i), Exact: []int64{int64(i)}})
	}

	r := turntimes.Session([]turntimes.Row{row("a", day, tools...)}, 0, nil)

	assert.Len(t, r.Tools, 300)
	assert.Equal(t, 101, stat(t, r, "other").Calls)
}

func TestSessionAddsOwnWorkToItsTurn(t *testing.T) {
	t.Parallel()
	first, own, second := row("a", day), row("a2", day-time.Hour), row("b", day-2*time.Hour)
	own.Session, second.Session = first.Session, first.Session
	own.Own, own.Cut, second.Turn = true, true, 2
	live := row("live", 0)
	live.Session, live.Turn = first.Session, 3

	all := turntimes.Session([]turntimes.Row{first, own, second}, 0, &live)
	one := turntimes.Session([]turntimes.Row{first, own, second}, 1, &live)

	assert.Equal(t, 3, all.Turns)
	assert.Equal(t, []int{1}, all.CutTurns)
	assert.Equal(t, int64(400_000), all.Total)
	assert.Len(t, all.TurnList, 3)
	assert.True(t, all.TurnList[2].Live)
	assert.Equal(t, int64(200_000), one.Total)
	assert.Len(t, one.TurnList, 3)
}

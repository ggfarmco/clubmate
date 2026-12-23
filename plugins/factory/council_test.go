package main

import (
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func councilBoard() Board {
	b := developmentBoard()
	b.Title = "Dev"
	for _, id := range []string{"sec", "ops", "law"} {
		b.Roles = append(b.Roles, Role{ID: id, Title: id})
	}
	return b
}

func onStep(b Board, id string, fn func(*Step)) Board {
	b = b.clone()
	for i := range b.Steps {
		if b.Steps[i].ID == id {
			fn(&b.Steps[i])
		}
	}
	return b
}

type councilEnv struct {
	*pullEnv
	skew atomic.Int64
	b    Board
	who  map[string]Agent
}

var threeSeats = []string{"sec", "ops", "law"}

func (e *councilEnv) boot() {
	a := newTestAppOn(e.t, e.kv, func() time.Time { return time.Now().Add(time.Duration(e.skew.Load())) })
	a.wire(e.fx, e.host)
	e.t.Cleanup(a.stopWork)
	a.startLoop()
	e.a = a
}

func (e *councilEnv) restart() {
	e.a.stopWork()
	e.boot()
}

func newCouncilEnv(t *testing.T, step string, fn func(*Step)) *councilEnv {
	e := &councilEnv{pullEnv: &pullEnv{t: t, kv: newMemKV(), fx: newFakeExecutor(), host: &fakeHost{pages: map[string]string{}, dots: map[string]int{}}}, who: map[string]Agent{}}
	e.boot()
	b := onStep(councilBoard(), step, fn)
	b, err := e.a.store.addBoard(t.Context(), testWS, b, Editor{By: userLocal})
	require.NoError(t, err)
	e.b, err = e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error {
		b.Live, b.Version = true, 1
		return nil
	})
	require.NoError(t, err)
	for _, r := range append(slices.Clone(threeSeats), "architect", "developer", "analyst", "qa", "security") {
		e.who[r] = e.agent(agentWriteArgs{Name: "A " + r, Roles: []string{r}})
	}
	return e
}

func withExperts(s *Step) { s.Experts = threeSeats }

func (e *councilEnv) pass() {
	e.t.Helper()
	require.NoError(e.t, e.a.pullOnce(e.t.Context(), testWS))
}

func (e *councilEnv) get(id string) Card {
	c, ok := e.a.store.card(testWS, id)
	require.True(e.t, ok)
	return c
}

func (e *councilEnv) seats(id string, n int) []seat {
	e.t.Helper()
	var out []seat
	testutil.Eventually(e.t, func() bool {
		e.pass()
		k := e.get(id).atWork()
		if k == nil {
			return false
		}
		out = k.Seats
		return len(slices.DeleteFunc(slices.Clone(k.Seats), func(s seat) bool { return s.State != seatWorking || !s.Started })) == n
	}, waitFor)
	return out
}

func (e *councilEnv) as(run string) pluginsdk.CommandRun {
	cmd := userCmd(nil)
	cmd.Caller, cmd.Agent = "agt_"+run, true
	return cmd
}

func (e *councilEnv) say(c Card, k *council, s seat, word, reason string) (opinionReply, error) {
	out, err := opinionCommand(e.a, e.t.Context(), e.as(s.Run), opinionArgs{Card: c.ID, Council: k.ID, Word: word, Reason: reason})
	if err != nil {
		return opinionReply{}, err
	}
	return out.(opinionReply), nil
}

func (e *councilEnv) startsOf(role string) []StepStart {
	return slices.DeleteFunc(e.fx.Started(), func(s StepStart) bool { return s.Ref.Role != role })
}

func (e *councilEnv) prompts() string {
	var out strings.Builder
	for _, s := range e.fx.Started() {
		out.WriteString(s.Prompt)
	}
	for _, d := range e.fx.Delivered() {
		out.WriteString(d.Text)
	}
	return out.String()
}

func voting(rule string) func(*Step) {
	return func(s *Step) {
		s.Experts = threeSeats
		s.Gate = &Gate{Decider: userLocal, Committee: &Committee{Rule: rule}, Fallback: &Fallback{After: time.Hour, To: "model:fable"}}
	}
}

func (e *councilEnv) opinions(c Card, words ...string) {
	e.t.Helper()
	e.seats(c.ID, 3)
	k := e.get(c.ID).atWork()
	for i, w := range words {
		_, err := e.say(c, k, k.Seats[i], w, "reason of "+k.Seats[i].Role)
		require.NoError(e.t, err)
	}
}

func (e *councilEnv) leadDone(c Card, n int) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool {
		e.pass()
		_, held := e.a.store.claim(testWS, c.ID)
		return held && len(e.startsOf("Architect"))+len(slices.DeleteFunc(e.fx.Delivered(), func(d Delivery) bool { return d.Run != e.startsOf("Architect")[0].Run })) == n
	}, waitFor)
	cl, _ := e.a.store.claim(testWS, c.ID)
	_, err := stepDoneCommand(e.a, e.t.Context(), e.as(cl.Run), stepDoneArgs{Card: c.ID, Next: "dev", Notes: "the plan is ready"})
	require.NoError(e.t, err)
}

func TestTally(t *testing.T) {
	for _, tc := range []struct {
		rule       string
		n, yes, no int
		want       string
	}{
		{ruleAll, 3, 3, 0, outcomeOn},
		{ruleAll, 3, 2, 1, outcomeBack},
		{ruleAll, 3, 2, 0, outcomeUser},
		{ruleAll, 3, 0, 0, outcomeUser},
		{ruleMajority, 4, 3, 1, outcomeOn},
		{ruleMajority, 4, 2, 2, outcomeUser},
		{ruleMajority, 4, 1, 3, outcomeBack},
		{ruleMajority, 3, 1, 1, outcomeUser},
		{ruleMajority, 5, 2, 2, outcomeUser},
		{ruleAll, 0, 0, 0, outcomeUser},
	} {
		assert.Equal(t, tc.want, tally(tc.rule, tc.n, tc.yes, tc.no), "%+v", tc)
	}
}

func TestOpinionsStayHidden(t *testing.T) {
	e := newCouncilEnv(t, "architect", withExperts)
	c := e.card(e.b, "architect", "Two at once", time.Now())
	seats := e.seats(c.ID, 3)
	k := e.get(c.ID).council
	_, err := e.say(c, k, seats[0], wordAgainst, "the hidden reason")
	require.NoError(t, err)

	e.fx.Push(ExecEvent{Kind: execQuiet, Workspace: testWS, Card: c.ID, Run: seats[1].Run})
	testutil.Eventually(t, func() bool { return len(e.fx.Delivered()) == 1 }, waitFor)
	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: seats[1].Run, Text: "gone"})
	testutil.Eventually(t, func() bool { return len(e.startsOf(seats[1].Role)) == 2 }, waitFor)
	seen := e.prompts()

	second := e.startsOf(seats[1].Role)[1]
	for _, cmd := range []pluginsdk.CommandRun{e.as(second.Run), e.as("someone")} {
		card, err := cardCommand(e.a, t.Context(), cmd, cardArgs{Card: c.ID})
		require.NoError(t, err)
		thread, err := threadCommand(e.a, t.Context(), cmd, threadArgs{Card: c.ID})
		require.NoError(t, err)
		raw, err := json.Marshal([]any{card, thread})
		require.NoError(t, err)
		seen += string(raw)
	}
	shared, err := e.a.boardRecords(t.Context(), outgoing{ws: testWS, board: e.b.ID})
	require.NoError(t, err)
	raw, err := json.Marshal(shared.records)
	require.NoError(t, err)
	assert.NotContains(t, seen+string(raw), "the hidden reason")

	mine, err := cardCommand(e.a, t.Context(), userCmd(nil), cardArgs{Card: c.ID})
	require.NoError(t, err)
	raw, err = json.Marshal(mine)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "the hidden reason")
}

func TestCouncilSurvivesRestart(t *testing.T) {
	e := newCouncilEnv(t, "architect", voting(ruleMajority))
	c := e.card(e.b, "architect", "Restart", time.Now())
	seats := e.seats(c.ID, 3)
	k := e.get(c.ID).council
	_, err := e.say(c, k, seats[0], wordAgree, "before the restart")
	require.NoError(t, err)

	e.restart()
	e.pass()
	assert.Len(t, e.fx.Started(), 3)
	for _, s := range seats[1:] {
		_, err := e.say(c, k, s, wordAgree, "after it")
		require.NoError(t, err)
	}
	e.leadDone(c, 1)
	assert.Contains(t, e.startsOf("Architect")[0].Prompt, "before the restart")

	votes := e.seats(c.ID, 3)
	k = e.get(c.ID).ballot
	_, err = e.say(c, k, votes[0], wordAgainst, "vote one")
	require.NoError(t, err)
	e.restart()
	for _, s := range votes[1:] {
		_, err := e.say(c, k, s, wordAgainst, "vote more")
		require.NoError(t, err)
	}
	e.restart()
	e.leadDone(c, 2)
	assert.Equal(t, 1, e.get(c.ID).Loops["architect"+reviseKey])
	assert.Len(t, e.startsOf("sec"), 1)
}

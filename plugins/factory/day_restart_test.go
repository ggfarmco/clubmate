package main

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/plugins/factory/internal/dayretro"
)

func TestADailyRetroGoesOnAfterAStop(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev, qa := e.developer("Dev-1"), e.agent(agentWriteArgs{Name: "QA-1", Roles: []string{"QA"}})
	c := e.card(b, "done", "Export of a list", time.Now())
	for _, ag := range []Agent{dev, qa} {
		_, err := e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: ag.address(), Text: "ready"})
		require.NoError(t, err)
	}
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.State = stateDone; return nil })
	require.NoError(t, err)

	day := func() dayretro.Day {
		assert.NoError(t, e.a.days.Load(t.Context(), testWS))
		return e.a.days.Days(testWS)[0]
	}
	restart := func() {
		e.a.stopWork()
		e.kv.mu.Lock()
		e.kv.failPrefix = ""
		e.kv.mu.Unlock()
		e.host.mu.Lock()
		e.host.fails = nil
		e.host.mu.Unlock()
		e.a = e.start()
	}
	working := func(n int) {
		t.Helper()
		testutil.Eventually(t, func() bool {
			started := 0
			for _, s := range day().Seats() {
				if s.State == seatWorking && s.Started {
					started++
				}
			}
			return started == n
		}, waitFor)
	}
	say := func(ag Agent, args councilAnswerArgs) error {
		s := day().Council.Find(ag.ID)
		cmd := agentCmd(nil)
		cmd.Caller = "agt_" + s.Run
		args.Council, args.Round = day().Council.ID, day().Round()
		_, err := councilAnswerCommand(e.a, t.Context(), cmd, args)
		return err
	}
	stopAfterText := func(ag Agent, args councilAnswerArgs) {
		t.Helper()
		e.kv.mu.Lock()
		e.kv.failPrefix = "day/"
		e.kv.mu.Unlock()
		require.Error(t, say(ag, args))
		restart()
	}
	job := func(name string, args dayArgs) {
		t.Helper()
		testutil.Eventually(t, func() bool { return day().Runs[name].Started }, waitFor)
		cmd := agentCmd(nil)
		cmd.Caller = "agt_" + day().Runs[name].Run
		args.Day = day().ID
		_, err := dayCommand(e.a, t.Context(), cmd, args)
		require.NoError(t, err)
	}

	_, err = dayRunCommand(e.a, t.Context(), userCmd(nil), dayRunArgs{Cards: []string{c.ID}})
	require.NoError(t, err)
	working(2)
	stopAfterText(dev, councilAnswerArgs{Points: []councilPoint{{
		Title: "No test data", Text: "I made the data twice", Refs: []string{cardNo(c)},
		Proposal: "QA gives the data", Acts: []string{"developer|Ask QA for the data first.", dayretro.RoleBacklog + "|Seed data for the list"},
	}}})
	working(1)
	require.NoError(t, say(qa, councilAnswerArgs{None: "all was clear"}))

	testutil.Eventually(t, func() bool { return day().Stage == dayretro.StageList }, waitFor)
	points, err := e.a.days.Points(t.Context(), testWS, day())
	require.NoError(t, err)
	job(dayretro.JobList, dayArgs{Topics: []dayretro.Topic{{Title: "No test data", Points: []string{points[0].ID}}}})

	working(2)
	agree := councilAnswerArgs{Says: []councilSay{{Topic: day().Topics[0].ID, Stand: "agree", Proposal: 1, Text: "I need the data at the start", Fact: cardNo(c)}}}
	require.NoError(t, say(dev, agree))
	e.host.mu.Lock()
	e.host.fails = map[string]error{cmdid.BacklogAdd: errors.New("stopped here")}
	e.host.mu.Unlock()
	require.NoError(t, say(qa, agree))
	lessons := func() int {
		e.host.mu.Lock()
		defer e.host.mu.Unlock()
		return len(e.host.memNotes[dev.ID])
	}
	testutil.Eventually(t, func() bool { return lessons() == 1 }, waitFor)
	restart()
	job(dayretro.JobTidy, dayArgs{Finish: true})
	testutil.Eventually(t, func() bool { return day().Stage == dayretro.StageDone }, waitFor)

	assert.Len(t, e.fx.Started(), 4)
	assert.Len(t, e.fx.Delivered(), 2)
	assert.Equal(t, 1, lessons())
}

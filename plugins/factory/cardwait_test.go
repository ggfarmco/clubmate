package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (e *pullEnv) get(id string) Card {
	c, ok := e.a.store.card(testWS, id)
	require.True(e.t, ok)
	return c
}

func (e *pullEnv) waitOn(run string, args cardWaitArgs) (cardWaitReply, error) {
	cmd := userCmd(args)
	if run != "" {
		cmd = agentCmd(args)
		cmd.Caller = "agt_" + run
	}
	out, err := cardWaitCommand(e.a, e.t.Context(), cmd, args)
	reply, _ := out.(cardWaitReply)
	return reply, err
}

func (e *pullEnv) finish(c Card) {
	_, err := e.a.store.mutateCard(e.t.Context(), testWS, c.ID, func(c *Card) error {
		c.State, c.Step, c.Landing = stateDone, "done", &Landing{Commit: "1f0c2ab00aa"}
		return nil
	})
	require.NoError(e.t, err)
	e.a.poke(testWS)
}

func (e *pullEnv) prompts(run string) []string {
	var out []string
	for _, d := range e.fx.Delivered() {
		if d.Run == run {
			out = append(out, d.Text)
		}
	}
	return out
}

func TestACardGoesOnOnceAfterTheEndOfTheTurnThatRecordedTheWait(t *testing.T) {
	ends := map[string]func(e *pullEnv, card, run string){
		"asks, closed": func(e *pullEnv, card, run string) {
			e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: card, Run: run, Text: "I wait for #1. OK?", Turn: 1})
			e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: card, Run: run})
		},
		"asks, stays open": func(e *pullEnv, card, run string) {
			e.fx.Set(func(f *fakeExecutor) { f.StaysOpen = true })
			e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: card, Run: run, Text: "I wait for #1. OK?", Turn: 1})
		},
		"answer to a mention that asks": func(e *pullEnv, card, run string) {
			e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: card, Run: run, Text: "Shall I go on?", Turn: 2})
		},
		"quiet": func(e *pullEnv, card, run string) {
			e.fx.Push(ExecEvent{Kind: execQuiet, Workspace: testWS, Card: card, Run: run, Turn: 1})
		},
		"idle": func(e *pullEnv, card, run string) {
			e.fx.Push(ExecEvent{Kind: execIdle, Workspace: testWS, Card: card, Run: run})
		},
		"failed": func(e *pullEnv, card, run string) {
			e.fx.Push(ExecEvent{Kind: execFailed, Workspace: testWS, Card: card, Run: run, Text: "boom"})
		},
		"closed": func(e *pullEnv, card, run string) {
			e.fx.Push(ExecEvent{Kind: execFailed, Workspace: testWS, Card: card, Run: run, Text: landClosedText})
			e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: card, Run: run})
		},
		"landing refused": func(e *pullEnv, card, run string) {
			e.fx.Push(ExecEvent{Kind: execLandRefused, Workspace: testWS, Card: card, Run: run, Text: landRefusedText})
		},
		"event lost": func(e *pullEnv, card, run string) {
			e.fx.Set(func(f *fakeExecutor) { f.TurnsOver = map[string]bool{run: true} })
			e.a.pl.mu.Lock()
			clear(e.a.pl.turns)
			e.a.pl.mu.Unlock()
			e.a.poke(testWS)
		},
	}
	for name, end := range ends {
		lands := name == "closed" || name == "landing refused"
		for _, doneFirst := range []bool{false, true} {
			t.Run(name+", done first "+strconv.FormatBool(doneFirst), func(t *testing.T) {
				t.Parallel()
				e := newPullEnv(t)
				b := e.board()
				e.developer("Dev one")
				first := e.card(b, "analyst", "First", time.Now())
				c := e.card(b, "dev", "Second", time.Now())
				e.a.poke(testWS)
				run := e.starts(1)[0].Run
				e.fx.Set(func(f *fakeExecutor) { f.Turns = map[string]int{run: 1} })
				testutil.Eventually(t, func() bool { cl, _ := e.a.store.claim(testWS, c.ID); return cl.Started }, waitFor)
				if lands {
					_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
						cl, _ := e.a.store.claim(testWS, c.ID)
						require.NoError(t, e.a.store.setPastLocked(t.Context(), testWS, c.ID, cl.past()))
						require.NoError(t, e.a.store.dropClaimLocked(t.Context(), testWS, c.ID))
						c.Step, c.State, c.Landing = "merge", stateQueued, &Landing{Go: true, ByUser: true}
						return nil
					})
					require.NoError(t, err)
					e.a.poke(testWS)
					testutil.Eventually(t, func() bool { return e.get(c.ID).lands() }, waitFor)
				}
				reply, err := e.waitOn(run, cardWaitArgs{Card: c.ID, On: []string{"1"}, Step: e.get(c.ID).Step, Why: "it moves the code"})
				require.NoError(t, err)
				require.Equal(t, waitingNow, reply.State)
				require.Equal(t, stateWaitsForCard, e.get(c.ID).State)

				went := func() int {
					if lands {
						e.fx.mu.Lock()
						defer e.fx.mu.Unlock()
						return len(e.fx.Lands) - 1
					}
					return len(e.prompts(run))
				}
				if doneFirst {
					e.finish(first)
					testutil.Never(t, func() bool { return went() > 0 }, quietTime/3)
					end(e, c.ID, run)
				} else {
					end(e, c.ID, run)
					testutil.Never(t, func() bool { return went() > 0 }, quietTime/3)
					e.finish(first)
				}
				testutil.Eventually(t, func() bool { return went() == 1 }, waitFor)
				testutil.Eventually(t, func() bool { return e.get(c.ID).State == stateWorking }, waitFor)
				got := e.get(c.ID)
				testutil.Never(t, func() bool { return went() > 1 || len(e.fx.Started()) > 1 }, quietTime/3)
				assert.Empty(t, e.a.store.requestsOf(testWS, c.ID))
				if lands {
					assert.Zero(t, got.Landing.Refused)
					assert.Contains(t, strings.Join(e.fx.LandMore, ""), "#1 is in main as 1f0c2ab00.")
					return
				}
				cl, _ := e.a.store.claim(testWS, c.ID)
				assert.Equal(t, 1, cl.Tries)
				assert.Contains(t, e.prompts(run)[0], "#1 is in main as 1f0c2ab00.")
			})
		}
	}
}

func TestTheRingOfWaitsGoesThroughAThirdCard(t *testing.T) {
	waits := func(id string, on ...string) Card {
		c := Card{ID: id}
		for _, card := range on {
			c.After = append(c.After, CardWait{Card: card})
		}
		return c
	}
	cards := []Card{waits("one", "two"), waits("two", "four", "three"), waits("three")}
	assert.Equal(t, []string{"three", "one", "two", "three"}, ringOf(cards, "three", "one"))
	assert.Nil(t, ringOf(cards, "one", "three"))
}

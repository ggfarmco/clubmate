package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

const (
	waitFor   = 5 * time.Second
	quietTime = 300 * time.Millisecond
)

type hostCall struct {
	ID   string
	Args any
}

type fakeHost struct {
	mu    sync.Mutex
	calls []string
	sent  []hostCall
	pages map[string]string
	dots  map[string]int
	posts []hostPost

	replies map[string]any
	fails   map[string]error

	memNotes map[string][]Note
	memOps   map[string]applyReply
	memDown  bool

	secret string
}

type hostPost struct {
	Method string
	Params any
}

func (h *fakeHost) RunCommandFor(ctx context.Context, _, id, workspaceID string, args any, out any) error {
	return h.RunCommand(ctx, id, workspaceID, args, out)
}

func (h *fakeHost) RunCommand(_ context.Context, id, _ string, args any, out any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, id)
	h.sent = append(h.sent, hostCall{ID: id, Args: args})
	if err := h.fails[id]; err != nil {
		return err
	}
	if reply, ok := h.replies[id]; ok && out != nil {
		raw, _ := json.Marshal(reply)
		return json.Unmarshal(raw, out)
	}
	if in, ok := args.(contract.MaskedText); ok {
		text := in.Text
		if h.secret != "" {
			text = strings.ReplaceAll(text, h.secret, "‹DB_PASS›")
		}
		out.(*contract.MaskedText).Text = text
		return nil
	}
	if id == cmdid.MemoryNotes || id == cmdid.MemoryApply {
		res, err := h.memoryCall(id, args.(map[string]any))
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(res)
		return json.Unmarshal(raw, out)
	}
	if id != cmdid.WikiRead {
		return nil
	}
	text, ok := h.pages[args.(map[string]string)["page"]]
	if !ok {
		return errors.New("not found")
	}
	raw, _ := json.Marshal(map[string]string{"content": text})
	return json.Unmarshal(raw, out)
}

func (h *fakeHost) memoryCall(id string, args map[string]any) (any, error) {
	if h.memDown {
		return nil, errors.New("memory plugin not ready, try again")
	}
	if h.memNotes == nil {
		h.memNotes, h.memOps = map[string][]Note{}, map[string]applyReply{}
	}
	opID, _ := args["opId"].(string)
	if id == cmdid.MemoryNotes {
		out := notesReply{Notes: map[string][]Note{}}
		for _, ag := range args["agents"].([]string) {
			out.Notes[ag] = slices.Clone(h.memNotes[ag])
		}
		if done, ok := h.memOps[opID]; ok {
			out.Applied = &done
		}
		return out, nil
	}
	if done, ok := h.memOps[opID]; ok && opID != "" {
		return done, nil
	}
	next := map[string][]Note{}
	out := applyReply{Notes: map[string][]Note{}, Meta: args["meta"].(string)}
	for _, op := range args["ops"].([]noteOp) {
		notes, ok := next[op.Agent]
		if !ok {
			notes = slices.Clone(h.memNotes[op.Agent])
		}
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == op.ID })
		switch {
		case op.Op == opRemove && i < 0:
			return nil, errors.New("note not found: " + op.ID)
		case op.Op == opRemove:
			notes = slices.Delete(notes, i, i+1)
		case i < 0:
			notes = append(notes, op.Note)
		default:
			notes[i] = op.Note
		}
		if len(notes) > maxMemory {
			return nil, errors.New(errMemoryFull.Error())
		}
		next[op.Agent] = notes
	}
	for ag, notes := range next {
		h.memNotes[ag], out.Notes[ag] = notes, slices.Clone(notes)
	}
	if opID != "" {
		h.memOps[opID] = out
	}
	return out, nil
}

func (h *fakeHost) Call(_ context.Context, method string, params, _ any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.posts = append(h.posts, hostPost{Method: method, Params: params})
	return nil
}

func (h *fakeHost) SetNeedsYou(_ context.Context, ws, section string, count int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dots[ws+"/"+section] = count
	return nil
}

type pullEnv struct {
	t    *testing.T
	kv   *memKV
	fx   *fakeExecutor
	host *fakeHost
	a    *app
}

func newPullEnv(t *testing.T) *pullEnv {
	e := &pullEnv{t: t, kv: newMemKV(), fx: newFakeExecutor(), host: &fakeHost{pages: map[string]string{}, dots: map[string]int{}}}
	e.a = e.start()
	return e
}

func (e *pullEnv) start() *app {
	a := newTestAppOn(e.t, e.kv, time.Now)
	a.wire(e.fx, e.host)
	e.t.Cleanup(a.stopWork)
	a.startLoop()
	return a
}

func (e *pullEnv) board() Board {
	board := developmentBoard()
	board.Title = "Dev"
	b, err := e.a.store.addBoard(e.t.Context(), testWS, board, Editor{By: userLocal})
	require.NoError(e.t, err)
	b, err = e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error {
		b.Live, b.Version = true, 1
		return nil
	})
	require.NoError(e.t, err)
	return b
}

func (e *pullEnv) agent(args agentWriteArgs) Agent {
	out, err := agentWriteCommand(e.a, e.t.Context(), agentCmd(args), args)
	require.NoError(e.t, err)
	return out.(agentView).Agent
}

func (e *pullEnv) developer(name string) Agent {
	return e.agent(agentWriteArgs{Name: name, Roles: []string{"Developer"}})
}

func (e *pullEnv) card(b Board, step, title string, since time.Time) Card {
	c, err := e.a.store.addCard(e.t.Context(), testWS, Card{Board: b.ID, Title: title, Step: step, State: stateQueued, Since: since, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(e.t, err)
	return c
}

func (e *pullEnv) starts(n int) []StepStart {
	testutil.Eventually(e.t, func() bool { return len(e.fx.Started()) == n }, waitFor)
	return e.fx.Started()
}

func TestTwoAgentsNeverTakeOneCardStep(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev one")
	e.developer("Dev two")
	c := e.card(b, "dev", "One card", time.Now())

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { assert.NoError(t, e.a.pullOnce(t.Context(), testWS)) })
	}
	wg.Wait()

	assert.Equal(t, c.ID, e.starts(1)[0].Card)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
}

func TestALimitWithAFallbackModelIsNoWaitOnTheCard(t *testing.T) {
	e, clk := newClockEnv(t)
	e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, Fallbacks: &[]string{"limit=model:codex/gpt-5.5"}})
	b := e.board()
	c := e.card(b, "dev", "One card", clk.now())
	e.a.poke(testWS)
	run := e.starts(1)[0].Run
	e.fx.Push(ExecEvent{Kind: execStarted, Workspace: testWS, Card: c.ID, Run: run})
	state := func(want string) func() bool {
		return func() bool { got, _ := e.a.store.card(testWS, c.ID); return got.State == want }
	}
	testutil.Eventually(t, func() bool { cl, _ := e.a.store.claim(testWS, c.ID); return cl.Started }, waitFor)

	clk.advance(59 * time.Second)
	until := clk.now().Add(5 * time.Hour)
	e.fx.Set(func(f *fakeExecutor) {
		f.Caps[runtimeClaude], f.StopErr = CapacityState{LimitUntil: &until}, errors.New("busy")
	})
	e.fx.Push(ExecEvent{Kind: execLimit, Workspace: testWS, Card: c.ID, Run: run, Until: &until})
	testutil.Eventually(t, state(stateWaitsForLimit), waitFor)
	clk.advance(2 * time.Second)
	e.fx.Set(func(f *fakeExecutor) { f.StopErr = nil })
	e.tick()
	testutil.Eventually(t, state(stateWorking), waitFor)
	clk.advance(10 * time.Minute)

	got, _ := e.a.store.card(testWS, c.ID)
	log := e.a.store.log(testWS, c.ID)
	require.True(t, slices.ContainsFunc(log, func(s spell) bool { return s.State == stateWaitsForLimit }))
	sums := cardTimes(b, got, log, nil, nil, clk.now()).sums()
	assert.NotContains(t, sums, partLimit)
	assert.Equal(t, 11*time.Minute, sums[partWork])
}

func TestALimitOfAnotherModelKeepsTheAgentOnItsOwn(t *testing.T) {
	e, clk := newClockEnv(t)
	until := clk.now().Add(5 * time.Hour)
	e.fx.Set(func(f *fakeExecutor) {
		f.Caps[runtimeClaude+"/fable"], f.Caps[runtimeClaude+"/opus"] = CapacityState{LimitUntil: &until}, CapacityState{Free: true}
	})
	e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, Runtime: new(runtimeClaude), Model: new("opus"), Fallbacks: &[]string{"limit=model:codex/gpt-5.5"}})
	e.card(e.board(), "dev", "One card", clk.now())
	e.a.poke(testWS)
	got := e.starts(1)[0]
	assert.Equal(t, []string{runtimeClaude, "opus"}, []string{got.Runtime, got.Model})
}

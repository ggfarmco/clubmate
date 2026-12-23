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

func (h *fakeHost) stores(value string, fail error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.secret = value
	h.fails = map[string]error{cmdid.SecretsMaskText: fail}
}

type hostPost struct {
	Method string
	Params any
}

func (h *fakeHost) sentTo(id string) []hostCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []hostCall
	for _, c := range h.sent {
		if c.ID == id {
			out = append(out, c)
		}
	}
	return out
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

func (h *fakeHost) notesOf(agent string) []Note {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.memNotes[agent])
}

func (h *fakeHost) setMemoryDown(down bool) {
	h.mu.Lock()
	h.memDown = down
	h.mu.Unlock()
}

func (h *fakeHost) Call(_ context.Context, method string, params, _ any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.posts = append(h.posts, hostPost{Method: method, Params: params})
	return nil
}

func (h *fakeHost) posted() []hostPost {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.posts)
}

func (h *fakeHost) SetNeedsYou(_ context.Context, ws, section string, count int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dots[ws+"/"+section] = count
	return nil
}

func (h *fakeHost) dot(ws string) (int, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n, ok := h.dots[ws+"/"+factorySection]
	return n, ok
}

func (h *fakeHost) called() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.calls)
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

func (e *pullEnv) restart() {
	e.a.stopWork()
	e.a = e.start()
}

func (e *pullEnv) board() Board {
	board := developmentBoard()
	board.Title = "Dev"
	b, err := e.a.store.addBoard(e.t.Context(), testWS, board)
	require.NoError(e.t, err)
	b, err = e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, func(b *Board) error {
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

func (e *pullEnv) pull() {
	require.NoError(e.t, e.a.pullOnce(e.t.Context(), testWS))
}

func (e *pullEnv) starts(n int) []StepStart {
	testutil.Eventually(e.t, func() bool { return len(e.fx.Started()) == n }, waitFor)
	return e.fx.Started()
}

func (e *pullEnv) started(card string) claim {
	var cl claim
	testutil.Eventually(e.t, func() bool {
		cl, _ = e.a.store.claim(testWS, card)
		return cl.Started
	}, waitFor)
	return cl
}

func (e *pullEnv) cardNow(id string) Card {
	c, ok := e.a.store.card(testWS, id)
	require.True(e.t, ok)
	return c
}

func (e *pullEnv) stepDone(session, card, next string) (any, error) {
	args := stepDoneArgs{Card: card, Next: next, Notes: "done"}
	cmd := agentCmd(args)
	cmd.Caller = session
	return stepDoneCommand(e.a, e.t.Context(), cmd, args)
}

func TestFreeAgentTakesTheOldestQueuedCardOfItsStep(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	now := time.Now()
	newer := e.card(b, "dev", "Newer card", now)
	older := e.card(b, "dev", "Add a login page!", now.Add(-time.Hour))
	e.card(b, "qa", "Another step", now.Add(-2*time.Hour))
	e.developer("Dev")

	e.pull()

	s := e.starts(1)[0]
	cl := e.started(older.ID)
	assert.Equal(t, StepStart{
		Workspace: testWS, Card: older.ID, Step: "dev", Kind: "feature", Size: "M", Branch: "factory/2-add-a-login-page",
		Run: cl.Run, Runtime: runtimeClaude,
	}, StepStart{
		Workspace: s.Workspace, Card: s.Card, Step: s.Step, Kind: s.Kind, Size: s.Size, Branch: s.Branch,
		Run: s.Run, Runtime: s.Runtime,
	})
	assert.Regexp(t, `^fs_`, cl.Run)
	assert.Equal(t, stateWorking, e.cardNow(older.ID).State)
	assert.Equal(t, "factory/2-add-a-login-page", e.cardNow(older.ID).Branch)
	assert.Equal(t, stateQueued, e.cardNow(newer.ID).State)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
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

func TestAgentTakesAtMostItsCardsAtOnce(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"developer"}, CardsAtOnce: new(2)})
	now := time.Now()
	for i := range 3 {
		e.card(b, "dev", "card", now.Add(time.Duration(i)*time.Minute))
	}

	e.pull()
	first := e.starts(2)[0]
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 2 }, quietTime)

	e.started(first.Card)
	_, err := e.stepDone("agt_"+first.Run, first.Card, "qa")
	require.NoError(t, err)

	third := e.starts(3)[2]
	assert.NotContains(t, []string{first.Card, e.fx.Started()[1].Card}, third.Card)
	assert.Equal(t, "qa", e.cardNow(first.Card).Step)
}

func TestClaimSurvivesARestartWithoutASecondSession(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	ag := e.developer("Dev")
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)

	e.restart()

	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
	cl, ok := e.a.store.claim(testWS, c.ID)
	require.True(t, ok)
	assert.Equal(t, run, cl.Run)
	assert.Equal(t, stateWorking, e.cardNow(c.ID).State)
	agents, err := agentsCommand(e.a, t.Context(), agentCmd(nil))
	require.NoError(t, err)
	assert.Equal(t, []agentView{{Agent: ag, Memory: []Note{}}}, agents)
}

func TestStartLostInACrashIsRetriedWithTheSameRun(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	c := e.card(b, "dev", "card", time.Now())
	e.fx.Set(func(f *fakeExecutor) { f.StartErr = errors.New("the Mac went down") })
	e.pull()
	run := e.starts(1)[0].Run
	testutil.Eventually(t, func() bool {
		cl, _ := e.a.store.claim(testWS, c.ID)
		return cl.Fails == 1
	}, waitFor)

	e.fx.Set(func(f *fakeExecutor) { f.StartErr = nil })
	e.restart()

	assert.Equal(t, run, e.starts(2)[1].Run)
	assert.Equal(t, run, e.started(c.ID).Run)
	assert.Equal(t, stateWorking, e.cardNow(c.ID).State)
}

func TestWorkingCardWithoutAClaimAfterACrashStartsAgain(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	c := e.card(b, "dev", "Lost its claim", time.Now())
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.State = stateWorking
		return nil
	})
	require.NoError(t, err)

	e.restart()
	e.pull()

	e.starts(1)
	assert.Equal(t, stateWorking, e.cardNow(c.ID).State)
	assert.Equal(t, "dev", e.started(c.ID).Step)
}

func TestStepEndedWithoutAResultStartsOnceThenBlocks(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	first := e.starts(1)[0].Run
	e.started(c.ID)

	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: first})
	second := e.starts(2)[1].Run
	assert.NotEqual(t, first, second)
	assert.Equal(t, 2, e.started(c.ID).Tries)

	e.restart()
	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: second})

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateBlocked }, waitFor)
	assert.Equal(t, whyNoResult, e.cardNow(c.ID).Why)
	_, held := e.a.store.claim(testWS, c.ID)
	assert.False(t, held)
	require.NoError(t, e.a.tl.load(t.Context(), testWS, c.ID))
	last := e.a.tl.list(testWS, c.ID, 0, 1)
	require.Len(t, last, 1)
	assert.Equal(t, Entry{Kind: entryMark, Step: "dev", Text: whyNoResult, Run: second}, Entry{Kind: last[0].Kind, Step: last[0].Step, Text: last[0].Text, Run: last[0].Run})
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 2 }, quietTime)
}

func TestLimitOfOneRuntimeHoldsOnlyItsAgents(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Claude dev")
	e.agent(agentWriteArgs{Name: "Codex QA", Roles: []string{"QA"}, Runtime: new(runtimeCodex)})
	until := time.Now().Add(time.Hour)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &until} })
	held := e.card(b, "dev", "held", time.Now())
	qa := e.card(b, "qa", "goes on", time.Now())

	e.pull()

	s := e.starts(1)[0]
	assert.Equal(t, qa.ID, s.Card)
	assert.Equal(t, runtimeCodex, s.Runtime)
	assert.Equal(t, stateWaitsForLimit, e.cardNow(held.ID).State)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
}

func TestWorkThatComesBackGoesToTheOpenRunOfTheStep(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	e.agent(agentWriteArgs{Name: "QA", Roles: []string{"qa"}})
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	dev := e.starts(1)[0].Run
	e.started(c.ID)
	_, err := e.stepDone("agt_"+dev, c.ID, "qa")
	require.NoError(t, err)
	qa := e.starts(2)[1].Run
	e.started(c.ID)

	_, err = e.stepDone("agt_"+qa, c.ID, "dev")
	require.NoError(t, err)

	testutil.Eventually(t, func() bool { return len(e.fx.Delivered()) == 1 }, waitFor)
	d := e.fx.Delivered()[0]
	assert.Equal(t, Delivery{Card: c.ID, Run: dev, Wake: true}, Delivery{Card: d.Card, Run: d.Run, Wake: d.Wake})
	assert.Contains(t, d.Text, "[Clubmate factory]")
	assert.Equal(t, dev, e.started(c.ID).Run)
	assert.Len(t, e.fx.Started(), 2)
}

func TestFailedSessionBlocksTheCardWithTheReason(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	c := e.card(b, "dev", "Break it", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)

	e.fx.Push(ExecEvent{Kind: execFailed, Workspace: testWS, Card: c.ID, Run: run, Text: "Claude exited with status 1."})

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateBlocked }, waitFor)
	assert.Equal(t, whyFailed+"Claude exited with status 1.", e.cardNow(c.ID).Why)
	_, held := e.a.store.claim(testWS, c.ID)
	assert.False(t, held)
}

func (e *pullEnv) fill(b Board, role string, filler Address) {
	_, err := e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, func(b *Board) error {
		setRole(b.Roles, role, exactRole(filler))
		return nil
	})
	require.NoError(e.t, err)
}

func TestModelFilledRoleStartsTheStepOnItsModelOnceAcrossARestart(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	addr := Address("model:codex/gpt-5.5")
	e.fill(b, "analyst", addr)
	c := e.card(b, "analyst", "Think it over", time.Now())

	e.pull()

	s := e.starts(1)[0]
	assert.Equal(t, []string{runtimeCodex, "gpt-5.5", "analyst"}, []string{s.Runtime, s.Model, s.Step})
	assert.Contains(t, s.Prompt, "You are gpt-5.5 (model) (Analyst)")
	cl := e.started(c.ID)
	assert.Equal(t, addr, cl.Agent)

	e.restart()

	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
	now, ok := e.a.store.claim(testWS, c.ID)
	require.True(t, ok)
	assert.Equal(t, cl.Run, now.Run)
	assert.Equal(t, stateWorking, e.cardNow(c.ID).State)
}

func TestUserFilledStepAsksTheUserInsteadOfWaitingInQueue(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.fill(b, "qa", userLocal)
	c := e.card(b, "qa", "Check it by hand", time.Now())

	e.pull()

	now := e.cardNow(c.ID)
	assert.Equal(t, []string{stateAsksYou, "the QA step is yours: do it, then move the card"}, []string{now.State, now.Ask})
	assert.Equal(t, columnNeedsYou, cardColumn(now, b))
	assert.Empty(t, e.fx.Started())
}

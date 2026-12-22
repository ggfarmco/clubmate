package main

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (e *pullEnv) runtimes(codex RuntimeInfo) {
	codex.Name = runtimeCodex
	e.fx.Set(func(f *fakeExecutor) {
		f.Rts = []RuntimeInfo{{Name: runtimeClaude, Usable: true, State: runtimeReady}, codex}
	})
}

func (e *pullEnv) marks(card string) []string {
	require.NoError(e.t, e.a.tl.load(e.t.Context(), testWS, card))
	var out []string
	for _, en := range e.a.tl.list(testWS, card, 0, 100) {
		if en.Kind == entryMark {
			out = append(out, en.Text)
		}
	}
	return out
}

func TestAgentThatCannotRunHereIsSkippedAndAloneBlocksTheCardAtOnce(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "A codex dev", Roles: []string{"Developer"}, Runtime: new(runtimeCodex)})
	e.developer("Claude dev")
	e.agent(agentWriteArgs{Name: "Codex QA", Roles: []string{"QA"}, Runtime: new(runtimeCodex)})
	e.runtimes(RuntimeInfo{State: runtimeHard, Why: "this repo has Tool call gates"})
	now := time.Now()
	first := e.card(b, "dev", "first", now.Add(-time.Minute))
	second := e.card(b, "dev", "second", now)
	qa := e.card(b, "qa", "check", now)

	e.pull()

	s := e.starts(1)[0]
	assert.Equal(t, []string{first.ID, runtimeClaude}, []string{s.Card, s.Runtime})
	assert.Equal(t, stateQueued, e.cardNow(second.ID).State)
	why := "no agent of QA can run here: Codex QA runs on codex: this repo has Tool call gates"
	assert.Equal(t, []string{stateBlocked, why}, []string{e.cardNow(qa.ID).State, e.cardNow(qa.ID).Why})
	assert.Equal(t, []string{why}, e.marks(qa.ID))
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
}

func TestCardForAnUnknownRuntimeIsBlocked(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	ag := e.agent(agentWriteArgs{Name: "Old dev", Roles: []string{"Developer"}, Runtime: new(runtimeCodex)})
	ag.Runtime = "gone"
	_, err := e.a.store.putAgent(t.Context(), testWS, ag, false)
	require.NoError(t, err)
	c := e.card(b, "dev", "card", time.Now())

	e.pull()

	why := "no agent of Developer can run here: Old dev runs on gone: this Mac does not have it"
	assert.Equal(t, []string{stateBlocked, why}, []string{e.cardNow(c.ID).State, e.cardNow(c.ID).Why})
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 0 }, quietTime)
}

func TestCardWaitsForASignInAndIsTakenAfterIt(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Codex dev", Roles: []string{"Developer"}, Runtime: new(runtimeCodex)})
	e.runtimes(RuntimeInfo{State: runtimeSignIn, Why: "sign in"})
	c := e.card(b, "dev", "card", time.Now())

	e.pull()

	assert.Equal(t, []string{stateQueued, "waits for a sign-in to codex"}, []string{e.cardNow(c.ID).State, e.cardNow(c.ID).Waits})
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 0 }, quietTime)

	e.runtimes(RuntimeInfo{State: runtimeReady})
	e.pull()

	assert.Equal(t, c.ID, e.starts(1)[0].Card)
	assert.Empty(t, e.cardNow(c.ID).Waits)
}

func TestAgentOnARuntimeToInstallTakesTheCardWithAMark(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Codex dev", Roles: []string{"Developer"}, Runtime: new(runtimeCodex)})
	e.runtimes(RuntimeInfo{State: runtimeInstall, Why: "install · about 400 MB"})
	c := e.card(b, "dev", "card", time.Now())

	e.pull()

	assert.Equal(t, runtimeCodex, e.starts(1)[0].Runtime)
	assert.Equal(t, []string{"Codex dev takes this step; Clubmate first installs its own codex adapter (about 400 MB)"}, e.marks(c.ID))
}

func TestLimitedAgentBesideAFullOneKeepsTheCardQueued(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Codex dev", Roles: []string{"Developer"}, Runtime: new(runtimeCodex)})
	busy := e.card(b, "dev", "busy", time.Now().Add(-time.Minute))
	e.pull()
	assert.Equal(t, busy.ID, e.starts(1)[0].Card)
	e.developer("Claude dev")
	until := time.Now().Add(time.Hour)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &until} })
	c := e.card(b, "dev", "waits for a free agent", time.Now())

	e.pull()

	assert.Equal(t, stateQueued, e.cardNow(c.ID).State)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
}

func (e *pullEnv) fallbackDev(name string) Agent {
	args := agentWriteArgs{
		Name: name, Roles: []string{"Developer"}, Effort: new("high"), Instructions: new("Write the test first."),
		Fallbacks: &[]string{"limit=model:codex/gpt-5.5"},
	}
	out, err := agentWriteCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	return out.(agentView).Agent
}

func (e *pullEnv) limit(runtime string) time.Time {
	until := time.Now().Add(time.Hour)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtime] = CapacityState{LimitUntil: &until} })
	return until
}

func TestLimitedAgentTakesTheCardOnItsFallbackModelAlsoAfterARestart(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.fallbackDev("Dev")
	until := e.limit(runtimeClaude)
	e.fx.Set(func(f *fakeExecutor) { f.StartErr = errors.New("the Mac went down") })
	c := e.card(b, "dev", "card", time.Now())

	e.pull()

	s := e.starts(1)[0]
	assert.Equal(t, []string{runtimeCodex, "gpt-5.5", ""}, []string{s.Runtime, s.Model, s.Effort})
	assert.Contains(t, s.Prompt, "Write the test first.")
	assert.Equal(t, []string{"Dev takes this step on gpt-5.5 (model): claude is limited until " + until.Format(clockLayout)}, e.marks(c.ID))

	e.fx.Set(func(f *fakeExecutor) { f.StartErr = nil })
	e.restart()

	again := e.starts(2)[1]
	assert.Equal(t, []string{s.Run, runtimeCodex, "gpt-5.5"}, []string{again.Run, again.Runtime, again.Model})
	assert.Equal(t, agentAddress(e.a.store.agents(testWS)[0].ID), e.started(c.ID).Agent)
}

func TestFallbackRunNeverReusesTheOpenRunOnTheLimitedRuntime(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.fallbackDev("Dev")
	e.agent(agentWriteArgs{Name: "QA", Roles: []string{"qa"}, Runtime: new(runtimeCodex)})
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	dev := e.starts(1)[0].Run
	e.started(c.ID)
	_, err := e.stepDone("agt_"+dev, c.ID, "qa")
	require.NoError(t, err)
	qa := e.starts(2)[1].Run
	e.started(c.ID)
	e.limit(runtimeClaude)

	_, err = e.stepDone("agt_"+qa, c.ID, "dev")
	require.NoError(t, err)

	s := e.starts(3)[2]
	assert.NotEqual(t, dev, s.Run)
	assert.Equal(t, runtimeCodex, s.Runtime)
	assert.Empty(t, e.fx.Delivered())
}

func TestLimitFallbackMustBeAModelOnAnotherRuntime(t *testing.T) {
	e := newPullEnv(t)
	write := func(args agentWriteArgs) error {
		_, err := agentWriteCommand(e.a, t.Context(), userCmd(args), args)
		return err
	}
	for _, fb := range []string{"limit=model:claude/fable", "limit=model:fable", "limit=user:local"} {
		assert.ErrorIs(t, write(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, Fallbacks: &[]string{fb}}), errFallbackLimit, fb)
	}
	ag := e.fallbackDev("Dev")
	assert.ErrorIs(t, write(agentWriteArgs{Agent: ag.ID, Name: "Dev", Roles: []string{"Developer"}, Runtime: new(runtimeCodex)}), errFallbackLimit)
}

func TestTrialSaysClubmateInstallsItsOwnAdapter(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Codex QA", Roles: []string{"QA"}, Runtime: new(runtimeCodex)})
	e.runtimes(RuntimeInfo{State: runtimeInstall, Why: "install · about 400 MB"})

	out, err := trialCommand(e.a, t.Context(), userCmd(boardArgs{Board: b.ID}), boardArgs{Board: b.ID})
	require.NoError(t, err)

	assert.Contains(t, out.(trialReply).Items, TrialItem{Step: "qa", Problem: "Codex QA runs on codex, which is not installed yet: Clubmate installs its own codex adapter at the first step (about 400 MB); a codex CLI on PATH is not used"})
}

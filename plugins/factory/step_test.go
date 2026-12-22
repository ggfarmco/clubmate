package main

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestStepDoneRefusesAnotherRun(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)
	e.fx.Set(func(f *fakeExecutor) { f.Callers["agt_other"] = "fs_other" })

	for _, session := range []string{"agt_other", "agt_unknown"} {
		_, err := e.stepDone(session, c.ID, "qa")
		require.ErrorIs(t, err, errNotStepRun, session)
	}
	assert.Equal(t, "dev", e.cardNow(c.ID).Step)
	assert.Equal(t, run, e.started(c.ID).Run)
}

func TestStepPromptCarriesTheKnowledgeText(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.setRisk(b, secretsRule)
	e.host.pages["team/dev.md"] = "Run make lint-tests before you land."
	e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, Knowledge: &[]string{"team/dev.md"}})
	e.card(b, "dev", "card", time.Now())

	e.pull()

	s := e.starts(1)[0]
	assert.Contains(t, s.Prompt, "Run make lint-tests before you land.")
	assert.Contains(t, s.Prompt, "factory_step_done")
	assert.Contains(t, s.Prompt, "one of these labels: secrets.")
	assert.Equal(t, []Page{{Path: "team/dev.md", Text: "Run make lint-tests before you land."}}, s.Knowledge)
}

func TestNotesAreForTheUserOnlyBeforeTheirGate(t *testing.T) {
	b := developmentBoard()
	merge := slices.IndexFunc(b.Steps, func(s Step) bool { return s.ID == "merge" })
	b.Steps[merge].Gate.Decider = userLocal
	want := map[string]bool{"architect": true, "security": true}

	for _, s := range b.Steps[:merge] {
		assert.Equal(t, want[s.ID], userReadsNotes(b, s), s.ID)
	}

	b.Steps[merge].Gate.Decider = "model:fable"
	security, _ := stepOf(b, "security")
	assert.False(t, userReadsNotes(b, security))
}

func TestStepEndPostsNothing(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)

	_, err := e.stepDone("agt_"+run, c.ID, "qa")
	require.NoError(t, err)

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).Step == "qa" }, waitFor)
	testutil.Never(t, func() bool {
		for _, id := range e.host.called() {
			if id == "notify.post" {
				return true
			}
		}
		return false
	}, quietTime)
}

package main_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const longScript = `{"resume":true,"prompt":[
	{"match":"Grow","prefix":true,"update":{"sessionUpdate":"usage_update","used":300000,"size":1000000}},
	{"match":"[Clubmate handoff notes]","prefix":true,"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"The form is half done. Which colour do you want for the button?"}}}
]}`

func TestACardGoesOnWithItsStepWhenItsSessionIsHandedOff(t *testing.T) {
	f := newFlowOn(t, longScript)
	card, dev := f.cardAt("dev", "")
	f.commit(dev.Worktree, "login.go", "package login\n")
	f.grow(dev.ID)
	next := f.nextSession(card, "dev")
	assert.Equal(t, dev.Worktree, next.Worktree)
	testutil.Eventually(t, func() bool { return f.prompts("Go on from the place where the earlier session stopped") == 1 }, flowWait)
	assert.Equal(t, "working", f.cardReply(card).Card.State)
	require.Error(t, f.as(dev.ID, "factory.step-done", map[string]any{"card": card, "next": "qa", "now": "The step is done.", "notes": "From the closed session."}, nil))

	f.stepDone(next.ID, card, "qa", "The login page is in login.go.")
	f.nextSession(card, "qa")
	asked := f.prompts("[Clubmate handoff notes]")
	f.grow(next.ID)
	testutil.Eventually(t, func() bool { return f.prompts("Grow the context.") >= 3 }, flowWait)
	require.NoError(t, f.user("factory.move", map[string]any{"card": card, "step": "merge"}, nil))
	f.waitCard(card, func(c flowCard) bool { return c.Landing != nil && c.Landing.Asked })
	require.NoError(t, f.land(next, "feat: add a login page"))
	f.waitCard(card, func(c flowCard) bool { return c.State == "done" })
	assert.Equal(t, asked, f.prompts("[Clubmate handoff notes]"))
	assert.Equal(t, 2, f.sessionsPerStep(card)["dev"])
}

func TestACardIsNotAskedForNotesAgainSoonAfterAHandoffThatFailed(t *testing.T) {
	f := newFlowOn(t, strings.ReplaceAll(longScript, "?", "."), "CLUBMATE_AGENTS_HANDOFF_ASK=1s")
	runGitIn(t, f.repo, "branch", "release")
	card, architect := f.cardAt("architect", "release")
	runGitIn(t, architect.Worktree, "branch", "-m", "release", "renamed")

	f.grow(architect.ID)
	testutil.Eventually(t, func() bool { return f.prompts("The handoff did not happen") == 1 }, flowWait)
	f.grow(architect.ID)
	testutil.Eventually(t, func() bool { return f.prompts("Grow the context.") == 2 }, flowWait)
	testutil.Never(t, func() bool { return f.prompts("[Clubmate handoff notes]") > 1 }, time.Second)
	assert.Equal(t, 1, f.sessionsPerStep(card)["architect"])
}

func (f *flow) cardAt(step, base string) (string, flowRow) {
	f.t.Helper()
	var b boardView
	require.NoError(f.t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Dev", "repo": f.repo, "base": base}, &b))
	for name, role := range map[string]string{"Devi": "Developer", "Quinn": "QA", "Archie": "Architect"} {
		require.NoError(f.t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{role}}, nil))
	}
	require.NoError(f.t, f.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	var made cardView
	require.NoError(f.t, f.user("factory.card-add", map[string]any{"title": "A login page", "text": "With a password field.", "board": b.ID}, &made))
	require.NoError(f.t, f.user("factory.move", map[string]any{"card": made.ID, "step": step}, nil))
	row := f.nextSession(made.ID, step)
	f.waitCard(made.ID, func(c flowCard) bool { return c.State == "working" })
	return made.ID, row
}

func (f *flow) grow(session string) {
	f.t.Helper()
	require.NoError(f.t, f.user("agents.prompt", map[string]any{"session": session, "text": "Grow the context."}, nil))
}

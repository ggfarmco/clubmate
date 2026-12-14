package main_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestClosingASessionTellsTheAgentItsMessageWasNotDelivered(t *testing.T) {
	t.Parallel()
	senderEnd := holdFile(t)
	f := start(t, map[string]any{"steering": true, "idle": true, "prompt": []map[string]any{{"match": "long", "wait": senderEnd}, {"match": "hold", "wait": holdFile(t)}}})
	workspace := f.workspace(t, newRepo(t))
	sender, target := f.newSession(t, workspace), f.newSession(t, workspace)
	f.prompt(t, workspace, target, "hold")
	f.prompt(t, workspace, sender, "long")
	senderAgent := f.agentID(t, workspace, sender)
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "long" })
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "hold" })
	require.NoError(t, f.runAs(t, workspace, sender, "agents.prompt", map[string]any{"session": target, "text": "please rebase"}, nil))
	f.prompt(t, workspace, target, "from the user")

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": target}, nil))
	write(t, senderEnd, "")

	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) != "long" && promptText(t, c) != "hold" })
	want := `[Clubmate] Your message to "hold" (` + target + `) was not delivered: the session closed before it read it. It starts: "please rebase"`
	assert.Equal(t, []string{want}, f.promptsTo(t, senderAgent, "not delivered"))
	for _, c := range f.calls(t, "_session/steering") {
		assert.NotContains(t, promptText(t, c), "not delivered")
	}
}

func TestClosingATreeDoesNotWakeAChildThatClosesWithIt(t *testing.T) {
	t.Parallel()
	gate := holdFile(t)
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "hold", "wait": gate}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "hold")
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "plan"})
	write(t, gate, "")
	turns := f.waitStatus(t, workspace, kid.Session, "done").Turns
	require.NoError(t, f.runAs(t, workspace, kid.Session, "agents.prompt", map[string]any{"session": parent, "text": "ready"}, nil))

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": parent}, nil))

	f.waitStatus(t, workspace, kid.Session, "closed")
	testutil.Never(t, func() bool { return f.session(t, workspace, kid.Session).Turns > turns }, time.Second)
}

func TestARemovedWorktreeTellsTheAgentItsMessageWasNotDelivered(t *testing.T) {
	t.Parallel()
	gate := holdFile(t)
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "plan", "wait": gate}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	git(t, repo, "checkout", "-qb", "feat")
	workspace := f.workspace(t, repo)
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "plan") })
	require.NoError(t, f.runAs(t, workspace, parent, "agents.prompt", map[string]any{"session": kid.Session, "text": "also the docs"}, nil))

	git(t, repo, "worktree", "remove", "--force", kid.Worktree)
	write(t, gate, "")

	f.waitPromptWith(t, "its worktree was removed before it read it", "also the docs")
}

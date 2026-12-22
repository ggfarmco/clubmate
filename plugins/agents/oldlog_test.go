package main_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/sdui"
)

func TestOldQuizAndStepsStillOpen(t *testing.T) {
	t.Parallel()
	log, err := os.ReadFile("testdata/old-quiz.jsonl")
	require.NoError(t, err)
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"permission": permissionScript()}}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.waitStarted(t, workspace, session)
	f.waitSaved(t, workspace)
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	log = []byte(strings.NewReplacer(fixtureWorktree, repo, fixtureWorkspace, workspace, "agt_0000000000000001", session).Replace(string(log)))
	require.NoError(t, os.WriteFile(filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl"), log, 0o600))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.sessions", map[string]any{}, nil) == nil }, restartWait)

	entries := f.transcript(t, workspace, session).Entries
	questions := ofKind(entries, "elicitation")
	require.Len(t, questions, 2)
	assert.Equal(t, []string{"form", "form"}, []string{questions[0].Elicitation.Mode, questions[1].Elicitation.Mode})
	assert.Empty(t, ofKind(entries, "step"))
	assert.False(t, f.session(t, workspace, session).NeedsYou)
	storecontract.Check(t, "./plugins/agents -run OldQuizAndSteps", "agents-transcript-quiz.json", normalize(t, strings.NewReplacer(repo, fixtureWorktree, workspace, fixtureWorkspace), f.rawTranscript(t, workspace, session)))

	f.prompt(t, workspace, session, "go on")
	f.waitStatus(t, workspace, session, "waiting")
	perms := ofKind(f.transcript(t, workspace, session).Entries, "permission")
	require.Len(t, perms, 1)
	assert.Equal(t, "permission-7", perms[0].ID)
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		shown := func(text string) bool {
			return slices.ContainsFunc(cardsOf(n, "text"), func(x sdui.Node) bool { return x.Props["text"] == text })
		}
		return shown("Answered · Why does the limiter check for less than 1?") && shown("Cancelled · Where does the bucket grow?")
	})
}

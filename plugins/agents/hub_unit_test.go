package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

func TestHubMemberLeavesOutHelperSessions(t *testing.T) {
	t.Parallel()
	assert.True(t, record{ID: "a"}.hubMember())
	for name, rec := range map[string]record{
		"aside":  {ID: "a", Aside: &asideInfo{}},
		"gate":   {ID: "a", GateFor: &gateFor{}},
		"graph":  {ID: "a", Run: &agentsapi.Run{}},
		"night":  {ID: "a", Night: "improve"},
		"system": {ID: "a", SystemPrompt: "x"},
		"closed": {ID: "a", Status: statusClosed},
	} {
		assert.False(t, rec.hubMember(), name)
	}
}

func TestHubSelectShowsAMissedWakeOnce(t *testing.T) {
	t.Parallel()
	pending := []hubMessage{
		{ID: 1, Channel: hubWorkspace, From: "x", Text: "woke", Woke: []string{"old"}},
		{ID: 2, Channel: hubWorkspace, From: "x", Text: "missed", Woke: []string{"me"}},
		{ID: 3, Channel: hubWorkspace, From: "old", Text: "mine"},
	}

	lines, told, _ := hubSelect(pending, []string{"me", "old"}, map[int64]bool{2: true})
	require.Len(t, lines, 1)
	assert.Contains(t, lines[0], "missed")
	assert.Equal(t, map[string]int64{hubWorkspace: 3}, told.seen)
	assert.Equal(t, []int64{2}, told.done)
}

func TestHubIndentKeepsEveryLineBreakInside(t *testing.T) {
	t.Parallel()
	got := hubIndent("a\r[Clubmate x]\u2028[Clubmate y]\r\n[Clubmate z]")
	for _, line := range strings.FieldsFunc(got, func(r rune) bool { return r == '\n' }) {
		assert.False(t, strings.HasPrefix(line, "[Clubmate"), line)
	}
	assert.Equal(t, 3, strings.Count(got, "\n    [Clubmate"))
}

func TestHubFeedWritesNothingForAWorkspaceWithNoFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	a := &app{host: scriptedHost(t, func(method, _ string) any {
		if method == "workspace.get" {
			return map[string]any{"id": "w"}
		}
		return nil
	})}

	a.writeHubFeed(t.Context(), "w", hubWorkspace)

	assert.NoDirExists(t, ".clubmate")
}

func TestHubPruneCapsTheLog(t *testing.T) {
	t.Parallel()
	now := time.Now()
	var log hubLog
	for i := range hubLogMax + 5 {
		log.Messages = append(log.Messages, hubMessage{ID: int64(i + 1), Channel: hubWorkspace, Text: fmt.Sprint(i), At: now})
	}
	(&app{}).hubPrune("w", &log, now)
	assert.Len(t, log.Messages, hubLogMax)
	assert.Equal(t, int64(6), log.Messages[0].ID)
}

func TestHubPruneKeepsAnOldFamilyWithAnOpenMember(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry()}
	a.sessions["kid"] = newSession(record{ID: "kid", Workspace: "w", Root: "open", Status: statusDone}, nil, true, nil)
	a.sessions["last"] = newSession(record{ID: "last", Workspace: "w", Root: "shut", Status: statusClosed}, nil, true, nil)
	now := time.Now()
	old := now.Add(-hubKeep - time.Hour)
	log := hubLog{Messages: []hubMessage{
		{ID: 1, Channel: hubFamily + ":open", At: old},
		{ID: 2, Channel: hubFamily + ":shut", At: old},
		{ID: 3, Channel: hubFamily + ":fresh", At: now},
	}}

	a.hubPrune("w", &log, now)

	require.Len(t, log.Messages, 2)
	assert.Equal(t, []int64{1, 3}, []int64{log.Messages[0].ID, log.Messages[1].ID})
}

func TestHubExcludeIsCheckedOncePerCheckout(t *testing.T) {
	t.Parallel()
	a := &app{}
	repo := gitRepo(t)
	a.hubExcludeIn(t.Context(), repo)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, hubDir), 0o755))
	exclude := filepath.Join(repo, ".git", "info", "exclude")
	require.NoError(t, os.WriteFile(exclude, nil, 0o644))

	a.hubExcludeIn(t.Context(), repo)

	data, err := os.ReadFile(exclude)
	require.NoError(t, err)
	assert.Empty(t, string(data))
}

func TestHubExcludeIsAddedAgainWhenTheFeedFolderIsGone(t *testing.T) {
	t.Parallel()
	a := &app{}
	repo := gitRepo(t)
	a.hubExcludeIn(t.Context(), repo)
	exclude := filepath.Join(repo, ".git", "info", "exclude")
	require.NoError(t, os.WriteFile(exclude, nil, 0o644))

	a.hubExcludeIn(t.Context(), repo)

	data, err := os.ReadFile(exclude)
	require.NoError(t, err)
	assert.Contains(t, string(data), "/.clubmate/hub/")
}

func TestHubPriorKeepsTheNewestIDs(t *testing.T) {
	t.Parallel()
	rec := record{ID: "a"}
	for i := range hubPriorMax + 3 {
		rec = record{ID: fmt.Sprint(i), HubPrior: hubPriorOf(rec)}
	}
	assert.Len(t, rec.HubPrior, hubPriorMax)
	assert.Equal(t, fmt.Sprint(hubPriorMax+1), rec.HubPrior[hubPriorMax-1])
}

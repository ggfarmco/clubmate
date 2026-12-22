package main

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
)

const tidySession = "agt_00000000000000a1"

var tidyStart = time.Date(2027, 1, 1, 5, 0, 0, 0, time.Local)

func (ta *testApp) at(now time.Time) {
	ta.now = func() time.Time { return now }
	ta.store.now = ta.now
}

func (ta *testApp) tidyCandidates() tidyOut {
	ta.t.Helper()
	var out tidyOut
	require.NoError(ta.t, ta.run(cmdid.MemoryTidyCandidates, tidySession, map[string]any{}, &out))
	return out
}

func (ta *testApp) seedPair() {
	ta.t.Helper()
	ta.write(tidySession, writeArgsFor("auth-token", "", "Auth token refresh in the gateway"))
	args := writeArgsFor("auth-refresh", "", "Gateway auth token refresh")
	args["replace"] = false
	ta.write(tidySession, args)
}

func briefKeys(list []factLine) []string {
	out := make([]string, 0, len(list))
	for _, b := range list {
		out = append(out, b.Key)
	}
	return out
}

func TestCandidatesFindPairsAndStaleButNotPinned(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	repo := newRepo(t)
	a.h.setWorktree(tidySession, repo)
	a.at(tidyStart.Add(-40 * 24 * time.Hour))
	a.seedPair()
	for _, f := range []Fact{
		{Key: "pinned-rule", Scope: repoPrefix + repo, Type: "project", Title: "Pinned rule", Description: "d", Body: "b", Pinned: true},
		{Key: "note-one", Scope: agentPrefix + "dev", Type: "note", Title: "Gateway auth token refresh", Description: "d", Body: "b"},
		{Key: "note-two", Scope: agentPrefix + "dev", Type: "note", Title: "Auth token refresh gateway", Description: "d", Body: "b"},
		{Key: "other-repo", Scope: repoPrefix + "/other", Type: "project", Title: "Other repo fact", Description: "d", Body: "b"},
	} {
		_, _, err := a.store.Upsert(t.Context(), f)
		require.NoError(t, err)
	}
	a.at(tidyStart)

	out := a.tidyCandidates()

	require.Len(t, out.Pairs, 1)
	assert.ElementsMatch(t, []string{"auth-token", "auth-refresh"}, []string{out.Pairs[0].A.Key, out.Pairs[0].B.Key})
	assert.ElementsMatch(t, []string{"auth-token", "auth-refresh"}, briefKeys(out.Stale))
}

func TestReviewedCandidatesDoNotReturnNextDay(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	repo := newRepo(t)
	a.h.setWorktree(tidySession, repo)
	a.at(tidyStart.Add(-40 * 24 * time.Hour))
	a.seedPair()
	a.at(tidyStart)
	require.Len(t, a.tidyCandidates().Pairs, 1)
	require.NoError(t, a.h.StorageSet(t.Context(), lastTidyKey, tidyMark{Sessions: []string{tidySession}}))
	require.Len(t, a.tidyCandidates().Pairs, 1)

	a = a.restart()
	a.h.setWorktree(tidySession, repo)
	a.at(tidyStart.Add(24 * time.Hour))
	assert.Equal(t, tidyOut{Pairs: []tidyPair{}, Stale: []factLine{}}, a.tidyCandidates())

	args := writeArgsFor("auth-token", "", "Auth token refresh in the gateway")
	args["body"], args["replace"] = "changed body", true
	a.write(tidySession, args)
	again := a.tidyCandidates()
	assert.Len(t, again.Pairs, 1)
	assert.Empty(t, again.Stale)

	a.at(tidyStart.Add(31 * 24 * time.Hour))
	late := a.tidyCandidates()
	assert.Empty(t, late.Pairs)
	assert.ElementsMatch(t, []string{"auth-token", "auth-refresh"}, briefKeys(late.Stale))
}

func TestTidyStartsOneSessionPerRepoWithCandidates(t *testing.T) {
	a := newTestApp(t)
	busy, quiet := newRepo(t), newRepo(t)
	a.workspaceWith(busy, quiet)
	a.h.setWorktree(tidySession, busy)
	a.enginePlugin()
	a.at(tidyStart.Add(-40 * 24 * time.Hour))
	a.seedPair()
	var mu sync.Mutex
	var started []map[string]any
	a.h.setHandle(func(id, ws string, args any) (any, error) {
		if id == cmdid.AgentsNew {
			mu.Lock()
			started = append(started, args.(map[string]any))
			mu.Unlock()
			return map[string]string{"session": "agt_0123456789abcdef"}, nil
		}
		return nil, nil
	})
	a.at(tidyStart)

	a.dailyTidy(t.Context())
	a.dailyTidy(t.Context())
	h := a.h
	a = a.restart()
	a.at(tidyStart.Add(time.Hour))
	a.dailyTidy(t.Context())

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, started, 1)
	assert.Equal(t, busy, started[0]["worktree"])
	assert.Equal(t, "review", started[0]["kind"])
	assert.Equal(t, 1, h.commandCalls("notify.post"))
	var mark tidyMark
	_, err := h.StorageGet(t.Context(), lastTidyKey, &mark)
	require.NoError(t, err)
	assert.Equal(t, []string{"agt_0123456789abcdef"}, mark.Sessions)
}

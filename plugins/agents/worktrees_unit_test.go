package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestClassifyWorktree(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	day := 24 * time.Hour
	session := &worktreeSessionRef{ID: "s"}
	task := &worktreeTask{Title: "t"}
	tests := []struct {
		name  string
		row   worktreeRow
		hand  bool
		stale bool
		group string
	}{
		{name: "idle one second short of 30 days", row: worktreeRow{gitWorktree: gitWorktree{MadeBy: "agents", Committed: ago(30*day - time.Second)}}, group: groupOther},
		{name: "idle exactly 30 days", row: worktreeRow{gitWorktree: gitWorktree{MadeBy: "agents", Committed: ago(30 * day)}}, stale: true, group: groupStale},
		{name: "opening resets idle", row: worktreeRow{gitWorktree: gitWorktree{MadeBy: "agents", Committed: ago(90 * day), LastOpened: ago(10 * day)}}, group: groupOther},
		{name: "made recently from an old base is not idle", row: worktreeRow{gitWorktree: gitWorktree{MadeBy: "agents", Committed: ago(40 * day), Created: ago(day)}}, group: groupOther},
		{name: "session activity resets idle", row: worktreeRow{gitWorktree: gitWorktree{MadeBy: "agents", Committed: ago(40 * day)}, Active: ago(day)}, group: groupOther},
		{name: "merged is stale at once", row: worktreeRow{gitWorktree: gitWorktree{MadeBy: "agents", Merged: true, Committed: ago(day)}}, stale: true, group: groupStale},
		{name: "live is never stale", row: worktreeRow{gitWorktree: gitWorktree{MadeBy: "agents", Merged: true, Committed: ago(90 * day)}, Live: true, Session: session}, group: groupLive},
		{name: "current is never stale", row: worktreeRow{Now: true, gitWorktree: gitWorktree{Current: true, Merged: true, Committed: ago(90 * day)}, Session: session}, group: groupNow},
		{name: "the main checkout is never stale or by hand", row: worktreeRow{gitWorktree: gitWorktree{Main: true, Committed: ago(90 * day)}}, group: groupOther},
		{name: "no madeBy and no session is by hand", row: worktreeRow{gitWorktree: gitWorktree{Committed: ago(day)}}, hand: true, group: groupHand},
		{name: "by hand beats stale", row: worktreeRow{gitWorktree: gitWorktree{Committed: ago(90 * day)}}, hand: true, stale: true, group: groupHand},
		{name: "a session record is not by hand", row: worktreeRow{gitWorktree: gitWorktree{Committed: ago(day)}, Session: session, Task: task}, group: groupTask},
		{name: "stale beats task, so Stale counts every merged worktree", row: worktreeRow{gitWorktree: gitWorktree{Merged: true, Committed: ago(day)}, Session: session, Task: task}, stale: true, group: groupStale},
		{name: "opened within 7 days is recent", row: worktreeRow{gitWorktree: gitWorktree{Main: true, LastOpened: ago(7 * day)}}, group: groupRecent},
		{name: "opened over 7 days ago is not", row: worktreeRow{gitWorktree: gitWorktree{Main: true, LastOpened: ago(7*day + time.Second)}}, group: groupOther},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			row := tt.row
			row.classify(now)

			assert.Equal(t, tt.hand, row.ByHand, "byHand")
			assert.Equal(t, tt.stale, row.Stale, "stale")
			assert.Equal(t, tt.group, row.Group, "group")
		})
	}
}

func TestJoinWorktreesKeepsTheLatestSessionActivity(t *testing.T) {
	t.Parallel()
	now := time.Now()
	index := []gitWorktree{{Repo: "/r", Path: "/r/wt", Committed: now.Add(-90 * 24 * time.Hour)}}
	older := now.Add(-40 * 24 * time.Hour)
	latest := now.Add(-time.Hour)
	facts := []sessionFact{
		{rec: record{ID: "closed", Worktree: "/r/wt", Status: statusClosed, UpdatedAt: latest}},
		{rec: record{ID: "open", Worktree: "/r/wt", Status: statusIdle, UpdatedAt: older}},
	}

	rows := joinWorktrees(index, facts, "", now)

	assert.Equal(t, latest, rows[0].Active)
	assert.False(t, rows[0].Stale)
}

func TestJoinWorktreesPicksTheLiveSession(t *testing.T) {
	t.Parallel()
	now := time.Now()
	index := []gitWorktree{{Repo: "/r", Path: "/r", Main: true}, {Repo: "/r", Path: "/r/.worktrees/a", MadeBy: "agents"}}
	facts := []sessionFact{
		{rec: record{ID: "old", Worktree: "/r/.worktrees/a", Title: "Old", Status: statusDone, UpdatedAt: now}},
		{rec: record{ID: "busy", Worktree: "/r/.worktrees/a/sub", Title: "Busy", Status: statusRunning, UpdatedAt: now.Add(-time.Hour)}, live: true},
	}

	rows := joinWorktrees(index, facts, "", now)

	assert.Nil(t, rows[1].Session)
	got := rows[0]
	assert.Equal(t, "/r/.worktrees/a", got.Path)
	assert.True(t, got.Live)
	assert.Equal(t, worktreeSessionRef{ID: "busy", Title: "Busy", Status: statusRunning}, *got.Session)
	assert.Equal(t, worktreeTask{Title: "Busy", State: statusRunning}, *got.Task)
}

func TestJoinWorktreesSaysWhatAClosedSessionLeft(t *testing.T) {
	t.Parallel()
	now := time.Now()
	index := []gitWorktree{
		{Repo: "/r", Path: "/r/.worktrees/a", Committed: now, Merged: true},
		{Repo: "/r", Path: "/r/.worktrees/b", Committed: now},
	}
	facts := []sessionFact{
		{rec: record{ID: "a", Worktree: "/r/.worktrees/a", Title: "A", Status: statusClosed}},
		{rec: record{ID: "b", Worktree: "/r/.worktrees/b", Title: "B", Status: statusClosed}},
	}

	rows := joinWorktrees(index, facts, "", now)

	byPath := map[string]string{}
	for _, row := range rows {
		byPath[row.Path] = row.Task.State
	}
	assert.Equal(t, wordMerged, byPath["/r/.worktrees/a"])
	assert.Equal(t, wordOnBranch, byPath["/r/.worktrees/b"])
}

func TestJoinWorktreesNamesTheTaskOnEachFolderRow(t *testing.T) {
	t.Parallel()
	now := time.Now()
	index := []gitWorktree{
		{Repo: "/ads", Path: "/ads/.worktrees/pause", Branch: "feat/pause", Committed: now},
		{Repo: "/auth", Path: "/auth/.worktrees/pause", Branch: "feat/pause", Committed: now},
		{Repo: "/auth", Path: "/auth/.worktrees/other", Branch: "other", Committed: now},
	}
	owner := record{ID: "boss", Title: "Pause reason", Status: statusDone, Task: &taskRecord{Slug: "pause", Repos: []taskRepo{
		{Path: "/ads", Name: "ads", Session: "kid1", State: landMerged},
		{Path: "/auth", Name: "auth", Session: "kid2", State: landFailed},
		{Path: "/snap", Name: "snap", State: landWaits},
	}}}
	facts := []sessionFact{
		{rec: owner},
		{rec: record{ID: "kid1", Worktree: "/ads/.worktrees/pause", Title: "ads work", Status: statusDone}},
		{rec: record{ID: "kid2", Worktree: "/auth/.worktrees/pause", Title: "auth work", Status: statusRunning}, live: true},
	}

	rows := joinWorktrees(index, facts, "", now)

	words := map[string]worktreeTask{}
	for _, r := range rows {
		if r.Task != nil {
			words[r.Path] = *r.Task
		}
	}
	assert.Equal(t, worktreeTask{Session: "boss", Title: "Pause reason", State: wordMerged}, words["/ads/.worktrees/pause"])
	assert.Equal(t, worktreeTask{Session: "boss", Title: "Pause reason", State: wordFailed}, words["/auth/.worktrees/pause"])
}

func TestJoinWorktreesLeavesAGoneWorktreeOffTheMainCheckout(t *testing.T) {
	t.Parallel()
	index := []gitWorktree{{Repo: "/r", Path: "/r", Main: true}}
	facts := []sessionFact{
		{rec: record{ID: "boss", Status: statusClosed, Task: &taskRecord{Slug: "pause", Repos: []taskRepo{{Path: "/r", Session: "kid"}}}}},
		{rec: record{ID: "kid", Worktree: "/r/.worktrees/gone", Status: statusClosed}},
	}

	rows := joinWorktrees(index, facts, "", time.Now())

	assert.Nil(t, rows[0].Session)
}

func TestJoinWorktreesOrdersLiveFirstAndStaleLast(t *testing.T) {
	t.Parallel()
	now := time.Now()
	old := now.Add(-90 * 24 * time.Hour)
	index := []gitWorktree{
		{Repo: "/r", Path: "/stale", MadeBy: "agents", Committed: old},
		{Repo: "/r", Path: "/hand", Committed: now},
		{Repo: "/r", Path: "/rest", MadeBy: "agents", Committed: now},
		{Repo: "/r", Path: "/recent", MadeBy: "agents", LastOpened: now},
		{Repo: "/r", Path: "/live", MadeBy: "agents", Committed: old},
	}
	facts := []sessionFact{{rec: record{ID: "s", Worktree: "/live", Status: statusRunning}, live: true}}

	rows := joinWorktrees(index, facts, "", now)

	var paths []string
	for _, row := range rows {
		paths = append(paths, row.Path)
	}
	assert.Equal(t, []string{"/live", "/recent", "/rest", "/hand", "/stale"}, paths)
}

func TestJoinWorktreesNowIsTheRowOfTheFolderCodeShows(t *testing.T) {
	t.Parallel()
	now := time.Now()
	index := []gitWorktree{
		{Repo: "/a", Path: "/a", Main: true, Current: true, Committed: now},
		{Repo: "/b", Path: "/b", Main: true, Current: true, Committed: now},
	}

	rows := joinWorktrees(index, nil, "/b", now)
	byRepo := map[string]worktreeRow{rows[0].Repo: rows[0], rows[1].Repo: rows[1]}
	assert.True(t, byRepo["/b"].Now)
	assert.False(t, byRepo["/a"].Now)
	assert.Equal(t, groupOther, byRepo["/a"].Group)

	rows = joinWorktrees(index, nil, "", now)
	assert.Equal(t, "/a", rows[0].Repo, "with no editor to ask, Code is on the first folder")
	assert.True(t, rows[0].Now)
}

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

const (
	otherWS = "ws_other"
	thirdWS = "ws_third"
)

var errHost = errors.New("host down")

func (f *fakeHost) engineEvents() []engineOut {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []engineOut
	for _, e := range f.events {
		if e.topic != changedTopic {
			continue
		}
		var got engineOut
		if json.Unmarshal(e.payload, &got) == nil {
			out = append(out, got)
		}
	}
	return out
}

func (f *fakeHost) stored(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return string(f.storage[key])
}

func (ta *testApp) baselineRepos() map[string]usage {
	ta.t.Helper()
	var b baseline
	_, err := ta.h.StorageGet(ta.t.Context(), baselineKey, &b)
	require.NoError(ta.t, err)
	return b.Repos
}

func (ta *testApp) waitBaseline(repos ...string) {
	ta.t.Helper()
	testutil.Eventually(ta.t, func() bool {
		got := ta.baselineRepos()
		return !slices.ContainsFunc(repos, func(r string) bool { _, ok := got[r]; return !ok })
	}, 5*time.Second)
}

func (ta *testApp) dailyChecks() {
	ta.t.Helper()
	ta.startBaseline()
	ta.dailyImport(ta.t.Context())
	ta.baselineMu.Lock()
	defer ta.baselineMu.Unlock()
}

func (ta *testApp) factKeys() []string {
	ta.t.Helper()
	facts, err := ta.store.List(ta.t.Context(), nil)
	require.NoError(ta.t, err)
	out := make([]string, 0, len(facts))
	for _, f := range facts {
		out = append(out, f.Scope+" "+f.Key)
	}
	slices.Sort(out)
	return out
}

func toolCalls(factID string) map[string]map[string]any {
	return map[string]map[string]any{
		cmdid.MemorySearch:         {"query": "title"},
		cmdid.MemoryGet:            {"id": factID},
		cmdid.MemoryWrite:          writeArgsFor("k2", "user", "Other"),
		cmdid.MemoryForget:         {"id": factID, "reason": "x"},
		cmdid.MemoryExport:         {},
		cmdid.MemoryTidyCandidates: {},
	}
}

func TestSharedRepoFollowsTheWorkspaceOfTheSession(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Demo", "/shared"), workspaceOf(otherWS, "Other", "/shared"))
	a.switchTo(enginePlugin)
	w := a.write("", writeArgsFor("k", "user", "Title"))
	a.write("", writeArgsFor("go-rule", "path:/shared:*.go", "Go rule"))
	block := func(in string) (string, string) {
		var b blockOut
		require.NoError(t, a.runVia(cmdid.MemoryBlock, viaAgents, map[string]any{"in": in, "session": "agt_1", "worktree": "/shared"}, &b))
		var p pathsOut
		require.NoError(t, a.runVia(cmdid.MemoryPaths, viaAgents, map[string]any{"in": in, "session": "agt_1", "worktree": "/shared", "paths": []string{"a.go"}}, &p))
		return b.Text, p.Text
	}
	offBlock, offPaths := block(otherWS)
	assert.Empty(t, offBlock+offPaths)
	onBlock, onPaths := block(testWS)
	assert.Contains(t, onBlock, "Title")
	assert.Contains(t, onPaths, "Go rule")

	a.h.setSession(otherWS, "agt_off", "/shared")
	for id, args := range toolCalls(w.Fact.ID) {
		err := a.runCmd(pluginsdk.CommandRun{ID: id, WorkspaceID: otherWS, Agent: true, Caller: "agt_off"}, args, nil)
		assert.ErrorIs(t, err, errEngineFiles, id)
	}
	require.NoError(t, a.runVia(cmdid.MemoryApply, viaFactory, map[string]any{"ops": []map[string]any{{"agent": "fa_1", "op": "put", "id": "fn_1", "text": "note", "at": time.Now()}}}, nil))
	require.NoError(t, a.runVia(cmdid.MemoryNotes, viaFactory, map[string]any{"agents": []string{"fa_1"}}, nil))
}

func TestToolsRefuseASessionOfAnotherWorkspace(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Demo", "/r1"), workspaceOf(otherWS, "Other", "/r2"), workspaceOf(thirdWS, "Home"))
	a.switchTo(enginePlugin)
	a.switchIn(otherWS, enginePlugin)
	w := a.write("", writeArgsFor("k", "user", "Title"))
	a.h.setSession(otherWS, "agt_other", "/r2")
	a.h.setSession(thirdWS, "agt_home", "")
	search := map[string]any{"query": "title"}
	require.NoError(t, a.runCmd(pluginsdk.CommandRun{ID: cmdid.MemorySearch, WorkspaceID: otherWS, Agent: true, Caller: "agt_other"}, search, nil))

	for _, session := range []string{"agt_other", "agt_home"} {
		for id, args := range toolCalls(w.Fact.ID) {
			for _, agent := range []bool{true, false} {
				err := a.runCmd(pluginsdk.CommandRun{ID: id, WorkspaceID: testWS, Agent: agent, Caller: session}, args, nil)
				assert.ErrorIs(t, err, errOtherWorkspace, "%s %s agent=%v", session, id, agent)
			}
		}
	}
	err := a.runCmd(pluginsdk.CommandRun{ID: cmdid.MemorySearch, WorkspaceID: thirdWS, Agent: true, Caller: "agt_home"}, search, nil)
	require.ErrorIs(t, err, errEngineFiles)
}

func TestCommandsNeedOneKnownWorkspace(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Clubmate", "/r1"), workspaceOf(otherWS, "Twin", "/r2"), workspaceOf(thirdWS, "twin", "/r3"))
	a.memFile("/r1", "k.md", memDoc("k", "project", "K", "Body"))
	for _, tt := range []struct{ in, want string }{
		{"", "Clubmate, Twin, twin"},
		{"nope", "Clubmate, Twin, twin"},
		{"TWIN", otherWS + ", " + thirdWS},
	} {
		for id, args := range map[string]map[string]any{
			cmdid.MemoryEngine: {"engine": "plugin"},
			cmdid.MemoryImport: {},
			cmdid.MemoryReport: {},
		} {
			args["in"] = tt.in
			assert.ErrorContains(t, a.run(id, "", args, nil), tt.want, "%s %q", id, tt.in)
		}
	}
	assert.Empty(t, a.h.stored(engineKey))
	assert.Empty(t, a.factKeys())

	a.switchIn(" clubmate ", enginePlugin)
	a.switchIn(thirdWS, enginePlugin)
	var all, one engineOut
	require.NoError(t, a.run(cmdid.MemoryEngine, "", map[string]any{}, &all))
	require.Len(t, all.Workspaces, 3)
	assert.Equal(t, []string{"Clubmate plugin", "Twin files", "twin plugin"}, []string{
		all.Workspaces[0].Name + " " + all.Workspaces[0].Engine,
		all.Workspaces[1].Name + " " + all.Workspaces[1].Engine,
		all.Workspaces[2].Name + " " + all.Workspaces[2].Engine,
	})
	require.NoError(t, a.run(cmdid.MemoryEngine, "", map[string]any{"in": otherWS}, &one))
	assert.Equal(t, all.Workspaces[1:2], one.Workspaces)
}

func TestImportsReadOnlyTheirWorkspaces(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Demo", "/r1", "/shared"), workspaceOf(otherWS, "Other", "/shared", "/off"))
	for _, repo := range []string{"/r1", "/shared", "/off"} {
		a.memFile(repo, "k.md", memDoc("k", "project", "K", "Body"))
	}
	a.dailyChecks()
	assert.Empty(t, a.factKeys())
	a.importNow()
	assert.Equal(t, []string{"repo:/r1 k", "repo:/shared k"}, a.factKeys())
	a.switchTo(enginePlugin)
	for _, repo := range []string{"/shared", "/off"} {
		a.memFile(repo, "late.md", memDoc("late", "project", "Late", "Body"))
	}
	a.dailyChecks()
	assert.Equal(t, []string{"repo:/r1 k", "repo:/shared k", "repo:/shared late"}, a.factKeys())
}

func TestSwitchBackWritesOnlyTheReposOfItsWorkspace(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	broken, gone := filepath.Join(home, "broken"), filepath.Join(home, "gone")
	require.NoError(t, os.MkdirAll(filepath.Join(broken, ".git"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(broken, "sub"), 0o700))
	a := newTestApp(t)
	a.repoOf = func(_ context.Context, path string) (string, error) {
		switch path {
		case filepath.Join(broken, "sub"):
			return "", errHost
		case gone:
			return "", nil
		}
		return path, nil
	}
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Demo", "/r1", "/shared"), workspaceOf(otherWS, "Other", "/shared", "/other", filepath.Join(broken, "sub"), gone))
	start := time.Now()
	a.at(start)
	a.switchTo(enginePlugin)
	a.at(start.Add(time.Hour))
	a.write("", writeArgsFor("early", "repo:/other", "Early"))
	a.at(start.Add(2 * time.Hour))
	other := a.switchIn(otherWS, enginePlugin)
	a.at(start.Add(3 * time.Hour))
	for _, repo := range []string{"/r1", "/shared", "/other", broken, gone, "/nobody"} {
		a.write("", writeArgsFor("fact", "repo:"+repo, "Fact"))
	}

	a.at(start.Add(4 * time.Hour))
	out := a.switchTo(engineFiles)

	assert.Equal(t, 3, out.Exported)
	assert.ElementsMatch(t, []factRef{{"repo:/other", "early"}, {"repo:/other", "fact"}, {"repo:" + broken, "fact"}, {"repo:" + gone, "fact"}}, out.NotExported)
	for _, repo := range []string{"/r1", "/shared", "/nobody"} {
		assert.Contains(t, a.readMem(repo, "fact.md"), "body of fact")
	}
	for _, repo := range []string{"/other", broken, gone} {
		assert.NoDirExists(t, a.memoryDir(repo))
	}
	assert.Equal(t, other.Workspaces[0].Since, a.engines()[otherWS].Since)
	assert.True(t, a.on(otherWS))

	back := a.switchIn(otherWS, engineFiles)
	assert.Equal(t, []factRef{{"repo:/r1", "fact"}}, back.NotExported)
	assert.NoFileExists(t, filepath.Join(a.memoryDir("/other"), "early.md"))
	assert.FileExists(t, filepath.Join(a.memoryDir(broken), "fact.md"))
}

func TestSwitchBackKeepsAFileNewerThanTheFact(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	ten := time.Now().Add(-4 * time.Hour)
	a.at(ten.Add(-time.Hour))
	a.switchTo(enginePlugin)
	a.at(ten)
	for _, scope := range []string{"repo:/r1", "repo:/nobody"} {
		a.write("", writeArgsFor("k", scope, "K"))
	}
	for _, repo := range []string{"/r1", "/nobody"} {
		path := a.memFile(repo, "k.md", memDoc("k", "project", "K", "edited at eleven"))
		eleven := ten.Add(time.Hour)
		require.NoError(t, os.Chtimes(path, eleven, eleven))
	}
	a.at(ten.Add(2 * time.Hour))

	a.switchTo(engineFiles)

	for _, repo := range []string{"/r1", "/nobody"} {
		assert.Contains(t, a.readMem(repo, "k.md"), "edited at eleven")
		f, _, err := a.store.ByKey(t.Context(), "repo:"+repo, "k")
		require.NoError(t, err)
		assert.Equal(t, "edited at eleven", f.Body)
		assert.Equal(t, "body of k", f.Prev)
	}
}

func TestNewestFileOfAUserFactWinsInAnyRepoOrder(t *testing.T) {
	for _, newest := range []string{"/r1", "/r2"} {
		a := newTestApp(t)
		a.workspaceWith("/r1", "/r2")
		for _, repo := range []string{"/r1", "/r2"} {
			path := a.memFile(repo, "me.md", memDoc("me", "user", "Me", "text of "+repo))
			at := time.Now().Add(-2 * time.Hour)
			if repo == newest {
				at = at.Add(time.Hour)
			}
			require.NoError(t, os.Chtimes(path, at, at))
		}
		a.importNow()
		f, _, err := a.store.ByKey(t.Context(), scopeUser, "me")
		require.NoError(t, err)
		assert.Equal(t, "text of "+newest, f.Body)
	}
}

func TestFailedImportSwitchesNothing(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	dir := a.memoryDir("/r1")
	require.NoError(t, os.MkdirAll(filepath.Dir(dir), 0o700))
	require.NoError(t, os.WriteFile(dir, []byte("a file, not a folder"), 0o600))

	err := a.run(cmdid.MemoryEngine, "", map[string]any{"engine": "plugin", "in": testWS}, nil)

	require.ErrorContains(t, err, dir)
	assert.False(t, a.on(testWS))
	assert.Empty(t, a.h.stored(engineKey))
}

func TestTidyOpensASharedRepoInTheWorkspaceThatIsOn(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(otherWS, "Other", "/shared", "/off"), workspaceOf(testWS, "Demo", "/shared"))
	a.at(tidyStart.Add(-40 * 24 * time.Hour))
	a.switchTo(enginePlugin)
	a.write("", writeArgsFor("old", "repo:/shared", "Old fact"))
	a.write("", writeArgsFor("old", "repo:/off", "Old fact"))
	var started []string
	a.h.setHandle(func(id, ws string, args any) (any, error) {
		if id == cmdid.AgentsNew {
			started = append(started, ws+" "+args.(map[string]any)["worktree"].(string))
			return map[string]string{"session": "agt_0123456789abcdef"}, nil
		}
		return nil, nil
	})
	a.at(tidyStart)
	a.dailyTidy(t.Context())
	assert.Equal(t, []string{testWS + " /shared"}, started)
}

func (ta *testApp) transcript(repo, name string, at time.Time) {
	ta.t.Helper()
	dir := filepath.Dir(ta.memoryDir(repo))
	require.NoError(ta.t, os.MkdirAll(dir, 0o700))
	path := filepath.Join(dir, name+".jsonl")
	require.NoError(ta.t, os.WriteFile(path, []byte("{}\n"), 0o600))
	require.NoError(ta.t, os.Chtimes(path, at, at))
}

func TestBaselineIsTakenAtTheSwitchOfEachWorkspace(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Demo", "/r1", "/shared"), workspaceOf(otherWS, "Other", "/shared", "/r2"))
	start := time.Now()
	a.at(start)
	for _, repo := range []string{"/r1", "/shared", "/r2"} {
		a.transcript(repo, "before", start.Add(-time.Hour))
	}
	a.importNow()
	a.dailyChecks()
	assert.Empty(t, a.baselineRepos())

	a.switchTo(enginePlugin)
	a.waitBaseline("/r1", "/shared")
	a.transcript("/shared", "after", start.Add(time.Hour))
	a.at(start.Add(2 * time.Hour))
	a.switchIn(otherWS, enginePlugin)
	a.waitBaseline("/r2")
	assert.Equal(t, 1, a.baselineRepos()["/shared"].Sessions)
}

func TestBaselineIsTriedAgainForADayAndCountsNoLaterSession(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	start := time.Now()
	a.at(start)
	a.transcript("/r1", "before", start.Add(-time.Hour))
	a.transcript("/r1", "after", start.Add(time.Hour))
	a.switchTo(enginePlugin)
	a.waitBaseline("/r1")
	forget := func() {
		require.NoError(t, a.h.StorageSet(t.Context(), baselineKey, baseline{}))
	}
	forget()
	a = a.restart()
	a.at(start.Add(23 * time.Hour))
	a.dailyChecks()
	a.waitBaseline("/r1")
	assert.Equal(t, 1, a.baselineRepos()["/r1"].Sessions)

	forget()
	a.at(start.Add(25 * time.Hour))
	a.dailyChecks()
	assert.Empty(t, a.baselineRepos())
}

func TestEnginesSurviveRestart(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Demo"), workspaceOf(otherWS, "Other"), workspaceOf(thirdWS, "Third"))
	a.switchTo(enginePlugin)
	a.switchIn(otherWS, enginePlugin)
	a.switchIn(otherWS, engineFiles)
	want := a.engines()

	b := a.restart()
	assert.Equal(t, want, b.engines())
	assert.Equal(t, []bool{true, false, false}, []bool{b.on(testWS), b.on(otherWS), b.on(thirdWS)})
	assert.NotZero(t, want[otherWS].Until)
}

func TestOldEngineRecordIsConvertedOnceTheWorkspacesAreKnown(t *testing.T) {
	h := newFakeHost()
	old := map[string]any{"engine": "plugin", "since": 1700000000}
	require.NoError(t, h.StorageSet(t.Context(), engineKey, old))
	stored := h.stored(engineKey)
	h.setWorkspaces(errHost, workspaceOf(testWS, "Demo"), workspaceOf(otherWS, "Other"))
	a := startTestApp(t, h, filepath.Join(t.TempDir(), "memory.db"))

	require.ErrorIs(t, a.run(cmdid.MemoryEngine, "", map[string]any{}, nil), errUnconverted)
	require.ErrorIs(t, a.run(cmdid.MemoryEngine, "", map[string]any{"engine": "files", "in": testWS}, nil), errUnconverted)
	assert.True(t, a.on(testWS))
	testutil.Never(t, func() bool { return len(h.engineEvents()) > 0 }, 300*time.Millisecond)
	assert.Equal(t, stored, h.stored(engineKey))

	h.setWorkspaces(nil, workspaceOf(testWS, "Demo"), workspaceOf(otherWS, "Other"))
	require.NoError(t, a.run(cmdid.MemoryEngine, "", map[string]any{}, nil))
	b := a.restart()
	b.h.setWorkspaces(nil, workspaceOf(testWS, "Demo"), workspaceOf(otherWS, "Other"), workspaceOf(thirdWS, "New"))
	assert.Equal(t, []bool{true, true, false}, []bool{b.on(testWS), b.on(otherWS), b.on(thirdWS)})
	assert.EqualValues(t, 1700000000, b.engines()[otherWS].Since)
}

func TestOldFilesRecordIsOffEverywhereAndKeepsItsPeriod(t *testing.T) {
	h := newFakeHost()
	require.NoError(t, h.StorageSet(t.Context(), engineKey, map[string]any{"engine": "files", "since": 1700000000, "until": 1700000100}))
	a := startTestApp(t, h, filepath.Join(t.TempDir(), "memory.db"))
	assert.False(t, a.on(testWS))
	assert.Equal(t, engineState{Engine: engineFiles, Since: 1700000000, Until: 1700000100}, a.engines()[testWS])
}

func TestDeletedWorkspaceCanOnlyGoToFiles(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Demo", "/r1"), workspaceOf(otherWS, "Other", "/r2"))
	a.switchIn(otherWS, enginePlugin)
	a.write("", writeArgsFor("k", "repo:/r2", "K"))
	a.workspaceWith("/r1")

	var out engineOut
	require.NoError(t, a.run(cmdid.MemoryEngine, "", map[string]any{}, &out))
	require.Len(t, out.Workspaces, 2)
	assert.True(t, out.Workspaces[1].Gone)
	require.Error(t, a.run(cmdid.MemoryEngine, "", map[string]any{"engine": "plugin", "in": otherWS}, nil))
	assert.True(t, a.on(otherWS))

	a.switchIn(otherWS, engineFiles)
	assert.Contains(t, a.readMem("/r2", "k.md"), "body of k")
	assert.NotContains(t, a.engines(), otherWS)
}

func TestLastPublishedStateIsTheLastSwitch(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorkspaces(nil, workspaceOf(testWS, "Demo"), workspaceOf(otherWS, "Other"))
	a.switchTo(enginePlugin)
	a.switchIn(otherWS, enginePlugin)
	a.switchTo(engineFiles)
	a.write("", writeArgsFor("doc-rule", "path:/r1:docs/*.md", "Docs rule"))
	testutil.Eventually(t, func() bool {
		events := a.h.engineEvents()
		if len(events) == 0 {
			return false
		}
		last := events[len(events)-1]
		on := map[string]string{}
		for _, r := range last.Workspaces {
			on[r.ID] = r.Engine
		}
		return on[testWS] == engineFiles && on[otherWS] == enginePlugin && slices.Equal(last.PathRepos, []string{"/r1"})
	}, 5*time.Second)
}

func TestOldJournalGetsTheWorkspaceColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	require.NoError(t, err)
	_, err = db.Exec(strings.Replace(schemaSQL, "	note TEXT NOT NULL DEFAULT '',\n	workspace TEXT NOT NULL DEFAULT ''\n", "	note TEXT NOT NULL DEFAULT ''\n", 1))
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO journal(at, session, kind) VALUES (1000, 'agt_1', 'read')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	st := openTestStore(t, path)
	require.NoError(t, st.Journal(t.Context(), Entry{Workspace: testWS, Kind: "write"}))
	old, err := st.Entries(t.Context(), "", time.UnixMilli(0), time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, old, 1)
	assert.Equal(t, "agt_1", old[0].Session)
}

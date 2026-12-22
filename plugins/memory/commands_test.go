package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/gitrepo"
)

func TestWriteThenSearchFindsFact(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.h.setWorktree("agt_1", "/repo")
	a.write("agt_1", writeArgsFor("land-gate", "", "Land gate starts from git_land"))

	hits := a.search("agt_1", "land gate")
	require.Len(t, hits, 1)
	assert.Equal(t, "repo:/repo", hits[0].Scope)
}

func TestWriteRefusesOtherRepoScope(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.h.setWorktree("agt_1", "/repo")
	err := a.run(cmdid.MemoryWrite, "agt_1", writeArgsFor("k", "repo:/other", "Other"), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "you can write facts only in user, your repo or its paths; Factory notes go through factory_memory_note")
}

func TestWriteFindsDuplicateBeforeNewKey(t *testing.T) {
	a := newTestApp(t)
	first := a.write("", writeArgsFor("gate-review-findings", "user", "Gate review recurring findings"))

	out := a.write("", writeArgsFor("gate-findings", "user", "Recurring gate review findings"))
	require.Len(t, out.DuplicateOf, 1)
	assert.Equal(t, first.Fact.ID, out.DuplicateOf[0].ID)
	_, ok, err := a.store.ByKey(t.Context(), "user", "gate-findings")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestWriteWithReplaceFalseForcesNewFact(t *testing.T) {
	a := newTestApp(t)
	a.write("", writeArgsFor("gate-review-findings", "user", "Gate review recurring findings"))
	args := writeArgsFor("gate-findings", "user", "Recurring gate review findings")
	args["replace"] = false

	out := a.write("", args)
	assert.True(t, out.Created)
}

func TestTwoFactsOnOneSubsystemAreNotDuplicates(t *testing.T) {
	a := newTestApp(t)
	a.write("", writeArgsFor("agents-restart", "user", "Agents plugin restart rules"))

	out := a.write("", writeArgsFor("agents-hooks", "user", "Agents plugin permission hooks"))
	assert.True(t, out.Created)
}

func TestWriteChecksArgsBeforeWrite(t *testing.T) {
	a := newTestApp(t)
	args := writeArgsFor("k", "user", "Title")
	delete(args, "description")
	require.Error(t, a.run(cmdid.MemoryWrite, "", args, nil))
	all, err := a.store.List(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, all)
}

func TestGetCountsRead(t *testing.T) {
	a := newTestApp(t)
	w := a.write("", writeArgsFor("k", "user", "Title"))

	var got Fact
	require.NoError(t, a.run(cmdid.MemoryGet, "", map[string]any{"id": w.Fact.ID}, &got))
	assert.Equal(t, 1, got.ReadCount)
	entries, err := a.store.Entries(t.Context(), testWS, w.Fact.Created, a.now().Add(1e9))
	require.NoError(t, err)
	assert.Equal(t, "read", entries[len(entries)-1].Kind)
}

func TestSearchQueryWithFTSSyntaxIsPlainWords(t *testing.T) {
	a := newTestApp(t)
	a.write("", writeArgsFor("k", "user", "Foo bar"))
	for _, q := range []string{`foo" OR *`, `NEAR(foo bar)`, `-foo:bar`, `"`, `title:foo`} {
		var out searchOut
		assert.NoError(t, a.run(cmdid.MemorySearch, "", map[string]any{"query": q}, &out), q)
	}
}

func TestWorktreeSessionSeesRepoFacts(t *testing.T) {
	a := newTestApp(t)
	a.repoOf = gitrepo.Primary
	a.enginePlugin()
	repo := newRepo(t)
	tree := filepath.Join(repo, ".worktrees", "x")
	git(t, repo, "worktree", "add", "-q", "-b", "x", tree)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(repo, link))
	a.h.setWorktree("agt_root", link+"/")
	a.h.setWorktree("agt_tree", tree)
	a.write("agt_root", writeArgsFor("k", "", "Worktree fact"))

	assert.Equal(t, []string{"k"}, keys(a.search("agt_tree", "worktree")))
}

func TestForgetIsTombstone(t *testing.T) {
	a := newTestApp(t)
	w := a.write("", writeArgsFor("k", "user", "Title"))
	require.NoError(t, a.run(cmdid.MemoryForget, "", map[string]any{"id": w.Fact.ID, "reason": "wrong"}, nil))

	assert.Empty(t, a.search("", "title"))
	f, ok, err := a.store.Get(t.Context(), w.Fact.ID)
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, f.Deleted)
}

func TestAgentCannotReadOtherRepoFact(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.h.setWorktree("agt_1", "/repo")
	other := a.write("", writeArgsFor("secret", "repo:/other", "Other repo fact"))

	err := a.run(cmdid.MemoryGet, "agt_1", map[string]any{"id": other.Fact.ID}, nil)
	require.ErrorIs(t, err, errNotFound)
	assert.Empty(t, a.search("agt_1", "other repo fact"))
	require.Error(t, a.run(cmdid.MemorySearch, "agt_1", map[string]any{"query": "other", "scope": "repo:/other"}, nil))
}

func TestForgetRefusesOtherRepoFact(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.h.setWorktree("agt_1", "/repo")
	other := a.write("", writeArgsFor("secret", "repo:/other", "Other repo fact"))

	err := a.run(cmdid.MemoryForget, "agt_1", map[string]any{"id": other.Fact.ID, "reason": "x"}, nil)
	require.ErrorIs(t, err, errNotFound)
}

func TestIdenticalUpsertKeepsUpdated(t *testing.T) {
	st := newTestStore(t)
	first, _, err := st.Upsert(t.Context(), fact("user", "k", "Title", "body"))
	require.NoError(t, err)
	st.now = func() time.Time { return first.Updated.Add(time.Hour) }

	again, _, err := st.Upsert(t.Context(), fact("user", "k", "Title", "body"))
	require.NoError(t, err)
	assert.Equal(t, first.Updated, again.Updated)
	assert.Empty(t, again.Prev)
}

func TestColonRepoCannotReadNeighbourPathFacts(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.h.setWorktree("agt_1", "/a")
	require.Error(t, a.run(cmdid.MemoryWrite, "", writeArgsFor("k", "path:/a:b:docs/*", "Neighbour"), nil))
	_, _, err := a.store.Upsert(t.Context(), fact("path:/a:b:docs/*", "k", "Neighbour path fact", "x"))
	require.NoError(t, err)

	assert.Empty(t, a.search("agt_1", "neighbour"))
}

func TestAgentToolsRefuseWhileEngineFiles(t *testing.T) {
	a := newTestApp(t)
	a.h.setWorktree("agt_1", "/repo")
	w := a.write("", writeArgsFor("k", "user", "Title"))
	for id, args := range map[string]map[string]any{
		cmdid.MemorySearch:         {"query": "title"},
		cmdid.MemoryGet:            {"id": w.Fact.ID},
		cmdid.MemoryWrite:          writeArgsFor("k2", "user", "Other"),
		cmdid.MemoryForget:         {"id": w.Fact.ID, "reason": "x"},
		cmdid.MemoryExport:         {},
		cmdid.MemoryTidyCandidates: {},
	} {
		assert.ErrorIs(t, a.run(id, "agt_1", args, nil), errEngineFiles, id)
	}
	assert.Len(t, a.search("", "title"), 1)
}

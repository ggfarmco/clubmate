package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImportReadsFrontmatterAndPinsAlwaysList(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	a.memFile("/r1", "ask-only.md", memDoc("ask-only-before-main", "feedback", "Ask only before main", "# Ask only before main\n\nWhy: user said so."))
	a.memFile("/r1", "other.md", memDoc("other", "reference", "Other fact", "Body"))
	a.memFile("/r1", memoryIndex, "Topic hubs:\n- [Other](other.md) — x\n\nAlways:\n- [Ask only](ask-only.md) — y · [Z](z.md)\n")

	out := a.importNow()
	assert.Equal(t, 2, out.Imported)
	f, ok, err := a.store.ByKey(t.Context(), "repo:/r1", "ask-only-before-main")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "feedback", f.Type)
	assert.Equal(t, "Ask only before main", f.Title)
	assert.True(t, f.Pinned)
	other, _, err := a.store.ByKey(t.Context(), "repo:/r1", "other")
	require.NoError(t, err)
	assert.False(t, other.Pinned)
}

func TestImportIsIdempotentAndKeepsNewerDBText(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	path := a.memFile("/r1", "k.md", memDoc("k", "project", "Desc", "file text"))
	past := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, past, past))
	a.importNow()
	_, _, err := a.store.Upsert(t.Context(), Fact{Scope: "repo:/r1", Key: "k", Type: "project", Title: "k", Description: "Desc", Body: "db text"})
	require.NoError(t, err)

	out := a.importNow()
	assert.Zero(t, out.Imported)
	f, _, err := a.store.ByKey(t.Context(), "repo:/r1", "k")
	require.NoError(t, err)
	assert.Equal(t, "db text", f.Body)
	all, err := a.store.List(t.Context(), nil)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestImportSkipsBrokenFilesAndKeepsTheRest(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	a.memFile("/r1", "plain.md", "# Plain note\n\nNo frontmatter here.\n")
	a.memFile("/r1", "open.md", "---\nname: open\ndescription: never closed\n")
	a.memFile("/r1", "bin.md", "---\nname: bin\n---\n\xff\xfe\n")
	a.memFile("/r1", "good.md", memDoc("good", "project", "Good", "Body"))

	out := a.importNow()
	assert.Equal(t, 2, out.Imported)
	assert.Len(t, out.Skipped, 2)
	plain, ok, err := a.store.ByKey(t.Context(), "repo:/r1", "plain")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "Plain note", plain.Title)
}

func TestImportKeepsTombstone(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	path := a.memFile("/r1", "k.md", memDoc("k", "project", "Desc", "Body"))
	a.importNow()
	f, _, err := a.store.ByKey(t.Context(), "repo:/r1", "k")
	require.NoError(t, err)
	require.NoError(t, a.store.Tombstone(t.Context(), f.ID, "merged"))
	future := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(path, future, future))

	a.importNow()
	got, _, err := a.store.ByKey(t.Context(), "repo:/r1", "k")
	require.NoError(t, err)
	assert.True(t, got.Deleted)
}

func TestUserTypeGoesToUserScopeOnly(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1", "/r2")
	for _, r := range []string{"/r1", "/r2"} {
		a.memFile(r, "rule.md", memDoc("rule", "feedback", "Rule", "Body"))
		a.memFile(r, "me.md", memDoc("me", "user", "Who I am", "Body"))
	}

	a.importNow()
	scopes := map[string]int{}
	all, err := a.store.List(t.Context(), nil)
	require.NoError(t, err)
	for _, f := range all {
		scopes[f.Scope+" "+f.Key]++
	}
	assert.Equal(t, map[string]int{"repo:/r1 rule": 1, "repo:/r2 rule": 1, "user me": 1}, scopes)
}

func TestBaselineCountsReadsAndWrites(t *testing.T) {
	project := filepath.Join(t.TempDir(), "-r1")
	tree := project + "--worktrees-x"
	require.NoError(t, os.MkdirAll(tree, 0o700))
	mem := filepath.Join(project, "memory") + "/"
	require.NoError(t, os.MkdirAll(mem, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(mem, memoryIndex), []byte("12345"), 0o600))
	calls := 0
	line := func(name, field, value string) string {
		calls++
		return `{"message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_` + strconv.Itoa(calls) + `","name":"` + name + `","input":{"` + field + `":"` + value + `"}}]}}` + "\n"
	}
	read := line("Read", "file_path", mem+"x.md")
	require.NoError(t, os.WriteFile(filepath.Join(project, "a.jsonl"), []byte(read+read+line("Read", "file_path", "/elsewhere/memory/y.md")), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(project, "b.jsonl"), []byte(line("Write", "file_path", mem+"z.md")), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(tree, "c.jsonl"), []byte(line("Read", "file_path", mem+"x.md")), 0o600))

	u, err := countUsage(t.Context(), project, time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, usage{Sessions: 3, ReadSessions: 2, Reads: 2, Writes: 1, MemoryBytes: 5}, u)
}

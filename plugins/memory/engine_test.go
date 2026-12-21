package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
)

func TestEngineRefusesAgentCaller(t *testing.T) {
	a := newTestApp(t)
	err := a.run(cmdid.MemoryEngine, "agt_1", map[string]any{"engine": "plugin"}, nil)
	require.ErrorIs(t, err, errUserOnly)
	require.ErrorIs(t, a.runVia(cmdid.MemoryEngine, "factory", map[string]any{"engine": "plugin"}, nil), errUserOnly)
	assert.Equal(t, engineFiles, a.engine().Engine)
}

func TestSwitchToFilesExportsNewFacts(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1", "/no-memory")
	a.memFile("/r1", memoryIndex, "Always:\n- [Old](old.md) — old\n")
	require.NoError(t, a.run(cmdid.MemoryEngine, "", map[string]any{"engine": "plugin"}, nil))
	a.write("", writeArgsFor("new-fact", "repo:/r1", "New fact"))
	a.write("", writeArgsFor("user-fact", "user", "User fact"))
	a.write("", writeArgsFor("doc-rule", "path:/r1:docs/*.md", "Docs rule"))

	var out engineOut
	require.NoError(t, a.run(cmdid.MemoryEngine, "", map[string]any{"engine": "files"}, &out))
	assert.Equal(t, engineFiles, out.Engine)
	raw, err := os.ReadFile(filepath.Join(a.memoryDir("/r1"), "new-fact.md"))
	require.NoError(t, err)
	m, err := parseMemFile("new-fact", string(raw))
	require.NoError(t, err)
	assert.Equal(t, memFile{Key: "new-fact", Type: "project", Title: "New fact", Named: "new-fact", Description: "New fact", Body: "# New fact\n\nbody of new-fact"}, m)
	index, err := os.ReadFile(filepath.Join(a.memoryDir("/r1"), memoryIndex))
	require.NoError(t, err)
	assert.Contains(t, string(index), "- [New fact](new-fact.md) — New fact\n")
	assert.Contains(t, string(index), "Files docs/*.md: Docs rule")
	assert.FileExists(t, filepath.Join(a.memoryDir("/r1"), "user-fact.md"))
	assert.NoDirExists(t, a.memoryDir("/no-memory"))

	before, err := a.store.List(t.Context(), nil)
	require.NoError(t, err)
	a.importNow()
	doc, ok, err := a.store.ByKey(t.Context(), "path:/r1:docs/*.md", "doc-rule")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "Docs rule", doc.Description)
	after, err := a.store.List(t.Context(), nil)
	require.NoError(t, err)
	assert.Len(t, after, len(before))
}

func (ta *testApp) switchTo(engine string) {
	ta.t.Helper()
	require.NoError(ta.t, ta.run(cmdid.MemoryEngine, "", map[string]any{"engine": engine}, nil))
}

func (ta *testApp) readMem(repo, name string) string {
	ta.t.Helper()
	raw, err := os.ReadFile(filepath.Join(ta.memoryDir(repo), name))
	require.NoError(ta.t, err)
	return string(raw)
}

func TestQuotesAndBackslashesSurviveExportAndImport(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	desc := `User says "ship it": it's in path C:\new\`
	args := writeArgsFor("k", "repo:/r1", "Ship")
	args["description"] = desc
	for i := range 3 {
		a.switchTo(enginePlugin)
		args["body"] = strings.Repeat("x", i+1)
		a.write("", args)
		a.switchTo(engineFiles)
		a.importNow()
		f, ok, err := a.store.ByKey(t.Context(), "repo:/r1", "k")
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, desc, f.Description)
	}
}

func TestImportReadsQuotedValues(t *testing.T) {
	for in, want := range map[string]string{
		`"Say \"hi\" first"`:  `Say "hi" first`,
		`"a \\ b \u2014 c"`:   `a \ b — c`,
		`"glob \d+ \"x\" \\"`: `glob \d+ "x" \`,
		`'it''s "so"'`:        `it's "so"`,
		`plain \"text\"`:      `plain \"text\"`,
	} {
		m, err := parseMemFile("k", memDoc("k", "project", in, "# T"))
		require.NoError(t, err)
		assert.Equal(t, want, m.Description, in)
	}
}

func TestSwitchToFilesUpdatesTheFileThatHoldsTheFact(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	a.memFile("/r1", memoryIndex, "Always:\n- [My rule](feedback_rule.md) — old hook\n- [A](taken.md) · [B](same.md)\n")
	a.memFile("/r1", "feedback_rule.md", memDoc("my-rule", "feedback", "old text", "# My rule\n\nold body"))
	other := memDoc("other", "project", "Other", "# Other")
	a.memFile("/r1", "taken.md", other)
	same := "---\nname: same\ndescription: Same\nextra: keep\n---\n" + "Same text"
	a.memFile("/r1", "same.md", same)
	a.switchTo(enginePlugin)
	a.importNow()
	rule := writeArgsFor("my-rule", "repo:/r1", "My rule")
	rule["type"], rule["description"] = "feedback", "new text"
	a.write("", rule)
	a.write("", writeArgsFor("taken", "repo:/r1", "New fact with a used file name"))
	a.write("", writeArgsFor("memory", "repo:/r1", "Fact named like the index"))
	agentRule := writeArgsFor("local", "repo:/r1", "Local habit")
	agentRule["type"] = "user"
	a.write("", agentRule)

	a.switchTo(engineFiles)

	assert.Contains(t, a.readMem("/r1", "feedback_rule.md"), "description: new text")
	assert.NoFileExists(t, filepath.Join(a.memoryDir("/r1"), "my-rule.md"))
	assert.Equal(t, other, a.readMem("/r1", "taken.md"))
	assert.Contains(t, a.readMem("/r1", "taken-2.md"), "name: taken\n")
	assert.Equal(t, same, a.readMem("/r1", "same.md"))
	index := a.readMem("/r1", memoryIndex)
	assert.True(t, strings.HasPrefix(index, "Always:\n- [My rule](feedback_rule.md) — new text\n- [A](taken.md) · [B](same.md)\n"), index)
	assert.Contains(t, index, "](memory-2.md)")

	before, err := a.store.List(t.Context(), nil)
	require.NoError(t, err)
	a.importNow()
	after, err := a.store.List(t.Context(), nil)
	require.NoError(t, err)
	assert.Len(t, after, len(before))
}

func TestLongBodyIsWholeOrItsFileIsLeftAlone(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	fits := strings.Repeat("y", 30<<10) + " TAIL"
	a.memFile("/r1", "fits.md", memDoc("fits", "project", "Fits", fits))
	long := memDoc("long", "project", "Long", strings.Repeat("z", maxBody)+" TAIL")
	path := a.memFile("/r1", "long.md", long)
	a.switchTo(enginePlugin)

	out := a.importNow()
	assert.Equal(t, 1, out.Imported)
	require.Len(t, out.Skipped, 1)
	assert.Equal(t, path, out.Skipped[0].File)
	assert.Contains(t, out.Skipped[0].Reason, "larger than")

	fact, ok, err := a.store.ByKey(t.Context(), "repo:/r1", "fits")
	require.NoError(t, err)
	require.True(t, ok)
	args := writeArgsFor("fits", "repo:/r1", "New description")
	args["body"] = fact.Body
	a.write("", args)
	a.write("", writeArgsFor("long", "repo:/r1", "New fact with the key of the long file"))
	a.switchTo(engineFiles)

	assert.Contains(t, a.readMem("/r1", "fits.md"), "description: New description")
	assert.Contains(t, a.readMem("/r1", "fits.md"), " TAIL")
	assert.Equal(t, long, a.readMem("/r1", "long.md"))
	assert.Contains(t, a.readMem("/r1", "long-2.md"), "New fact")
}

func TestSwitchToFilesChangesOnlyTheChangedPartOfAFile(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1")
	desc := strings.Repeat("d", 350)
	doc := "---\nname: Refunds are manual, not auto\ndescription: " + desc + "\nmetadata:\n  node_type: memory\n  type: project\n  originSessionId: s-1\nextra: kept\n---\n\n%s\n"
	a.memFile("/r1", "refunds.md", fmt.Sprintf(doc, "old body"))
	a.memFile("/r1", "wordy.md", memDoc("wordy", "project", strings.Repeat("w", maxDesc+1), "# Wordy"))
	a.switchTo(enginePlugin)
	out := a.importNow()
	require.Len(t, out.Skipped, 1)
	assert.Contains(t, out.Skipped[0].Reason, "description is longer")
	f, ok, err := a.store.ByKey(t.Context(), "repo:/r1", "refunds-are-manual-not-auto")
	require.NoError(t, err)
	require.True(t, ok)
	args := writeArgsFor(f.Key, f.Scope, f.Title)
	args["description"], args["body"] = f.Description, "new body"
	a.write("", args)

	a.switchTo(engineFiles)

	assert.Equal(t, fmt.Sprintf(doc, "new body"), a.readMem("/r1", "refunds.md"))
}

func TestEngineSurvivesRestart(t *testing.T) {
	a := newTestApp(t)
	var on engineOut
	require.NoError(t, a.run(cmdid.MemoryEngine, "", map[string]any{"engine": "plugin"}, &on))

	b := a.restart()
	var got engineOut
	require.NoError(t, b.run(cmdid.MemoryEngine, "", map[string]any{}, &got))
	assert.Equal(t, enginePlugin, got.Engine)
	assert.Equal(t, on.Since, got.Since)
}

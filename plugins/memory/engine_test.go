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

func (ta *testApp) switchTo(engine string) engineOut {
	ta.t.Helper()
	return ta.switchIn(testWS, engine)
}

func (ta *testApp) switchIn(in, engine string) engineOut {
	ta.t.Helper()
	var out engineOut
	require.NoError(ta.t, ta.run(cmdid.MemoryEngine, "", map[string]any{"engine": engine, "in": in}, &out))
	return out
}

func (ta *testApp) readMem(repo, name string) string {
	ta.t.Helper()
	raw, err := os.ReadFile(filepath.Join(ta.memoryDir(repo), name))
	require.NoError(ta.t, err)
	return string(raw)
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

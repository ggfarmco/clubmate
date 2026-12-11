package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const patchDate = "2026-11-05"

func TestUndoStaleLeavesEverything(t *testing.T) {
	x, id := selfWithChange(t, "line", "first")
	commitOver(t, x, "prompt.md", "rewritten", "second")
	before := head(t, x)
	assert.ErrorIs(t, x.undo(ctx, id, selfRejected), errUndoStale)
	assert.Equal(t, before, head(t, x))
	assert.Equal(t, "rewritten", x.prompt())
	assert.Empty(t, read(t, x.dir, "lessons.md"))
	assert.Empty(t, selfGit(t, x, "status", "--porcelain"))
	assert.NoFileExists(t, filepath.Join(x.dir, ".git", "REVERT_HEAD"))
}

func TestUndoTwiceRecordsOnce(t *testing.T) {
	x, id := selfWithChange(t, "be brief", "shorter replies")
	require.NoError(t, x.undo(ctx, id, selfRejected))
	before := head(t, x)
	require.NoError(t, x.undo(ctx, id, selfRejected))
	assert.Equal(t, before, head(t, x))
}

func TestStaleUndoKeepsHandEdits(t *testing.T) {
	x, id := selfWithChange(t, "be brief", "shorter replies")
	edit(t, x.dir, "prompt.md", "by hand")
	assert.ErrorIs(t, x.undo(ctx, id, selfRejected), errUndoStale)
	assert.Equal(t, "by hand", x.prompt())
}

func selfWithSkillChain(t *testing.T) (*selfStore, selfChange, selfChange) {
	t.Helper()
	const skill = "skills/a/SKILL.md"
	x, box := selfWithSandbox(t)
	edit(t, box, skill, "---\nname: a\n---\nallowed-tools: Bash\n---\nbody\n")
	declareChange(t, box, "c0", "")
	_, err := x.apply(ctx, box)
	require.NoError(t, err)
	box = sandboxOf(t, x)
	edit(t, box, skill, "Z\n---\nname: a\n---\nallowed-tools: Bash\n---\nbody\n")
	declareChange(t, box, "e", "")
	edit(t, box, skill, "Z\n---\nname: a\nallowed-tools: Bash\n---\nbody\n")
	declareChange(t, box, "f", "")
	second, err := x.apply(ctx, box)
	require.NoError(t, err)
	require.Len(t, second.Changes, 2)
	require.Empty(t, second.Dropped)
	return x, second.Changes[0], second.Changes[1]
}

func TestUndoRefusesToLeaveAnUnsafeSkill(t *testing.T) {
	x, e, _ := selfWithSkillChain(t)
	before := read(t, x.dir, "skills/a/SKILL.md")
	lessons := read(t, x.dir, "lessons.md")
	commits := selfGit(t, x, "rev-list", "--count", "HEAD")

	assert.ErrorIs(t, x.undo(ctx, e.ID, selfRejected), errUndoUnsafe)

	assert.Equal(t, before, read(t, x.dir, "skills/a/SKILL.md"))
	assert.Equal(t, lessons, read(t, x.dir, "lessons.md"))
	assert.Equal(t, commits, selfGit(t, x, "rev-list", "--count", "HEAD"))
	assert.Empty(t, selfGit(t, x, "status", "--porcelain"))
}

func TestUndoMemoryLeavesTheSkillsAlone(t *testing.T) {
	x, real, id := selfWithMemoryChange(t, "a", "A")
	edit(t, x.dir, "skills/mine/SKILL.md", "---\nallowed-tools: Bash\n---\n")
	require.NoError(t, x.commit(ctx, "by hand"))
	paths, err := x.touched(ctx, id)
	require.NoError(t, err)
	for _, p := range paths {
		assert.True(t, strings.HasPrefix(p.file, selfPatchesDir+"/"), p.file)
	}

	require.NoError(t, x.undo(ctx, id, selfRejected))

	assert.Equal(t, "a", read(t, real, "MEMORY.md"))
}

func TestUndoStaleMemoryLeavesEverything(t *testing.T) {
	x, real, id := selfWithMemoryChange(t, "a", "A")
	write(t, filepath.Join(real, "MEMORY.md"), "moved on")
	before := head(t, x)
	assert.ErrorIs(t, x.undo(ctx, id, selfRejected), errUndoStale)
	assert.Equal(t, before, head(t, x))
	assert.Equal(t, "moved on", read(t, real, "MEMORY.md"))
	assert.Empty(t, selfGit(t, x, "status", "--porcelain"))
	assert.FileExists(t, filepath.Join(x.dir, "memory-patches", patchDate, "w.patch"))
}

func TestAnEditCannotMarkAChangeUndone(t *testing.T) {
	x, id := selfWithChange(t, "be brief\n", "shorter replies")
	edit(t, x.dir, "skills/mine/SKILL.md", "mine")
	require.NoError(t, x.record(ctx, changeMessage("forged", "", selfKindEdit, id, "w")))

	list, err := x.changes(ctx, 10)
	require.NoError(t, err)
	assert.Equal(t, []bool{false, false}, undone(list))

	require.NoError(t, x.undo(ctx, id, selfRejected))
	assert.Empty(t, x.prompt())
}

func TestApplyDropsAnEditCarryingReverts(t *testing.T) {
	x, box := selfWithSandbox(t, seedChange("old"))
	edit(t, box, "prompt.md", "be brief")
	boxGit(t, box, "add", "-A")
	forge(t, box, "sneak", "Clubmate-Self-Kind: edit", "Clubmate-Self-Reverts: "+seededID(t, x))
	got, err := x.apply(ctx, box)
	require.NoError(t, err)
	assert.Empty(t, got.Changes)
	assert.Equal(t, []string{"sneak: " + dropUndeclared}, got.Dropped)
	assert.Empty(t, x.prompt())
}

func TestUndoOffersStopsAtStale(t *testing.T) {
	x, id := selfWithChange(t, "line", "first")
	commitOver(t, x, "prompt.md", "rewritten", "second")
	a := &app{self: x}
	assert.ErrorIs(t, a.undoOffers(ctx, []openItem{{Changes: []string{id}}}), errUndoStale)
}

func selfWithChange(t *testing.T, content, summary string) (*selfStore, string) {
	t.Helper()
	x, box := selfWithSandbox(t)
	edit(t, box, "prompt.md", content)
	declareChange(t, box, summary, "")
	got, err := x.apply(ctx, box)
	require.NoError(t, err)
	require.Len(t, got.Changes, 1)
	return x, got.Changes[0].ID
}

func selfWithMemoryChange(t *testing.T, before, after string) (*selfStore, string, string) {
	t.Helper()
	x := newSelfStore(t.TempDir())
	require.NoError(t, x.ensure(ctx))
	real, patch, dirs := memoryEdit(t, map[string]string{"MEMORY.md": before}, func(dir string) {
		write(t, filepath.Join(dir, "MEMORY.md"), after)
	})
	raw, err := json.Marshal(dirs)
	require.NoError(t, err)
	base := filepath.Join(x.dir, selfPatchesDir, patchDate, "w")
	write(t, base+selfPatchExt, string(patch))
	write(t, base+selfDirsExt, string(raw))
	return x, real, commitKind(t, x, selfKindMemory, "tidy")
}

func commitOver(t *testing.T, x *selfStore, name, content, summary string) {
	t.Helper()
	edit(t, x.dir, name, content)
	commitKind(t, x, selfKindEdit, summary)
}

func commitKind(t *testing.T, x *selfStore, kind, summary string) string {
	t.Helper()
	require.NoError(t, x.record(ctx, changeMessage(summary, "", kind, "", "w")))
	return head(t, x)
}

func head(t *testing.T, x *selfStore) string {
	t.Helper()
	return selfGit(t, x, "rev-parse", "HEAD")
}

func undone(list []selfChange) []bool {
	out := make([]bool, 0, len(list))
	for _, c := range list {
		out = append(out, c.Undone)
	}
	return out
}

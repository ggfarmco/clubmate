package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/shortcuttest"
)

func findNode(n sdui.Node, id string) (sdui.Node, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if found, ok := findNode(c, id); ok {
			return found, true
		}
	}
	return sdui.Node{}, false
}

func TestImageOpensOnlyInsideTheRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.png"), nil, 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "b.png")))
	_, err := insideRoot(root, filepath.Join(root, "a.png"))
	assert.NoError(t, err)
	_, err = insideRoot(root, filepath.Join(root, "b.png"))
	assert.ErrorIs(t, err, errNotInRoot)
	_, err = insideRoot("", filepath.Join(root, "a.png"))
	assert.ErrorIs(t, err, errNotInRoot)
}

func TestOwnerHistoryFallsBack(t *testing.T) {
	created := time.Date(2026, 11, 2, 14, 10, 0, 0, time.UTC)
	old := Task{CreatedAt: created, Status: statusInProgress, ClaimedBy: "agt_b", LastClaimedBy: "agt_a"}
	assert.Equal(t, []OwnerMove{{Owner: userOwner, At: created, Why: whyCreated}, {Owner: "agt_a", Why: whyClaimed}, {Owner: "agt_b", Why: whyClaimed}}, ownerHistory(old))
	released := Task{CreatedAt: created, Status: statusTodo, LastClaimedBy: "agt_a"}
	assert.Equal(t, []OwnerMove{{Owner: userOwner, At: created, Why: whyCreated}, {Owner: "agt_a", Why: whyClaimed}, {Owner: userOwner, Why: whyReleased}}, ownerHistory(released))
}

func TestMainDeleteConfirms(t *testing.T) {
	del, ok := findNode(mainView(&Task{ID: 7, Title: "a", Status: statusDone, Priority: priorityNormal}, detail{hasTasks: true}), "delete")
	require.True(t, ok)
	assert.Equal(t, "Delete task #7?", del.Props["confirm"])
	assert.Equal(t, sdui.VariantGhost, del.Props["variant"])
}

func TestMainFormAutosaves(t *testing.T) {
	main := mainView(&Task{ID: 7, Title: "a", Status: statusTodo, Priority: priorityNormal, Note: "half done"}, detail{hasTasks: true})
	form, ok := findNode(main, "edit")
	require.True(t, ok)
	assert.Equal(t, true, form.Props["autosave"])
	assert.Equal(t, "save.7", form.Props["action"])
	header, _ := findNode(form, "heading")
	assert.Equal(t, "#7 · saved", header.Props["meta"])
	note, ok := findNode(form, noteField)
	require.True(t, ok)
	assert.Equal(t, "half done", note.Props["value"])
	var labels []string
	for _, row := range form.Children[1:] {
		if row.Type == "stack" {
			labels = append(labels, row.Children[0].Props["text"].(string))
		}
	}
	assert.Equal(t, []string{"Status", "Priority", "Tags", "Owner", "Note", "Description"}, labels)
	status, _ := findNode(form, "status")
	priority, _ := findNode(form, "priority")
	assert.Equal(t, "s", status.Props["shortcut"])
	assert.Equal(t, "p", priority.Props["shortcut"])
	_, ok = findNode(main, ownersNode)
	assert.False(t, ok, "one move draws no Owners lane")
	errs := mainView(&Task{ID: 7, Title: "a", Status: statusTodo}, detail{hasTasks: true, errs: map[string]string{tagsField: "Bad tag"}})
	header, _ = findNode(errs, "heading")
	assert.Equal(t, "#7 · not saved", header.Props["meta"])
}

func TestViewShortcutsDeclared(t *testing.T) {
	shortcuttest.RequireDeclared(t, mainView(&Task{ID: 1, Title: "a", Status: statusTodo, Priority: priorityNormal}, detail{hasTasks: true}))
}

func TestDropRefsStayInsideTheWorktree(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "design"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "design", "board.png"), nil, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), nil, 0o644))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "link")))

	refs, err := dropRefs(root, []string{filepath.Join(root, "design", "board.png")})
	require.NoError(t, err)
	assert.Equal(t, []string{"design/board.png"}, refs)
	for _, bad := range []string{filepath.Join(outside, "secret"), filepath.Join(root, "link"), filepath.Join(root, "design")} {
		_, err := dropRefs(root, []string{bad})
		assert.ErrorIs(t, err, errNotInRoot, bad)
	}
}

func TestNoteVersionIgnoresARenderBetweenOwnSaves(t *testing.T) {
	b, w := &backlog{}, &workspaceUI{}
	ver := b.noteShown(w, 1, "")
	require.True(t, b.noteToSave(w, 1, ver, "a"))
	require.True(t, b.noteToSave(w, 1, ver, "ab"))
	assert.Equal(t, ver, b.noteShown(w, 1, "a"), "a render that read the store between two own saves")
	assert.Equal(t, ver, b.noteShown(w, 1, "ab"))
	assert.Equal(t, ver+1, b.noteShown(w, 1, "a"), "once a render confirmed the last save, an agent writing an older own text is a change")
}

func TestSidebarStaysUnderNodeLimitAndKeepsSelected(t *testing.T) {
	tasks := make([]Task, 0, 2000)
	for i := range 2000 {
		tasks = append(tasks, Task{ID: i + 1, Title: "Task", Status: []string{statusTodo, statusDone}[i%2], Priority: priorityNormal, ClaimedBy: "agt_a"})
	}
	side := sidebarView(tasks, "2000", nil, map[string]int{statusTodo: 9}, 0, "", "task", false)
	require.NoError(t, isdui.Validate(side))
	tree, ok := findNode(side, "tasks")
	require.True(t, ok)
	items := tree.Props["items"].([]sdui.TreeItem)
	require.Len(t, items, 2)
	assert.Equal(t, "1000", items[0].Detail)
	assert.Equal(t, "1000", items[1].Detail)
	assert.True(t, slices.ContainsFunc(items[1].Children, func(c sdui.TreeItem) bool { return c.ID == "2000" }))
}

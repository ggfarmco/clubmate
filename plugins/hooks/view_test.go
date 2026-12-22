package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/hooks/claudehooks"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitapi"
	"clubmate/plugins/internal/shortcuttest"
)

const projectSettings = `{
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo project", "timeout": 5}]}
    ]
  }
}
`

func (f *fixture) writeProject(text string) string {
	f.t.Helper()
	path := claudehooks.ProjectPath(f.project, claudehooks.SourceProject)
	require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(f.t, os.WriteFile(path, []byte(text), 0o600))
	return path
}

func (f *fixture) render() (sidebar, main sdui.Node) {
	f.t.Helper()
	require.NoError(f.t, f.a.renderWorkspace(f.t.Context(), testWorkspace))
	sidebar, main = f.h.slot(sidebarSlot), f.h.slot(mainSlot)
	require.NoError(f.t, isdui.Validate(sidebar))
	require.NoError(f.t, isdui.Validate(main))
	return sidebar, main
}

func (f *fixture) ui(slot, node, action string, value any) error {
	f.t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(f.t, err)
	_, err = f.a.uiEvent(f.t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWorkspace, Slot: slot, NodeID: node, Action: action, Value: raw})
	return err
}

func (f *fixture) pick(event string) {
	f.t.Helper()
	require.NoError(f.t, f.ui(sidebarSlot, treeID, "select", eventKey(event)))
}

func find(n sdui.Node, match func(sdui.Node) bool) (sdui.Node, bool) {
	if match(n) {
		return n, true
	}
	for _, c := range n.Children {
		if found, ok := find(c, match); ok {
			return found, true
		}
	}
	return sdui.Node{}, false
}

func ofType(typ string) func(sdui.Node) bool {
	return func(n sdui.Node) bool { return n.Type == typ }
}

func withID(id string) func(sdui.Node) bool {
	return func(n sdui.Node) bool { return n.ID == id }
}

func requireNode(t *testing.T, n sdui.Node, match func(sdui.Node) bool) sdui.Node {
	t.Helper()
	found, ok := find(n, match)
	require.True(t, ok)
	return found
}

func shortcuts(n sdui.Node) []string {
	var out []string
	if s, ok := n.Props["shortcut"].(string); ok {
		out = append(out, s)
	}
	for _, c := range n.Children {
		out = append(out, shortcuts(c)...)
	}
	return out
}

func columnIDs(table sdui.Node) []string {
	var ids []string
	for _, c := range table.Props["columns"].([]sdui.Column) {
		ids = append(ids, c.ID)
	}
	return ids
}

func TestSidebarListsAllEventsFaintWhenEmpty(t *testing.T) {
	f := newFixture(t)
	f.writeUser(userSettings)
	sidebar, _ := f.render()

	items := requireNode(t, sidebar, ofType("tree")).Props["items"].([]sdui.TreeItem)
	require.Len(t, items, 2)
	assert.Len(t, items[0].Children, len(claudehooks.Events))
	assert.Len(t, items[1].Children, len(clubEvents))
	byID := map[string]sdui.TreeItem{}
	for _, g := range items {
		for _, c := range g.Children {
			byID[c.ID] = c
		}
	}
	assert.False(t, byID[eventKey("Stop")].Faint)
	assert.Equal(t, "1", byID[eventKey("Stop")].Detail)
	assert.True(t, byID[eventKey("SessionStart")].Faint)
	assert.Empty(t, byID[eventKey("SessionStart")].Detail)
	assert.Equal(t, "1 hook", items[0].Detail)
}

func TestAgentRowsHaveNoLastRun(t *testing.T) {
	f := newFixture(t)
	f.writeUser(userSettings)
	_, err := f.user(cmdSave, map[string]any{"source": sourceMac, "event": eventCreated, "text": "#!/bin/bash\necho hi\n"})
	require.NoError(t, err)

	f.pick("Stop")
	_, main := f.render()
	agent := requireNode(t, main, ofType("table"))
	assert.Equal(t, []string{colOn, colMatcher, colRuns, colFrom, colTimeout}, columnIDs(agent))

	f.pick(eventCreated)
	_, main = f.render()
	club := requireNode(t, main, ofType("table"))
	assert.Equal(t, []string{colOn, colDoes, colWhat, colFrom, colLast}, columnIDs(club))
	rows := club.Props["rows"].([]sdui.TableRow)
	require.Len(t, rows, 1)
	assert.Equal(t, "not run yet", rows[0].Cells[4].Text)
}

func TestReadOnlyRowHasLockAndIgnoresEditKeys(t *testing.T) {
	f := newFixture(t)
	f.h.handlers[cmdBuiltin] = func(json.RawMessage) (any, error) {
		return []agentsapi.BuiltinHook{{Event: "PreToolUse", Matcher: ".*", Command: "clubmate-gates", Timeout: 10, What: "clubmate-gates"}}, nil
	}
	f.pick("PreToolUse")
	_, main := f.render()
	row := requireNode(t, main, ofType("table")).Props["rows"].([]sdui.TableRow)
	var builtin sdui.TableRow
	for _, r := range row {
		if r.ID == builtinPrefix+"0" {
			builtin = r
		}
	}
	assert.Equal(t, lockGlyph, builtin.Cells[0].Text)
	assert.Equal(t, "Clubmate", builtin.Cells[3].Text)

	require.NoError(t, f.ui(mainSlot, tableID, "select", builtin.ID))
	_, main = f.render()
	keys := shortcuts(main)
	for _, key := range []string{keyEdit, keyToggle, keyDelete} {
		assert.NotContains(t, keys, key, "a read-only row offers no E, P or ⌘⌫")
	}
	for _, action := range []string{actEdit, actToggle, actDelete} {
		require.NoError(t, f.ui(mainSlot, action+"/"+builtin.ID, action, nil))
	}
	assert.Nil(t, f.a.state(testWorkspace).Form)
	assert.Empty(t, f.a.state(testWorkspace).Off)
}

func TestFormHidesMatcherForStop(t *testing.T) {
	f := newFixture(t)
	for event, want := range map[string]bool{"Stop": false, "PreToolUse": true} {
		f.pick(event)
		require.NoError(t, f.ui(mainSlot, "new", actNew, nil))
		_, main := f.render()
		field, ok := find(main, withID(fieldID(fMatcher)))
		assert.Equal(t, want, ok, event)
		if ok {
			assert.Contains(t, field.Props["placeholder"], "tool name")
		}
		require.NoError(t, f.ui(mainSlot, "f/cancel", actCancel, nil))
	}
}

func TestProjectOffShowsSheetWithInGit(t *testing.T) {
	f := newFixture(t)
	path := f.writeProject(projectSettings)
	f.pick("PreToolUse")
	var id string
	for _, r := range f.event(f.list(), "PreToolUse").Hooks {
		if r.Source == "project" {
			id = r.ID
		}
	}
	require.NotEmpty(t, id)

	require.NoError(t, f.ui(mainSlot, actToggle+"/"+id, actToggle, nil))
	_, main := f.render()
	sheet := requireNode(t, main, ofType("sheet"))
	assert.Contains(t, sheet.Props["title"], "settings.json")
	_, inGit := find(sheet, func(n sdui.Node) bool { return n.Props["text"] == "in git" })
	assert.True(t, inGit)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "echo project")

	require.NoError(t, f.ui(mainSlot, actOffOK, actOffOK, nil))
	raw, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "echo project")
	_, main = f.render()
	_, sheetOpen := find(main, ofType("sheet"))
	assert.False(t, sheetOpen)
}

func TestNewHookFormSavesToSettings(t *testing.T) {
	f := newFixture(t)
	f.pick("Stop")
	require.NoError(t, f.ui(mainSlot, "new", actNew, nil))
	require.NoError(t, f.ui(mainSlot, formID, actDraft, map[string]string{fieldID(fText): "echo done", fieldID(fSaveTo): "user"}))
	_, main := f.render()
	assert.Equal(t, "Save to user", requireNode(t, main, withID("f/save")).Props["label"])
	shortcuttest.RequireDeclared(t, main)

	require.NoError(t, f.ui(mainSlot, "f/save", actSave, nil))
	raw, err := os.ReadFile(filepath.Join(f.config, "settings.json"))
	require.NoError(t, err)
	assert.Contains(t, string(raw), "echo done")
	assert.Nil(t, f.a.state(testWorkspace).Form)
	_, main = f.render()
	rows := requireNode(t, main, ofType("table")).Props["rows"].([]sdui.TableRow)
	assert.Contains(t, rows[1].Cells[2].Text, "echo done")
}

func TestNeedsTrustShowsBoxCardAndDot(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"setup.sh", "teardown.sh"} {
		require.NoError(t, os.MkdirAll(filepath.Join(f.project, ".clubmate"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(f.project, ".clubmate", name), []byte("echo "+name+"\n"), 0o600))
	}
	f.h.handlers[cmdHooksState] = func(json.RawMessage) (any, error) {
		return gitapi.HooksState{Repo: f.project, NeedsTrust: true, Changed: []string{".clubmate/setup.sh", ".clubmate/teardown.sh"}, Scripts: []gitapi.HookScript{
			{Event: eventCreated, Path: ".clubmate/setup.sh"}, {Event: eventRemoving, Path: ".clubmate/teardown.sh"}}}, nil
	}
	f.pick(eventCreated)
	sidebar, main := f.render()

	box := requireNode(t, sidebar, ofType("card"))
	assert.Equal(t, "warning", box.Props["tone"])
	_, hasAllow := find(box, withID(actAllow+"/repo/"+f.project))
	assert.True(t, hasAllow)
	var dot sdui.TreeItem
	for _, item := range requireNode(t, sidebar, ofType("tree")).Props["items"].([]sdui.TreeItem)[1].Children {
		if item.ID == eventKey(eventCreated) {
			dot = item
		}
	}
	assert.Equal(t, "warning", dot.DetailTone)
	assert.Contains(t, dot.Detail, dotGlyph)
	_, hasCard := find(main, ofType("card"))
	assert.True(t, hasCard)
}

func TestScriptDiffShowsOnlyChangedLines(t *testing.T) {
	d := &formDraft{Group: groupClubmate, Orig: &Row{Text: "#!/bin/bash\nln -s a b\necho done\n"}, Values: map[string]string{fEvent: eventCreated, fText: "#!/bin/bash\nln -s a c\necho done\n"}}
	got := scriptDiff(d)
	signs := make([]string, 0, len(got))
	for _, l := range got {
		signs = append(signs, l.Sign+l.Text)
	}
	assert.Equal(t, []string{"script of this Mac · worktree-created", "#!/bin/bash", sdui.DiffRemoved + "ln -s a b", sdui.DiffAdded + "ln -s a c", "echo done"}, signs)
}

func TestTableTextsSkipShebangAndInternalCommands(t *testing.T) {
	assert.Equal(t, "ln -s a b", whatText(Row{Kind: kindScript, Source: sourceMac, Text: "#!/bin/bash\n# cache\nln -s a b\n"}))
	assert.Equal(t, "clubmate-gates", runsText(Row{Source: string(claudehooks.SourceClubmate), What: "clubmate-gates", Text: "'/Applications/Clubmate.app/bin/clubmate-session' gate"}))
}

func TestDetailOfEarlierRowNamesTheCopy(t *testing.T) {
	user := Row{ID: "a", Source: "user", Kind: claudehooks.KindCommand, Matcher: "Bash", Text: "./guard.sh", Path: "~/.claude/settings.json"}
	local := Row{ID: "b", Source: "local", Kind: claudehooks.KindCommand, Matcher: "Bash", Text: "./guard.sh", Path: ".claude/settings.local.json", SameAs: "user"}
	dup, ok := alsoIn(EventRow{Hooks: []Row{user, local}}, user)
	require.True(t, ok)
	assert.Equal(t, "b", dup.ID)
	_, ok = alsoIn(EventRow{Hooks: []Row{user, local}}, local)
	assert.False(t, ok)
}

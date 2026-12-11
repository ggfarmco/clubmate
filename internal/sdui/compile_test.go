package sdui_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

func screenOf(tree sdui.Node, state map[string]sdui.StateDef) sdui.Screen {
	return sdui.Screen{Tree: tree, State: state, Meta: sdui.ScreenMeta{Title: "Tasks"}}
}

func withOn(n sdui.Node, key string, a sdui.Action) sdui.Node {
	n.On = map[string]sdui.Action{key: a}
	return n
}

func TestScreenRefusesAnExplicitIDWithAHash(t *testing.T) {
	_, err := internalsdui.CompileScreen(screenOf(sdui.VStack(sdui.Button("go#1", "Go", "")), nil), nil, nil)

	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	assert.ErrorContains(t, err, "contains #")
}

func TestCompileScreenPutsTheASTInPlaceOfTheSource(t *testing.T) {
	save := sdui.Event("save")
	save.Value = map[string]any{"text": sdui.X("field('title')"), "raw": map[string]any{"$x": 1}, "n": 2}
	save.Target = sdui.X("format('task/{0}', tab)")
	save.Offline = sdui.OfflineQueue
	button := withOn(sdui.Button("save", "Save", ""), sdui.OnTap, save)
	button.Bind = map[string]sdui.Expr{"disabled": "empty(trim(field('title')))"}
	button.ShowIf = "tab == 'log' && !showDone"
	tree := sdui.VStack(sdui.TextField("title", "", ""), button)
	state := map[string]sdui.StateDef{"tab": {Type: "string", Default: "log"}, "showDone": {Type: "bool", Scope: sdui.ScopeKept}}

	got, err := internalsdui.CompileScreen(screenOf(tree, state), nil, sdui.NewParseCache(8))

	require.NoError(t, err)
	assert.JSONEq(t, `{
		"meta": {"title": "Tasks"},
		"state": {"tab": {"type": "string", "default": "log"}, "showDone": {"type": "bool", "scope": "kept"}},
		"tree": {"type": "stack", "props": {"direction": "vertical"}, "children": [
			{"type": "textField", "id": "title"},
			{"type": "button", "id": "save", "props": {"label": "Save"},
				"bind": {"disabled": ["empty", ["trim", ["field", "title"]]]},
				"showIf": ["&&", ["==", ["$", "tab"], "log"], ["!", ["$", "showDone"]]],
				"on": {"tap": {"do": "event", "action": "save", "offline": "queue",
					"target": {"$x": ["format", "task/{0}", ["$", "tab"]]},
					"value": {"text": {"$x": ["field", "title"]}, "raw": {"$x": ["lit", {"$x": 1}]}, "n": 2}}}}]}
	}`, string(got))
}

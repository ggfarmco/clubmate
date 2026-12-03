package sdui_test

import (
	"errors"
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

func TestScreenRefusesAnOptimisticOpForAnUnknownNode(t *testing.T) {
	a := sdui.Event("go")
	a.Optimistic = []sdui.OptimisticOp{{Op: "set", ID: "ghost", Props: map[string]any{"loading": "Going"}}}
	tree := sdui.VStack(withOn(sdui.Button("go", "Go", ""), sdui.OnTap, a))

	_, err := internalsdui.CompileScreen(screenOf(tree, nil), nil, nil)

	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	assert.ErrorContains(t, err, `"ghost"`)
}

func TestScreenRefusesAnUndeclaredStateName(t *testing.T) {
	tree := sdui.VStack(withOn(sdui.Button("go", "Go", ""), sdui.OnTap, sdui.SetState("tab", "log")))

	_, err := internalsdui.CompileScreen(screenOf(tree, nil), nil, nil)

	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	assert.ErrorContains(t, err, `state "tab" is not declared`)
}

func TestScreenRefusesAnExpressionThatDoesNotParse(t *testing.T) {
	tree := sdui.Text("a")
	tree.ShowIf = "tab =="

	_, err := internalsdui.CompileScreen(screenOf(tree, map[string]sdui.StateDef{"tab": {Type: "string"}}), nil, nil)

	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	var ee *sdui.ExprError
	require.True(t, errors.As(err, &ee))
	assert.Equal(t, 6, ee.Pos)
}

func TestScreenRefusesABindOfAPropTheCatalogDoesNotAllow(t *testing.T) {
	tree := sdui.List("l", nil, "")
	tree.Bind = map[string]sdui.Expr{"items": "tab"}

	_, err := internalsdui.CompileScreen(screenOf(tree, map[string]sdui.StateDef{"tab": {Type: "string"}}), nil, nil)

	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	assert.ErrorContains(t, err, "cannot be bound")
}

func TestScreenRefusesItemOutsideACollectionSelect(t *testing.T) {
	act := sdui.Event("done")
	act.Value = map[string]any{"task": sdui.X("item.id")}

	_, err := internalsdui.CompileScreen(screenOf(sdui.VStack(withOn(sdui.Button("b", "B", ""), sdui.OnTap, act)), nil), nil, nil)
	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	assert.ErrorContains(t, err, "item is available only in a row action")

	_, err = internalsdui.CompileScreen(screenOf(sdui.VStack(withOn(sdui.List("l", nil, ""), sdui.OnSelect, act)), nil), nil, nil)
	assert.NoError(t, err)
}

func TestScreenRefusesAnUnknownRoute(t *testing.T) {
	tree := sdui.VStack(withOn(sdui.Button("b", "B", ""), sdui.OnTap, sdui.Push("cron.job", nil, nil)))

	_, err := internalsdui.CompileScreen(screenOf(tree, nil), func(route string) bool { return false }, nil)
	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	assert.ErrorContains(t, err, `route "cron.job" is not known`)

	_, err = internalsdui.CompileScreen(screenOf(tree, nil), func(route string) bool { return route == "cron.job" }, nil)
	assert.NoError(t, err)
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

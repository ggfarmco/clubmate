package sdui_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestAClientWithoutTheRightNeverGetsTheNode(t *testing.T) {
	cache := sdui.NewParseCache(16)
	row := func(id, right string) sdui.Node {
		return sdui.Node{Type: "text", ID: id, Right: right, Props: map[string]any{"text": id + "-text"}, On: map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: "go-" + id}}}
	}
	draw := func(rows ...sdui.Node) sdui.LiveScreen {
		raw, err := sdui.CompileScreen(sdui.Screen{Tree: sdui.Transcript("chat", rows...)}, sdui.AnyRoute, cache)
		require.NoError(t, err)
		sc, err := sdui.ReadLive(raw)
		require.NoError(t, err)
		return sc
	}
	view := sdui.View{Env: sdui.Env{Idiom: "phone", Width: "compact", Input: "touch"}, Rights: []string{"work.see"}}
	first := draw(row("open", ""), row("secret", "admin"))
	next := draw(row("open", ""), row("secret", "admin"), row("secret2", "admin"), row("open2", "work.see"))
	a := first.For(view, nil)
	b := next.For(view, a)
	ops, marks := b.Since(a)
	page, ok := b.Rows("chat", sdui.RowsAsk{IDs: []string{"secret", "open"}})
	require.True(t, ok)
	older, err := sdui.CompileRows(nil, []sdui.Node{row("secret3", "admin"), row("old", "")}, cache)
	require.NoError(t, err)
	for _, got := range []any{a.JSON(), b.JSON(), ops, marks, page.Rows, older.RowsFor(view)} {
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "secret")
	}
	assert.Equal(t, []string{"secret"}, page.Missing)
	rights, found := next.Tree.Action("secret", "go-secret")
	assert.True(t, found)
	assert.Equal(t, []string{"admin"}, rights)
	_, found = next.Tree.Action("open", "go-secret")
	assert.False(t, found, "a node runs only its own actions")
}

func TestAPressThatOpensAPastSessionIsAnActionOfItsRoute(t *testing.T) {
	route := sdui.WithStepOpen(sdui.WithStepTimes(sdui.Route("route", nil), "times"), "past")
	raw, err := sdui.CompileScreen(sdui.Screen{Tree: route}, sdui.AnyRoute, sdui.NewParseCache(16))
	require.NoError(t, err)
	sc, err := sdui.ReadLive(raw)
	require.NoError(t, err)
	for _, action := range []string{"times", "past"} {
		_, found := sc.Tree.Action("route", action)
		assert.True(t, found, action)
	}
}

func TestAFarDeviceGetsNoButtonForWhatOnlyTheComputerDoes(t *testing.T) {
	event := func(action string) map[string]sdui.Action {
		return map[string]sdui.Action{sdui.OnTap: sdui.Event(action)}
	}
	page := sdui.Markdown("see [main.go](main.go)")
	page.ID, page.On = "page", map[string]sdui.Action{sdui.OnTap: sdui.Event("reveal")}
	list := sdui.Node{Type: "list", ID: "rows", Props: map[string]any{"items": []any{
		map[string]any{"id": "a", "label": "A", "menu": []any{map[string]any{"label": "Reveal", "action": "reveal"}, map[string]any{"label": "Copy", "action": "copy"}}},
	}}, On: map[string]sdui.Action{sdui.OnSelect: sdui.Event("open"), sdui.OnMenu: sdui.Event("menu")}}
	tree := sdui.VStack(
		sdui.Node{Type: "button", ID: "edit", Props: map[string]any{"label": "Edit"}, On: map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoPresent, Route: "test.edit"}}},
		sdui.Node{Type: "button", ID: "graph", Props: map[string]any{"label": "Graph"}, On: map[string]sdui.Action{sdui.OnTap: sdui.Push("test.graph", nil, "Graph")}},
		sdui.Node{Type: "button", ID: "finder", Props: map[string]any{"label": "Finder"}, On: event("reveal")},
		sdui.Node{Type: "button", ID: "save", Props: map[string]any{"label": "Save"}, On: event("save")}, page, list,
		sdui.Node{Type: "tree", ID: "cards", Props: map[string]any{"items": []any{map[string]any{"id": "b", "label": "B", "action": true}}, "historyMenus": []any{map[string]any{"items": []any{"b"}, "menu": []any{map[string]any{"label": "Shared reveal", "action": "reveal"}, map[string]any{"label": "Close", "action": "close"}}}}}, On: map[string]sdui.Action{sdui.OnMenu: sdui.Event("menu")}},
		sdui.ToolCard("tool", sdui.ToolCardProps{Kind: "read", Title: "main.go", Actions: []sdui.CardAction{{Action: "reveal", Label: "Open in Editor", Value: map[string]any{"path": "a"}}, {Action: "stop", Label: "Stop"}}}))
	tree.ID = "root"
	raw, err := sdui.CompileScreen(sdui.Screen{Tree: tree}, sdui.AnyRoute, sdui.NewParseCache(16))
	require.NoError(t, err)
	sc, err := sdui.ReadLive(raw)
	require.NoError(t, err)
	_, found := sc.Tree.Action("cards", "select")
	assert.True(t, found, "a press on a row with action: true")
	got, err := json.Marshal(sc.For(sdui.View{Env: sdui.Env{Idiom: "phone", Width: "compact", Input: "touch"}, Hides: []string{"reveal"}, Lacks: []string{"close"}, HiddenRoutes: []string{"test.edit"}}, nil).JSON())
	require.NoError(t, err)
	for _, gone := range []string{`"edit"`, `"finder"`, `"Reveal"`, "Open in Editor", "Shared reveal", `"Close"`} {
		assert.NotContains(t, string(got), gone)
	}
	for _, stays := range []string{`"graph"`, `"save"`, `"Copy"`, "main.go", `"Stop"`} {
		assert.Contains(t, string(got), stays)
	}
}

func TestATypedSecretGoesOnlyToASecretAction(t *testing.T) {
	compile := func(change func(form, field *sdui.Node)) error {
		field := sdui.WithSecure(sdui.TextField("key", "", "Key"))
		submit := sdui.Event("save")
		submit.Secret = true
		form := sdui.Node{Type: "form", ID: "form", On: map[string]sdui.Action{sdui.OnSubmit: submit}}
		change(&form, &field)
		form.Children = []sdui.Node{field}
		_, err := sdui.CompileScreen(sdui.Screen{Tree: form, State: map[string]sdui.StateDef{"typed": {Type: "string"}}}, sdui.AnyRoute, sdui.NewParseCache(16))
		return err
	}
	require.NoError(t, compile(func(_, _ *sdui.Node) {}))
	for name, change := range map[string]func(form, field *sdui.Node){
		"no mark":       func(form, _ *sdui.Node) { form.On[sdui.OnSubmit] = sdui.Event("save") },
		"a value":       func(_, field *sdui.Node) { field.Props["value"] = "hunter2" },
		"a bind":        func(_, field *sdui.Node) { field.Bind = map[string]sdui.Expr{"value": "state.typed"} },
		"an expression": func(form, _ *sdui.Node) { form.ShowIf = `field('key') == ''` },
		"offline: queue": func(form, _ *sdui.Node) {
			a := form.On[sdui.OnSubmit]
			a.Offline = sdui.OfflineQueue
			form.On[sdui.OnSubmit] = a
		},
	} {
		require.Error(t, compile(change), name)
	}
}

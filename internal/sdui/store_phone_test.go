package sdui_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/sdui"
)

func compiledTree(t *testing.T, tree sdui.Node) *sdui.Keyed {
	t.Helper()
	compiled, err := internalsdui.CompileScreen(sdui.Screen{Tree: tree}, nil, nil)
	require.NoError(t, err)
	var parts struct {
		Tree json.RawMessage `json:"tree"`
	}
	require.NoError(t, json.Unmarshal(compiled, &parts))
	keyed, err := sdui.IndexKeyed(parts.Tree)
	require.NoError(t, err)
	return keyed
}

func rowsOf(t *testing.T, n sdui.Node) []sdui.Item {
	t.Helper()
	raw, err := json.Marshal(n.Props["items"])
	require.NoError(t, err)
	var items []sdui.Item
	require.NoError(t, json.Unmarshal(raw, &items))
	return items
}

func slotTree(t *testing.T, tree sdui.Node) (sdui.Node, []byte) {
	t.Helper()
	raw, err := internalsdui.Downlevel(compiledTree(t, tree), nil, time.Now(), nil)
	require.NoError(t, err)
	var n sdui.Node
	require.NoError(t, json.Unmarshal(raw, &n))
	return n, raw
}

var routeSteps = []sdui.RouteStep{
	{ID: "analyst", Label: "Analyst", State: sdui.StepDone},
	{ID: "architect", Label: "Architect", State: sdui.StepSkipped, Note: "skipped by hand · you, 22:59", Gate: "gate · you · 60 min → Fable (model)"},
	{ID: "dev", Label: "Developer", State: sdui.StepHere, Note: "here · ↺ 1 of 3"},
	{ID: "qa", Label: "QA", State: sdui.StepAhead, Back: "↩ back to Developer, cap 3"},
	{ID: "merge", Label: "Merge", Role: "Requester", State: sdui.StepAhead, Gate: "gate · you · no fallback · final"},
}

func TestRouteFallsBackToRows(t *testing.T) {
	tree := sdui.VStack(sdui.Route("route", routeSteps))
	caps := &internalsdui.Caps{Nodes: map[string]int{"stack": 1, "list": 1}}
	var old sdui.Node
	require.NoError(t, json.Unmarshal(internalsdui.ForEnv(compiledTree(t, tree), sdui.Env{}, caps).JSONWithoutAutoIDs(), &old))
	slot, _ := slotTree(t, tree)

	for name, list := range map[string]sdui.Node{"client without route": old.Children[0], "slot": slot.Children[0]} {
		assert.Equal(t, "list", list.Type, name)
		assert.Equal(t, "route", list.ID, name)
		rows := rowsOf(t, list)
		require.Len(t, rows, len(routeSteps), name)
		assert.NotEqual(t, rows[0].Icon, rows[1].Icon, name)
		assert.Equal(t, sdui.Item{ID: "architect", Label: "Architect", Detail: "skipped by hand · you, 22:59", Caption: "gate · you · 60 min → Fable (model)", Icon: "arrow.uturn.right"}, rows[1], name)
		assert.Equal(t, "Merge · Requester", rows[4].Label, name)
	}
	assert.NotContains(t, old.Children[0].Props, "newer")
	newer, err := json.Marshal(slot.Children[0].Props["newer"])
	require.NoError(t, err)
	want, err := json.Marshal(map[string]any{"type": "route", "props": map[string]any{"steps": routeSteps}})
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(newer))
}

func TestOldClientKeepsTheTimeAndTextOfARow(t *testing.T) {
	items := []sdui.Item{
		{ID: "move", Label: "Dev-1 · moved it", Detail: "Developer → QA", Lead: "23:45", Strong: true},
		{ID: "post", Label: "Arch-2 · posted", Lead: "23:48", Excerpt: "Проект для #2075:\nчасть 1"},
		{ID: "plain", Label: "Plain", Detail: "d"},
	}
	team := []sdui.Item{
		{ID: "columns", Label: "Role", Section: true, Cells: []sdui.ItemCell{{Text: "Filled by"}, {Text: "Now"}}},
		{ID: "dev", Label: "Developer", Cells: []sdui.ItemCell{{Text: "Dev-1", Detail: "agent · Claude Opus"}, {Text: "2 blocked", Detail: "#7, #6 at Merge", Tone: "danger"}}},
		{ID: "gate", Label: "Developer gate", Detail: "you decide", Under: true},
	}
	slot, raw := slotTree(t, sdui.VStack(sdui.List("journal", items, ""), sdui.Route("route", routeSteps), sdui.List("team", team, "")))

	rows := rowsOf(t, slot.Children[0])
	assert.Equal(t, "23:45 · Developer → QA", rows[0].Detail)
	assert.Equal(t, "23:48", rows[1].Detail)
	assert.Equal(t, "Проект для #2075: часть 1", rows[1].Caption)
	assert.Equal(t, items[2], rows[2])
	assert.Equal(t, "Developer → QA", items[0].Detail)
	filled := rowsOf(t, slot.Children[2])[1]
	assert.Equal(t, "Dev-1 · agent · Claude Opus", filled.Detail)
	assert.Equal(t, "2 blocked · #7, #6 at Merge", filled.Caption)
	storecontract.Check(t, "./internal/sdui", "sdui-rows.json", storecontract.Indent(t, raw))
}

func TestSlotChecksTheNewerNodeAsAnyNode(t *testing.T) {
	route := sdui.Route("route", routeSteps)
	list := func(newer any) sdui.Node {
		n := sdui.List("route", nil, "")
		n.Props["newer"] = newer
		return n
	}
	steps := map[string]any{"steps": routeSteps}
	require.NoError(t, internalsdui.Validate(sdui.VStack(route).ForSlot()))

	noID := list(sdui.NewerNode{Type: "route", Props: steps})
	noID.Type, noID.ID, noID.Props = "text", "", map[string]any{"text": "x", "newer": noID.Props["newer"]}
	shown := route
	shown.When = &sdui.When{Width: "compact"}
	for name, n := range map[string]sdui.Node{
		"node with its fallback":     route,
		"route with another field":   sdui.VStack(shown).ForSlot(),
		"fallback of a known type":   sdui.Node{Type: "text", Props: map[string]any{"text": "x"}, Fallback: &route}.ForSlot(),
		"type without an older form": list(sdui.NewerNode{Type: "text", Props: map[string]any{"text": "x"}}),
		"bad step":                   list(sdui.NewerNode{Type: "route", Props: map[string]any{"steps": []sdui.RouteStep{{ID: "a", Label: "A", State: "lost"}}}}),
		"unknown prop":               list(sdui.NewerNode{Type: "route", Props: map[string]any{"steps": routeSteps, "x": 1}}),
		"no props":                   list(map[string]any{"type": "route"}),
		"another field in newer":     list(map[string]any{"type": "route", "props": steps, "children": []any{}}),
		"no id":                      noID,
	} {
		assert.ErrorIs(t, internalsdui.Validate(n), internalsdui.ErrInvalidTree, name)
	}
	_, err := internalsdui.CompileScreen(sdui.Screen{Tree: list(sdui.NewerNode{Type: "route", Props: steps})}, nil, nil)
	assert.ErrorIs(t, err, internalsdui.ErrInvalidTree)
}

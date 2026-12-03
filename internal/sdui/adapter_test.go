package sdui_test

import (
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/kv"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const (
	listRoute = "cron.list"
	jobRoute  = "cron.job"
	listSlot  = "cron.sidebar"
	jobSlot   = "cron.main"
)

type legacyRig struct {
	store   *internalsdui.Store
	screens *internalsdui.ScreenStore
	routes  *internalsdui.Routes
	adapter *internalsdui.Adapter
}

func newLegacyRig(t *testing.T, mode string, selections *kv.Store) legacyRig {
	t.Helper()
	sections := internalsdui.NewSections([]internalsdui.Section{{SectionDef: internalsdui.SectionDef{ID: screenOwner}, Plugin: screenOwner}})
	routes := internalsdui.NewRoutes([]internalsdui.ScreenRoute{
		{ScreenDef: internalsdui.ScreenDef{ID: listRoute, Legacy: &internalsdui.LegacyDef{Slot: listSlot, Mode: mode}}, Plugin: screenOwner},
		{ScreenDef: internalsdui.ScreenDef{ID: jobRoute, Params: []string{"id"}, Legacy: &internalsdui.LegacyDef{Slot: jobSlot, Param: "id", From: listSlot, Mode: mode}}, Plugin: screenOwner},
	})
	r := legacyRig{store: internalsdui.NewStore(), screens: internalsdui.NewScreenStore(), routes: routes}
	r.adapter = internalsdui.NewAdapter(r.store, r.screens, sections, routes, selections, slog.New(slog.DiscardHandler))
	return r
}

func (r legacyRig) render(t *testing.T, route string, params sdui.Params, screen sdui.Screen) {
	t.Helper()
	compiled, err := internalsdui.CompileScreen(screen, r.routes.Known, nil)
	require.NoError(t, err)
	_, err = r.screens.Render(t.Context(), internalsdui.NewScreenKey(ws, route, params), screenOwner, compiled)
	require.NoError(t, err)
}

func (r legacyRig) renderList(t *testing.T, defaultRow string, rows ...string) {
	t.Helper()
	items := []sdui.TreeItem{}
	for _, id := range rows {
		items = append(items, sdui.TreeItem{ID: id, Label: id})
	}
	tree := sdui.Tree("jobs", items, "")
	tree.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(jobRoute, map[string]any{"id": sdui.X("item.id")}, nil)}
	r.render(t, listRoute, nil, sdui.Screen{Tree: tree, Meta: sdui.ScreenMeta{DefaultParam: defaultRow}})
}

func (r legacyRig) renderJob(t *testing.T, id string) {
	t.Helper()
	r.render(t, jobRoute, sdui.Params{"id": id}, sdui.Screen{Tree: sdui.Text("job " + id)})
}

func (r legacyRig) choose(t *testing.T, id string) {
	t.Helper()
	ev, err := r.adapter.Event(t.Context(), ws, listSlot, "jobs", "select", json.RawMessage(`"`+id+`"`))
	require.NoError(t, err)
	require.True(t, ev.Handled)
}

func (r legacyRig) open() []string {
	var open []string
	for _, key := range r.screens.OpenKeys(screenOwner) {
		open = append(open, key.Route+"?"+key.Params)
	}
	return open
}

func (r legacyRig) slot(t *testing.T, name string) string {
	t.Helper()
	view, ok := r.store.View(ws, name)
	if !ok {
		return ""
	}
	return string(view.Tree)
}

func openKV(t *testing.T, path string) *kv.Store {
	t.Helper()
	store, err := kv.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	return store
}

func TestSlotBackedScreenStartsFromTheCurrentSlot(t *testing.T) {
	r := newLegacyRig(t, "", nil)
	events := make(chan internalsdui.ScreenEvent, 1)
	r.screens.OnLifecycle(func(ev internalsdui.ScreenEvent) { events <- ev })
	_, err := r.store.RenderJSON(t.Context(), ws, "cron.status", screenOwner, json.RawMessage(`{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","id":"msg#1","props":{"text":"one"}}]}`))
	require.NoError(t, err)

	sub := r.adapter.OpenSlot(ws, "cron.status", screenOwner, internalsdui.OpenOpts{Env: regularEnv})
	defer sub.Close()

	assert.JSONEq(t, `{"type":"stack","id":"$","props":{"direction":"vertical"},"children":[{"type":"text","id":"msg#1","props":{"text":"one"}}]}`, string(ackedFrame(t, sub).Tree))
	testutil.Never(t, func() bool { return len(events) > 0 }, 100*time.Millisecond)
}

func TestSlotBackedScreenStreamsPatches(t *testing.T) {
	r := newLegacyRig(t, "", nil)
	put := func(text string) {
		_, err := r.store.Render(t.Context(), ws, "cron.status", screenOwner, sdui.VStack(sdui.Text("kept"), sdui.Node{Type: "text", ID: "msg#1", Props: map[string]any{"text": text}}))
		require.NoError(t, err)
	}
	put("one")
	sub := r.adapter.OpenSlot(ws, "cron.status", screenOwner, internalsdui.OpenOpts{Env: regularEnv})
	defer sub.Close()
	full := ackedFrame(t, sub)

	put("one two")
	patch := ackedFrame(t, sub)

	assert.Equal(t, []sdui.Op{{Op: "append", ID: "msg#1", Prop: "text", Tail: " two"}}, patch.Ops)
	base, err := sdui.IndexSlot(full.Tree)
	require.NoError(t, err)
	next, err := sdui.Apply(base, patch.Ops)
	require.NoError(t, err)
	assert.Contains(t, string(next.JSON()), "one two")
}

func TestLegacySelectReopensTheDetailScreen(t *testing.T) {
	r := newLegacyRig(t, "", nil)
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a", "b")
	r.renderJob(t, "a")
	assert.Contains(t, r.slot(t, listSlot), `"selected":"a"`)

	r.choose(t, "b")

	assert.Equal(t, []string{"cron.job?id=b", "cron.list?"}, r.open())
	assert.Contains(t, r.slot(t, listSlot), `"selected":"b"`)
	assert.Contains(t, r.slot(t, jobSlot), "job a")
	r.renderJob(t, "b")
	assert.Contains(t, r.slot(t, jobSlot), "job b")
	ev, err := r.adapter.Event(t.Context(), ws, jobSlot, "run", "run", nil)
	require.NoError(t, err)
	assert.Equal(t, internalsdui.LegacyEvent{Route: jobRoute, Params: sdui.Params{"id": "b"}}, ev)
}

func TestLegacyReplyNavigatesTheSelection(t *testing.T) {
	r := newLegacyRig(t, "", nil)
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a", "copy")

	result, err := r.adapter.Reply(t.Context(), ws, jobSlot, json.RawMessage(`{"result":{"copied":true},"nav":{"push":{"route":"cron.job","params":{"id":"copy"}}}}`))

	require.NoError(t, err)
	assert.JSONEq(t, `{"copied":true}`, string(result))
	assert.Contains(t, r.open(), "cron.job?id=copy")
}

func TestLegacySelectionSurvivesACoreRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	selections := openKV(t, path)
	before := newLegacyRig(t, "", selections)
	before.adapter.Sync(ws)
	before.renderList(t, "a", "a", "b")
	before.choose(t, "b")
	require.NoError(t, selections.Close())

	after := newLegacyRig(t, "", openKV(t, path))
	after.adapter.Sync(ws)
	after.renderList(t, "a", "a", "b")

	assert.Equal(t, []string{"cron.job?id=b", "cron.list?"}, after.open())
}

func TestLegacySelectionFallsBackToTheDefaultParam(t *testing.T) {
	r := newLegacyRig(t, "", nil)
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a", "b")
	r.choose(t, "b")

	r.renderList(t, "a", "a")
	assert.Equal(t, []string{"cron.job?id=a", "cron.list?"}, r.open())

	r.renderList(t, "")
	assert.Equal(t, []string{"cron.job?", "cron.list?"}, r.open())
}

func TestWatchedLegacySlotIsRenderedOnlyForAV1Subscriber(t *testing.T) {
	r := newLegacyRig(t, internalsdui.LegacyWatched, nil)
	r.adapter.Sync(ws)
	assert.Empty(t, r.open())

	sub, err := r.store.Subscribe(ws)
	require.NoError(t, err)
	assert.Equal(t, []string{"cron.list?"}, r.open())

	sub.Close()
	assert.Empty(t, r.open())
}

func TestStoppedOwnerLeavesNoLegacySlotUntilItRendersAgain(t *testing.T) {
	r := newLegacyRig(t, "", nil)
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a")

	r.store.ClearOwner(screenOwner)
	r.screens.ClearOwner(screenOwner)
	assert.Empty(t, r.slot(t, listSlot))

	r.screens.MarkRunning(screenOwner)
	r.renderList(t, "a", "a")
	assert.Contains(t, r.slot(t, listSlot), `"selected":"a"`)
}

func TestDownlevelWritesTheStateDefaultIntoTheProp(t *testing.T) {
	label := sdui.Text("fallback")
	label.Bind = map[string]sdui.Expr{"text": "tab"}
	label.ShowIf = "!hidden"
	hidden := sdui.Text("gone")
	hidden.ShowIf = "hidden"
	run := sdui.Button("run", "Run", "")
	run.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: "start", Confirm: sdui.X("'Start ' + tab + '?'")}}
	wide := sdui.Text("wide")
	wide.When = &sdui.When{Width: "regular"}
	narrow := sdui.Text("narrow")
	narrow.When = &sdui.When{Width: "compact"}
	list := sdui.Tree("jobs", []sdui.TreeItem{{ID: "a", Label: "a"}}, "")
	list.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(jobRoute, map[string]any{"id": sdui.X("item.id")}, nil)}
	compiled, err := internalsdui.CompileScreen(sdui.Screen{
		Tree:  sdui.VStack(label, hidden, run, wide, narrow, list),
		State: map[string]sdui.StateDef{"tab": {Type: "string", Default: "log"}, "hidden": {Type: "bool"}},
	}, nil, nil)
	require.NoError(t, err)
	var parts struct {
		Tree  json.RawMessage `json:"tree"`
		State json.RawMessage `json:"state"`
	}
	require.NoError(t, json.Unmarshal(compiled, &parts))
	tree, err := sdui.IndexKeyed(parts.Tree)
	require.NoError(t, err)

	got, err := internalsdui.Downlevel(tree, parts.State, time.Now(), map[string]string{jobRoute: "a"})

	require.NoError(t, err)
	want, err := json.Marshal(sdui.VStack(
		sdui.Text("log"),
		sdui.Node{Type: "button", ID: "run", Props: map[string]any{"label": "Run", "action": "start", "confirm": "Start log?"}},
		sdui.Text("wide"),
		sdui.Tree("jobs", []sdui.TreeItem{{ID: "a", Label: "a"}}, "a"),
	))
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(got))
}

func TestDroppedWorkspaceLeavesNoLegacyUnit(t *testing.T) {
	r := newLegacyRig(t, "", nil)
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a")

	r.store.DropWorkspace(ws)
	r.adapter.Drop(t.Context(), ws)
	r.screens.DropWorkspace(ws)
	r.adapter.Sync(ws)

	assert.Zero(t, r.adapter.Units())
	assert.Empty(t, r.open())
}

func TestSeedKeepsAStoredSelection(t *testing.T) {
	r := newLegacyRig(t, "", openKV(t, filepath.Join(t.TempDir(), "plugins.db")))
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a", "b", "c")
	r.choose(t, "b")

	seeded, err := r.adapter.Seed(t.Context(), ws, listSlot, screenOwner, "c")

	require.NoError(t, err)
	assert.False(t, seeded)
	assert.Equal(t, []string{"cron.job?id=b", "cron.list?"}, r.open())
}

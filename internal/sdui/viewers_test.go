package sdui_test

import (
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/kv"
	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

const phone = "phone1"

type viewersRig struct {
	store   *internalsdui.Store
	screens *internalsdui.ScreenStore
	routes  *internalsdui.Routes
	adapter *internalsdui.Adapter
}

func TestViewerTreeWinsOverShared(t *testing.T) {
	for _, own := range []bool{false, true} {
		s := internalsdui.NewStore()
		if own {
			s.PerViewer("wiki.main")
		}
		mac, err := s.Subscribe(ws, "")
		require.NoError(t, err)
		ipad, err := s.Subscribe(ws, phone)
		require.NoError(t, err)
		render := func(viewer, text string) int64 {
			rev, err := s.Render(t.Context(), ws, "wiki.main", viewer, "wiki", sdui.Text(text))
			require.NoError(t, err)
			return rev
		}
		a := render("", "A")
		assert.Contains(t, taken(mac), "A")
		assert.Equal(t, !own, taken(ipad) != "")
		b := render(phone, "B")
		assert.Greater(t, b, a)
		assert.Empty(t, taken(mac))
		assert.Contains(t, taken(ipad), "B")
		c := render("", "C")
		assert.Contains(t, taken(mac), "C")
		assert.Empty(t, taken(ipad))
		s.Drop(ws, "wiki.main", phone)
		views, _ := ipad.Take()
		require.Len(t, views, 1)
		assert.Greater(t, views[0].Rev, c)
		assert.Equal(t, own, views[0].Removed)
		assert.Equal(t, !own, string(views[0].Tree) != "")
	}
}

func TestTwoViewersKeepTheirOwnPage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	selections, err := kv.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { selections.Close() })
	r := newViewersRig(selections)
	r.adapter.Sync(ws, "")
	r.renderList(t, "a", "b")
	r.choose(t, "", 2, "a")
	r.renderJob(t, "", "a")
	sub, err := r.store.Subscribe(ws, phone)
	require.NoError(t, err)
	_, early := r.store.View(ws, "cron.main", phone)
	assert.False(t, early)
	r.choose(t, phone, 2, "b")
	r.renderJob(t, phone, "b")
	r.renderList(t, "a", "b", "c")

	assert.Contains(t, r.slot("cron.main", ""), "job a")
	assert.Contains(t, r.slot("cron.sidebar", ""), `"selected":"a"`)
	assert.Contains(t, r.slot("cron.main", phone), "job b")
	assert.Contains(t, r.slot("cron.sidebar", phone), `"selected":"b"`)

	sub.Close()
	assert.Len(t, r.screens.OpenKeys("cron"), 2)
	again := newViewersRig(selections)
	open := func() string {
		sub, err := again.store.Subscribe(ws, phone)
		require.NoError(t, err)
		defer sub.Close()
		again.renderList(t, "a", "b")
		for _, key := range again.screens.OpenKeys("cron") {
			if key.Viewer == phone {
				return key.Params
			}
		}
		return ""
	}
	assert.Equal(t, "id=b", open())
	require.NoError(t, again.adapter.ForgetViewer(t.Context(), phone, 0))
	keys, err := selections.List(t.Context(), "@core", "legacy/")
	require.NoError(t, err)
	assert.Equal(t, []string{"legacy/" + ws + "/cron.sidebar"}, keys)
	assert.Equal(t, "id=a", open())
}

func TestPageOfAPhoneThatComesBackIsAwaited(t *testing.T) {
	r := newViewersRig(nil)
	r.adapter.Sync(ws, "")
	r.renderList(t, "a")
	_, err := r.store.Subscribe(ws, phone)
	require.NoError(t, err)
	r.choose(t, phone, 2, "a")
	assert.Contains(t, r.slot("cron.sidebar", phone), `"selected":"a"`)
	got := make(chan string)
	go func() {
		r.adapter.Await(t.Context(), ws, phone, []string{"cron.sidebar", "cron.main"})
		got <- r.slot("cron.main", phone)
	}()
	r.renderJob(t, phone, "a")
	assert.Contains(t, <-got, "job a")
}

func TestLateReplyKeepsToItsPairing(t *testing.T) {
	selections, err := kv.Open(filepath.Join(t.TempDir(), "plugins.db"))
	require.NoError(t, err)
	t.Cleanup(func() { selections.Close() })
	r := newViewersRig(selections)
	r.adapter.Sync(ws, "")
	r.renderList(t, "a", "b", "c")
	reply := func(pairing int64, id string) {
		_, err := r.adapter.Reply(t.Context(), ws, phone, pairing, "cron.main", json.RawMessage(`{"nav":{"replace":{"route":"cron.job","params":{"id":"`+id+`"}}}}`))
		require.NoError(t, err)
	}
	stored := func() string {
		raw, _, err := selections.Get(t.Context(), "@core", "legacy/"+ws+"/@"+phone+"/cron.sidebar")
		require.NoError(t, err)
		return string(raw)
	}

	reply(1, "b")
	assert.Equal(t, `"b"`, stored())

	r.adapter.PairViewer(phone, 2)
	reply(1, "a")
	_, err = r.store.Subscribe(ws, phone)
	require.NoError(t, err)
	r.choose(t, phone, 1, "a")
	assert.Equal(t, `"b"`, stored())
	r.choose(t, phone, 2, "c")
	r.adapter.PairViewer(phone, 1)
	reply(1, "a")
	assert.Equal(t, `"c"`, stored())

	require.NoError(t, r.adapter.ForgetViewer(t.Context(), phone, 1))
	assert.Equal(t, `"c"`, stored())
	require.NoError(t, r.adapter.ForgetViewer(t.Context(), phone, 2))
	r.choose(t, phone, 2, "c")
	reply(2, "b")
	assert.Empty(t, stored())

	require.NoError(t, selections.Set(t.Context(), "@core", "legacy/"+ws+"/@"+phone+"/cron.sidebar", []byte(`"left"`)))
	require.NoError(t, r.adapter.ForgetViewer(t.Context(), phone, 2))
	assert.Empty(t, stored())

	r.adapter.PairViewer(phone, 3)
	r.choose(t, phone, 3, "c")
	reply(2, "b")
	assert.Equal(t, `"c"`, stored())
}

func newViewersRig(selections *kv.Store) viewersRig {
	sections := internalsdui.NewSections([]internalsdui.Section{{SectionDef: internalsdui.SectionDef{ID: "cron"}, Plugin: "cron"}})
	routes := internalsdui.NewRoutes([]internalsdui.ScreenRoute{
		{ScreenDef: internalsdui.ScreenDef{ID: "cron.list", Legacy: &internalsdui.LegacyDef{Slot: "cron.sidebar"}}, Plugin: "cron"},
		{ScreenDef: internalsdui.ScreenDef{ID: "cron.job", Vary: internalsdui.VaryViewer, Params: []string{"id"}, Legacy: &internalsdui.LegacyDef{Slot: "cron.main", Param: "id", From: "cron.sidebar"}}, Plugin: "cron"},
	})
	r := viewersRig{store: internalsdui.NewStore(), screens: internalsdui.NewScreenStore(), routes: routes}
	r.adapter = internalsdui.NewAdapter(r.store, r.screens, sections, routes, selections, slog.New(slog.DiscardHandler))
	r.store.OnWatch(r.adapter.Sync)
	return r
}

func (r viewersRig) render(t *testing.T, key internalsdui.ScreenKey, screen sdui.Screen) {
	t.Helper()
	compiled, err := internalsdui.CompileScreen(screen, r.routes.Known, nil)
	require.NoError(t, err)
	_, err = r.screens.Render(t.Context(), key, "cron", compiled)
	require.NoError(t, err)
}

func (r viewersRig) renderList(t *testing.T, rows ...string) {
	t.Helper()
	items := []sdui.TreeItem{}
	for _, id := range rows {
		items = append(items, sdui.TreeItem{ID: id, Label: id})
	}
	tree := sdui.Tree("jobs", items, "")
	tree.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push("cron.job", map[string]any{"id": sdui.X("item.id")}, nil)}
	r.render(t, internalsdui.NewScreenKey(ws, "", "cron.list", nil), sdui.Screen{Tree: tree})
}

func (r viewersRig) renderJob(t *testing.T, viewer, id string) {
	t.Helper()
	r.render(t, internalsdui.NewScreenKey(ws, viewer, "cron.job", sdui.Params{"id": id}), sdui.Screen{Tree: sdui.Text("job " + id)})
}

func (r viewersRig) choose(t *testing.T, viewer string, pairing int64, id string) {
	t.Helper()
	ev, err := r.adapter.Event(t.Context(), ws, viewer, pairing, "cron.sidebar", "jobs", "select", json.RawMessage(`"`+id+`"`))
	require.NoError(t, err)
	require.True(t, ev.Handled)
}

func (r viewersRig) slot(name, viewer string) string {
	view, _ := r.store.View(ws, name, viewer)
	return string(view.Tree)
}

func taken(sub *internalsdui.Subscription) string {
	views, _ := sub.Take()
	out := ""
	for _, v := range views {
		out += string(v.Tree)
	}
	return out
}

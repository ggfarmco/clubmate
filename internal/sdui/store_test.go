package sdui_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const ws = "prj_0123456789abcdef"

func TestStoreKeepsPreviousTreeOnInvalidRender(t *testing.T) {
	s := internalsdui.NewStore()
	rev, err := s.Render(t.Context(), ws, "terminals.main", "terminals", sdui.Empty("none"))
	require.NoError(t, err)
	_, err = s.Render(t.Context(), ws, "terminals.main", "terminals", sdui.Node{Type: "marquee"})
	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	views := s.Get(ws)
	require.Len(t, views, 1)
	assert.Equal(t, rev, views[0].Rev)
	assert.Equal(t, "empty", node(t, views[0]).Type)
}

func TestStoreShowsTheReasonWhenTheFirstRenderIsInvalid(t *testing.T) {
	s := internalsdui.NewStore()
	_, err := s.Render(t.Context(), ws, "terminals.main", "terminals", sdui.Node{Type: "marquee"})
	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	long := strings.Repeat("x", 300)
	_, err = s.RenderJSON(t.Context(), ws, "terminals.sidebar", "terminals", json.RawMessage(`{"type":"empty","props":{"text":"a"},"`+long+`":1}`))
	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	require.Contains(t, err.Error(), long)
	views := s.Get(ws)
	require.Len(t, views, 2)
	assert.Equal(t, "This section could not be shown", node(t, views[0]).Props["title"])
	assert.Contains(t, node(t, views[0]).Props["text"], "marquee")
	shown := node(t, views[1]).Props["text"].(string)
	assert.Equal(t, 200, utf8.RuneCountInString(shown))
	assert.True(t, strings.HasSuffix(shown, "…"))
}

func TestStoreRejectsRenderFromCancelledCaller(t *testing.T) {
	s := internalsdui.NewStore()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := s.Render(ctx, ws, "a.main", "a", sdui.Empty("late"))
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, s.Get(ws))
}

func TestStoreRevPerSlotAndSortedGet(t *testing.T) {
	s := internalsdui.NewStore()
	_, _ = s.Render(t.Context(), ws, "b.main", "b", sdui.Empty("1"))
	_, _ = s.Render(t.Context(), ws, "a.main", "a", sdui.Empty("1"))
	rev, _ := s.Render(t.Context(), ws, "a.main", "a", sdui.Empty("2"))
	assert.EqualValues(t, 2, rev)
	views := s.Get(ws)
	require.Len(t, views, 2)
	assert.Equal(t, []string{"a.main", "b.main"}, []string{views[0].Slot, views[1].Slot})
	assert.Equal(t, []internalsdui.SlotView{}, s.Get("prj_other"))
}

func TestSubscribeDeliversCurrentThenUpdates(t *testing.T) {
	s := internalsdui.NewStore()
	_, _ = s.Render(t.Context(), ws, "a.main", "a", sdui.Empty("old"))
	_, _ = s.Render(t.Context(), "prj_other", "a.main", "a", sdui.Empty("other"))
	sub, err := s.Subscribe(ws)
	require.NoError(t, err)
	t.Cleanup(sub.Close)
	assert.Equal(t, "old", node(t, recv(t, sub)).Props["text"])
	_, _ = s.Render(t.Context(), ws, "a.main", "a", sdui.Empty("new"))
	got := recv(t, sub)
	assert.Equal(t, "new", node(t, got).Props["text"])
	assert.EqualValues(t, 2, got.Rev)
}

func TestClearOwnerRemovesSlotsAndNotifies(t *testing.T) {
	s := internalsdui.NewStore()
	_, _ = s.Render(t.Context(), ws, "a.main", "a", sdui.Empty("x"))
	_, _ = s.Render(t.Context(), "prj_other", "a.sidebar", "a", sdui.Empty("x"))
	_, _ = s.Render(t.Context(), ws, "b.main", "b", sdui.Empty("x"))
	sub, _ := s.Subscribe(ws)
	t.Cleanup(sub.Close)
	require.Len(t, recvAll(t, sub), 2)
	s.ClearOwner("a")
	got := recv(t, sub)
	assert.Equal(t, "a.main", got.Slot)
	assert.EqualValues(t, 2, got.Rev)
	assert.Equal(t, sdui.Empty(""), node(t, got))
	assert.Len(t, s.Get(ws), 1)
	assert.Empty(t, s.Get("prj_other"))
}

func TestDropWorkspaceRemovesSlotsAndNotifies(t *testing.T) {
	s := internalsdui.NewStore()
	_, _ = s.Render(t.Context(), ws, "a.main", "a", sdui.Empty("x"))
	_, _ = s.Render(t.Context(), "prj_other", "a.main", "a", sdui.Empty("x"))
	sub, _ := s.Subscribe(ws)
	t.Cleanup(sub.Close)
	recv(t, sub)
	s.DropWorkspace(ws)
	got := recv(t, sub)
	assert.Equal(t, "a.main", got.Slot)
	assert.EqualValues(t, 2, got.Rev)
	assert.Equal(t, sdui.Empty(""), node(t, got))
	assert.Empty(t, s.Get(ws))
	assert.Len(t, s.Get("prj_other"), 1)
}

func TestRenderAfterDropRejected(t *testing.T) {
	s := internalsdui.NewStore()
	s.DropWorkspace(ws)
	_, err := s.Render(t.Context(), ws, "a.main", "a", sdui.Empty("x"))
	assert.ErrorIs(t, err, internalsdui.ErrUnknownWorkspace)
}

func TestUndrainedSubscriberKeepsLatestViewPerSlot(t *testing.T) {
	s := internalsdui.NewStore()
	sub, _ := s.Subscribe(ws)
	t.Cleanup(sub.Close)
	for i := range 200 {
		_, _ = s.Render(t.Context(), ws, "a.main", "a", sdui.Empty(strconv.Itoa(i)))
		_, _ = s.Render(t.Context(), ws, "a.sidebar", "a", sdui.Empty(strconv.Itoa(i)))
	}
	views := recvAll(t, sub)
	require.Len(t, views, 2)
	assert.Equal(t, []string{"a.main", "a.sidebar"}, []string{views[0].Slot, views[1].Slot})
	assert.EqualValues(t, 200, views[1].Rev)
	assert.Equal(t, "199", node(t, views[1]).Props["text"])
}

func TestCloseIsIdempotentAndEndsSubscription(t *testing.T) {
	s := internalsdui.NewStore()
	_, _ = s.Render(t.Context(), ws, "a.main", "a", sdui.Empty("x"))
	sub, _ := s.Subscribe(ws)
	sub.Close()
	sub.Close()
	for range sub.Ready() {
	}
	_, ok := sub.Take()
	assert.False(t, ok)
}

func TestSectionsOrderOwnerAndSlots(t *testing.T) {
	sec := internalsdui.NewSections([]internalsdui.Section{
		{SectionDef: internalsdui.SectionDef{ID: "b", Title: "B", Order: 1}, Plugin: "pb"},
		{SectionDef: internalsdui.SectionDef{ID: "a", Title: "A", Order: 1}, Plugin: "pa"},
		{SectionDef: internalsdui.SectionDef{ID: "z", Title: "Z", Order: 0}, Plugin: "pz"},
	})
	var ids []string
	for _, s := range sec.List() {
		ids = append(ids, s.ID)
	}
	assert.Equal(t, []string{"z", "a", "b"}, ids)
	owner, ok := sec.Owner("a")
	assert.True(t, ok)
	assert.Equal(t, "pa", owner)
	_, ok = sec.Owner("nope")
	assert.False(t, ok)

	section, ok := internalsdui.SlotSection("a.sidebar")
	assert.True(t, ok)
	assert.Equal(t, "a", section)
	_, ok = internalsdui.SlotSection("a.footer")
	assert.False(t, ok)
}

func TestSectionsKeepOnlyValidHosts(t *testing.T) {
	sec := internalsdui.NewSections([]internalsdui.Section{
		{SectionDef: internalsdui.SectionDef{ID: "code"}, Plugin: "pc"},
		{SectionDef: internalsdui.SectionDef{ID: "git", Host: "code"}, Plugin: "pg"},
		{SectionDef: internalsdui.SectionDef{ID: "sub", Host: "git"}, Plugin: "ps"},
		{SectionDef: internalsdui.SectionDef{ID: "lost", Host: "nope"}, Plugin: "pl"},
		{SectionDef: internalsdui.SectionDef{ID: "late", Host: "lost"}, Plugin: "pt"},
		{SectionDef: internalsdui.SectionDef{ID: "app", Scope: internalsdui.ScopeApp, Host: "code"}, Plugin: "pa"},
	})
	hosts := map[string]string{}
	for _, s := range sec.List() {
		hosts[s.ID] = s.Host
	}
	assert.Equal(t, map[string]string{"code": "", "git": "code", "sub": "", "lost": "", "late": "lost", "app": ""}, hosts)
}

func TestSectionsRailOffKeepsExtraSlots(t *testing.T) {
	sec := internalsdui.NewSections([]internalsdui.Section{
		{SectionDef: internalsdui.SectionDef{ID: "docs", Slots: []string{"popup"}, Rail: new(false), Sidebar: new(false)}, Plugin: "pd"},
		{SectionDef: internalsdui.SectionDef{ID: "code", Rail: new(true), Sidebar: new(true)}, Plugin: "pc"},
	})
	rails, sidebars := map[string]*bool{}, map[string]*bool{}
	for _, s := range sec.List() {
		rails[s.ID], sidebars[s.ID] = s.Rail, s.Sidebar
	}
	assert.Equal(t, map[string]*bool{"docs": new(false), "code": nil}, rails)
	assert.Equal(t, map[string]*bool{"docs": new(false), "code": nil}, sidebars)
	section, ok := sec.SlotSection("docs.popup")
	assert.True(t, ok)
	assert.Equal(t, "docs", section)
}

func recv(t *testing.T, sub *internalsdui.Subscription) internalsdui.SlotView {
	t.Helper()
	views := recvAll(t, sub)
	require.Len(t, views, 1)
	return views[0]
}

func recvAll(t *testing.T, sub *internalsdui.Subscription) []internalsdui.SlotView {
	t.Helper()
	select {
	case <-sub.Ready():
		views, ok := sub.Take()
		require.True(t, ok, "subscription closed")
		return views
	case <-time.After(testutil.Timeout(2 * time.Second)):
		t.Fatal("no view within 2s")
		return nil
	}
}

func node(t *testing.T, v internalsdui.SlotView) sdui.Node {
	t.Helper()
	n, err := v.Node()
	require.NoError(t, err)
	return n
}

func TestSlotViewAppendJSONMatchesMarshal(t *testing.T) {
	view := internalsdui.SlotView{WorkspaceID: "prj_\"1", Slot: "a.main", Owner: "a<b>", Rev: 42, Tree: json.RawMessage(`{"type":"empty","props":{"text":"<&>"}}`)}
	want, err := json.Marshal(view)
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(view.AppendJSON([]byte("x"))[1:]))
}

func TestStoreRenderJSONKeepsCompactedBytes(t *testing.T) {
	s := internalsdui.NewStore()
	for _, tree := range []string{`{"type":"marquee"}`, `{"type":"empty","type":"marquee"}`, `{"Type":"empty"}`, `{"type":"empty","extra":1}`, "{\"type\":\"empty\",\"props\":{\"text\":\"\xff\"}}"} {
		_, err := s.RenderJSON(t.Context(), ws, "a.main", "a", json.RawMessage(tree))
		require.ErrorIs(t, err, internalsdui.ErrInvalidTree, tree)
	}

	_, err := s.RenderJSON(t.Context(), ws, "a.main", "a", json.RawMessage("{\"type\": \"empty\",\n \"props\": {\"text\": \"<&>\"}}"))
	require.NoError(t, err)
	assert.Equal(t, `{"type":"empty","props":{"text":"<&>"}}`, string(s.Get(ws)[0].Tree))
}

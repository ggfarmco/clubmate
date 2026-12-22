package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

type fakeReviewer struct {
	mu       sync.Mutex
	entries  []reviewEntry
	comments []editorapi.ReviewComment
	layouts  []string
	opened   []reviewOpenArgs
	filters  *reviewFilters
	metas    []reviewMeta
	tabs     []reviewTab
	tab      int
	reads    int
	readErr  error
	closed   []int
}

func (f *fakeReviewer) reviewFilters(int) (reviewFilters, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.filters == nil {
		return reviewFilters{Code: reviewFilter{Shown: true}, Reviewed: reviewFilter{Shown: true}}, nil
	}
	return *f.filters, nil
}

func (f *fakeReviewer) reviewMeta(_ int, m reviewMeta) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.metas = append(f.metas, m)
	return nil
}

func (f *fakeReviewer) reviewList() ([]reviewTab, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.tabs), nil
}

func (f *fakeReviewer) reviewOpen(o reviewOpenArgs) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, o)
	f.tab++
	return f.tab, nil
}

func (f *fakeReviewer) reviewInfo(int) (reviewInfo, error) {
	return reviewInfo{Labels: reviewLabels{Left: "main", Right: "Working tree"}, Editable: true}, nil
}

func (f *fakeReviewer) reviewEntries(int) ([]reviewEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.entries), nil
}

func (f *fakeReviewer) readComments(string) ([]editorapi.ReviewComment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return slices.Clone(f.comments), f.readErr
}

func (f *fakeReviewer) lastMeta() reviewMeta {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.metas[len(f.metas)-1]
}

func (f *fakeReviewer) reviewFocus(int) error { return nil }

func (f *fakeReviewer) reviewClose(tab int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, tab)
	return nil
}

func (f *fakeReviewer) reviewLayout(_ int, layout string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.layouts = append(f.layouts, layout)
	return nil
}

type fakeHost struct {
	mu       sync.Mutex
	views    map[string]sdui.Node
	payloads []editorapi.Review
	current  []editorapi.CurrentReview
	store    map[string][]byte
	sessions []agentsapi.Session
	sent     []editorapi.SendReviewArgs

	cardSent       []factoryapi.SendReviewArgs
	sessionQueries int
}

func (f *fakeHost) RunCommand(_ context.Context, id, _ string, args any, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var res any
	switch id {
	case sessionsCmd:
		f.sessionQueries++
		res = f.sessions
	case cardSendCmd:
		f.cardSent = append(f.cardSent, args.(factoryapi.SendReviewArgs))
		res = cardSendResult{Moved: true}
	case sendReviewCmd:
		a := args.(editorapi.SendReviewArgs)
		f.sent = append(f.sent, a)
		res = editorapi.SendReviewResult{Session: cmp.Or(a.Session, "agt_made")}
	default:
		return fmt.Errorf("unexpected command %s", id)
	}
	b, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func (f *fakeHost) StorageGet(_ context.Context, key string, out any) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.store[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, out)
}

func (f *fakeHost) StorageSet(_ context.Context, key string, v any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.store == nil {
		f.store = map[string][]byte{}
	}
	b, err := json.Marshal(v)
	f.store[key] = b
	return err
}

func (f *fakeHost) StorageList(_ context.Context, prefix string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keys []string
	for k := range f.store {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (f *fakeHost) StorageDelete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.store, key)
	return nil
}

func (f *fakeHost) Render(_ context.Context, ws, slot string, n sdui.Node) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.views == nil {
		f.views = map[string]sdui.Node{}
	}
	f.views[ws+"/"+slot] = n
	return 1, nil
}

func (f *fakeHost) Publish(_ context.Context, topic string, payload any) (pluginsdk.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch topic {
	case editorapi.TopicReview:
		f.payloads = append(f.payloads, payload.(editorapi.Review))
	case currentReviewTopic:
		f.current = append(f.current, payload.(editorapi.CurrentReview))
	}
	return pluginsdk.Event{}, nil
}

func (f *fakeHost) view(ws string) sdui.Node {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.views[ws+"/"+reviewSlot]
}

func (f *fakeHost) last() editorapi.Review {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.payloads[len(f.payloads)-1]
}

func newTestApp() *app {
	return &app{reviews: map[string]*review{}, reviewSel: map[string]string{}, reviewLayouts: map[string]string{}, reviewPublished: map[string]editorapi.Review{}, reviewTabs: map[string]editorTab{}, currentSent: map[string]editorapi.CurrentReview{}, reviewWatched: map[*client]bool{}, readComments: func(string) ([]editorapi.ReviewComment, error) { return nil, nil }}
}

func openTestReview(t *testing.T, a *app, h *fakeHost, nv *fakeReviewer) *review {
	t.Helper()
	r := newReview("ws", "/repo", reviewKey{Worktree: "/repo", Base: "main"}, 1, nv, nv.readComments)
	r.Info, _ = nv.reviewInfo(1)
	require.NoError(t, r.refresh(true))
	a.reviewMu.Lock()
	a.addReviewLocked(r)
	a.reviewChangedLocked(context.Background(), h, r)
	a.reviewMu.Unlock()
	return r
}

func TestReviewCurrentPublishedOnTabEnter(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	nv := &fakeReviewer{}
	first := openTestReview(t, a, h, nv)
	second := newReview("ws", "/repo", reviewKey{Worktree: "/repo", Base: "feat"}, 2, nv, nv.readComments)
	a.reviewMu.Lock()
	a.addReviewLocked(second)
	a.reviewMu.Unlock()
	current := func() editorapi.CurrentReview {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.current[len(h.current)-1]
	}
	enter := func(tab int) {
		a.setTab("ws", "/repo", tab, nil)
		a.publishCurrent(t.Context(), h, "ws", "/repo")
	}

	enter(2)
	assert.Equal(t, editorapi.CurrentReview{WorkspaceID: "ws", Worktree: "/repo", ID: second.ID}, current())
	enter(1)
	assert.Equal(t, first.ID, current().ID)
	enter(1)
	assert.Len(t, h.current, 2)
	enter(3)
	assert.Equal(t, editorapi.CurrentReview{WorkspaceID: "ws", Worktree: "/repo"}, current())

	enter(1)
	a.applyReviewEvent(t.Context(), h, "ws", "/repo", nvimEvent{Event: "review", Kind: "closed", Tab: 1})
	assert.Empty(t, current().ID)

	held, exited := &nvimConn{}, &nvimConn{}
	a.setTab("ws", "/repo", 4, exited)
	a.setTab("ws", "/repo", 4, held)
	a.clearTab(t.Context(), h, "ws", "/repo", exited)
	late := newReview("ws", "/repo", reviewKey{Worktree: "/repo", Base: "late"}, 4, nv, nv.readComments)
	a.reviewMu.Lock()
	a.addReviewLocked(late)
	a.reviewChangedLocked(t.Context(), h, late)
	a.reviewMu.Unlock()
	assert.Equal(t, late.ID, current().ID)

	a.clearTab(t.Context(), h, "ws", "/repo", held)
	assert.Empty(t, current().ID)
	sent := len(h.current)
	a.reviewMu.Lock()
	a.reviewChangedLocked(t.Context(), h, late)
	a.reviewMu.Unlock()
	assert.Len(t, h.current, sent)
}

func TestReviewKeepsCommentsWhenNrevFails(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	nv := &fakeReviewer{comments: []editorapi.ReviewComment{{ID: 1, Status: "open"}}}
	openTestReview(t, a, h, nv)
	nv.comments, nv.readErr = nil, errors.New("nrev list: exit status 1")
	a.syncReviews(t.Context(), h, "ws")
	assert.Equal(t, 1, h.last().Open)
}

func findNode(n sdui.Node, id string) (sdui.Node, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if got, ok := findNode(c, id); ok {
			return got, true
		}
	}
	return sdui.Node{}, false
}

func TestReviewOpenInAnotherWorkspaceMovesIt(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	first, second := &fakeReviewer{}, &fakeReviewer{tab: 4}
	req := openReviewReq{Key: reviewKey{Worktree: "/repo", Base: "main"}, BaseRev: "abc1234", Left: "main"}
	old, err := a.startReview(t.Context(), h, "a", "/repo", first, req)
	require.NoError(t, err)
	moved, err := a.startReview(t.Context(), h, "b", "/repo", second, req)
	require.NoError(t, err)
	assert.Equal(t, []int{old.Tab}, first.closed)
	assert.Equal(t, old.ID, moved.ID)
	assert.Empty(t, a.workspaceReviewsLocked("a"))
	assert.Equal(t, []*review{moved}, a.workspaceReviewsLocked("b"))
	assert.Contains(t, h.payloads, editorapi.Review{WorkspaceID: "a", ID: old.ID, Worktree: "/repo", Base: "main", Closed: true})
	assert.Equal(t, editorapi.Review{WorkspaceID: "b", ID: old.ID, Worktree: "/repo", Base: "main"}, h.last())
}

func TestReviewAdoptsOpenTabsAfterRestart(t *testing.T) {
	a := newTestApp()
	h := &fakeHost{sessions: []agentsapi.Session{{ID: "agt_1", Worktree: "/repo", Title: "First", Status: "idle"}}}
	nv := &fakeReviewer{entries: []reviewEntry{{Path: "a.go", Kind: "modified", Category: "code"}}}
	req := openReviewReq{Key: reviewKey{Worktree: "/repo", Base: "main"}, BaseRev: "abc1234", Left: "main", Opener: "agt_1", OpenerTitle: "First"}
	first, err := a.startReview(t.Context(), h, "ws", "/repo", nv, req)
	require.NoError(t, err)
	nv.tabs = []reviewTab{{Tab: first.Tab, Layout: layoutInline, Host: nv.opened[0].Host}, {Tab: 9}}

	restarted := newTestApp()
	restarted.adoptReviews(t.Context(), h, "other", "/other", &fakeReviewer{tabs: nv.tabs[:1]})
	adopted, err := restarted.startReview(t.Context(), h, "ws", "/repo", nv, openReviewReq{Key: req.Key, BaseRev: req.BaseRev, Left: req.Left})
	require.NoError(t, err)
	assert.Len(t, nv.opened, 1)
	assert.Equal(t, first.Tab, adopted.Tab)
	assert.Equal(t, "agt_1", h.last().Opener)

	listed := newTestApp()
	listed.adoptReviews(t.Context(), h, "ws", "/repo", nv)
	assert.Equal(t, layoutInline, listed.reviewLayouts["ws"])
	assert.Len(t, listed.reviews, 1)
}

func TestReviewAdoptClosesTabOwnedByAnotherWorkspace(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	key := reviewKey{Worktree: "/repo", Base: "main"}
	host := reviewTabHost{ID: reviewID(key), Worktree: key.Worktree, Base: key.Base}
	owner, other := &fakeReviewer{tabs: []reviewTab{{Tab: 2, Host: host}}}, &fakeReviewer{tabs: []reviewTab{{Tab: 5, Host: host}}}
	a.adoptReviews(t.Context(), h, "a", "/repo", owner)
	a.adoptReviews(t.Context(), h, "b", "/repo", other)
	assert.Equal(t, []int{5}, other.closed)
	assert.Empty(t, owner.closed)
	assert.Same(t, owner, a.reviews[host.ID].nv)
	reconnected := &fakeReviewer{tabs: owner.tabs}
	a.adoptReviews(t.Context(), h, "a", "/repo", reconnected)
	assert.Empty(t, reconnected.closed)
}

func TestReviewRestoresSentAfterReopen(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	nv := &fakeReviewer{}
	req := openReviewReq{Key: reviewKey{Worktree: "/repo", Base: "main", Head: "feat"}, BaseRev: "main", Opener: "agt_1", OpenerTitle: "Coder"}
	r, err := a.openReviewLocked(t.Context(), h, "ws", "/repo", nv, req)
	require.NoError(t, err)
	r.Recipient, r.Sent = "agt_1", 3
	a.persistReview(t.Context(), h, r)
	a.applyReviewEvent(t.Context(), h, "ws", "/repo", nvimEvent{Event: "review", Kind: "closed", Tab: r.Tab})
	again, err := a.openReviewLocked(t.Context(), h, "ws", "/repo", nv, openReviewReq{Key: req.Key, BaseRev: "main"})
	require.NoError(t, err)
	assert.NotSame(t, r, again)
	assert.Equal(t, []any{"agt_1", "Coder", "agt_1", 3}, []any{again.Opener, again.OpenerTitle, again.Recipient, again.Sent})
	assert.Equal(t, 3, h.last().Sent)
}

func TestReviewReopenSkipsStateOlderThan30Days(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	nv := &fakeReviewer{}
	key := reviewKey{Worktree: "/repo", Base: "main", Head: "feat"}
	r, err := a.openReviewLocked(t.Context(), h, "ws", "/repo", nv, openReviewReq{Key: key, BaseRev: "main"})
	require.NoError(t, err)
	a.applyReviewEvent(t.Context(), h, "ws", "/repo", nvimEvent{Event: "review", Kind: "closed", Tab: r.Tab})
	require.NoError(t, h.StorageSet(t.Context(), reviewStorePrefix+r.ID, reviewState{Opener: "agt_1", Sent: 3, At: time.Now().Add(-31 * 24 * time.Hour)}))
	again, err := a.openReviewLocked(t.Context(), h, "ws", "/repo", nv, openReviewReq{Key: key, BaseRev: "main"})
	require.NoError(t, err)
	assert.Equal(t, []any{"", 0}, []any{again.Opener, again.Sent})
}

func TestPruneReviewsDropsStaleAndGone(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	now := time.Now()
	live := t.TempDir()
	put := func(id string, st reviewState) {
		require.NoError(t, h.StorageSet(t.Context(), reviewStorePrefix+id, st))
	}
	put("stale", reviewState{Worktree: live, Sent: 1, At: now.Add(-31 * 24 * time.Hour)})
	put("gone", reviewState{Worktree: filepath.Join(live, "removed"), Sent: 1, At: now})
	put("fresh", reviewState{Worktree: live, Sent: 2, At: now.Add(-29 * 24 * time.Hour)})
	put("legacy", reviewState{Sent: 3})
	a.pruneReviews(t.Context(), h, now)
	keys, err := h.StorageList(t.Context(), reviewStorePrefix)
	require.NoError(t, err)
	assert.Equal(t, []string{reviewStorePrefix + "fresh", reviewStorePrefix + "legacy"}, keys)
	var legacy reviewState
	_, err = h.StorageGet(t.Context(), reviewStorePrefix+"legacy", &legacy)
	require.NoError(t, err)
	assert.Equal(t, []any{3, true}, []any{legacy.Sent, legacy.At.Equal(now)})
	a.pruneReviews(t.Context(), h, now.Add(31*24*time.Hour))
	keys, err = h.StorageList(t.Context(), reviewStorePrefix)
	require.NoError(t, err)
	assert.Empty(t, keys)
}

type lockProbeStore struct {
	*fakeHost
	a        *app
	unlocked int
}

func (s *lockProbeStore) StorageGet(ctx context.Context, key string, out any) (bool, error) {
	if s.a.reviewMu.TryLock() {
		s.unlocked++
		s.a.reviewMu.Unlock()
	}
	return s.fakeHost.StorageGet(ctx, key, out)
}

func TestPruneReviewsHoldsTheReviewLock(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	require.NoError(t, h.StorageSet(t.Context(), reviewStorePrefix+"legacy", reviewState{Sent: 1}))
	probe := &lockProbeStore{fakeHost: h, a: a}
	a.pruneReviews(t.Context(), probe, time.Now())
	assert.Equal(t, 0, probe.unlocked)
}

func TestReviewDBChangesCoalesce(t *testing.T) {
	a, h := newTestApp(), &fakeHost{}
	a.reviewDBDelay = 50 * time.Millisecond
	nv := &fakeReviewer{entries: []reviewEntry{{Path: "a.go", Kind: "modified", Category: "code"}}}
	openTestReview(t, a, h, nv)
	reads := func() int {
		nv.mu.Lock()
		defer nv.mu.Unlock()
		return nv.reads
	}
	base := reads()
	for range 3 {
		a.scheduleReviewDB(h, "ws")
	}
	assert.Equal(t, base, reads())
	testutil.Eventually(t, func() bool { return reads() == base+1 }, time.Second)
	testutil.Never(t, func() bool { return reads() > base+1 }, 250*time.Millisecond)
}

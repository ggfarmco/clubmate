package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/boardserver"
	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/sdui"
)

type teamEnv struct {
	*pullEnv
	srv  *boardserver.Server
	dir  string
	web  *httptest.Server
	link *brokenLink
	team teamServer
	fast feedPace
	asks atomic.Int32
	clk  *syncClock
	ui   *fakeUI
}

type brokenLink struct {
	next http.Handler

	mu    sync.Mutex
	calls []string
	held  map[string]chan struct{}
	lose  func(method string, n int) bool

	refuse func(method string) bool
}

func (l *brokenLink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var call boardwire.Call
	_ = json.Unmarshal(raw, &call)
	if r.URL.Path == boardwire.PathJoin {
		call.Method = r.URL.Path
	}
	l.mu.Lock()
	n := 0
	if call.Method != "" {
		l.calls = append(l.calls, call.Method)
		for _, m := range l.calls {
			if m == call.Method {
				n++
			}
		}
	}
	held, lose, next := l.held[call.Method], l.lose, l.next
	refused := l.refuse != nil && l.refuse(call.Method)
	l.mu.Unlock()
	if refused {
		panic(http.ErrAbortHandler)
	}
	if held != nil {
		select {
		case <-held:
		case <-r.Context().Done():
			return
		}
	}
	if lose == nil || !lose(call.Method, n) {
		next.ServeHTTP(w, r)
		return
	}
	next.ServeHTTP(httptest.NewRecorder(), r)
	panic(http.ErrAbortHandler)
}

func (l *brokenLink) hold(method string) (release func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch := make(chan struct{})
	l.held[method] = ch
	return sync.OnceFunc(func() {
		l.mu.Lock()
		delete(l.held, method)
		l.mu.Unlock()
		close(ch)
	})
}

func (l *brokenLink) count(method string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, m := range l.calls {
		if m == method {
			n++
		}
	}
	return n
}

func (k *memKV) copy() *memKV {
	k.mu.Lock()
	defer k.mu.Unlock()
	return &memKV{data: maps.Clone(k.data)}
}

func newTeamEnv(t *testing.T) *teamEnv {
	t.Setenv("CLUBMATE_TEST_MODE", "1")
	t.Setenv("CLUBMATE_PLUGIN_STATE_DIR", t.TempDir())
	dir := filepath.Join(t.TempDir(), "server")
	srv, err := boardserver.Open(boardserver.Config{Dir: dir, URL: "https://boards.example.com"})
	require.NoError(t, err)
	link := &brokenLink{next: srv.Handler(), held: map[string]chan struct{}{}}
	web := httptest.NewUnstartedServer(link)
	web.Config.ErrorLog = nil
	web.Start()
	t.Cleanup(func() {
		require.NoError(t, srv.Close())
		web.CloseClientConnections()
		web.Close()
	})
	e := &teamEnv{
		pullEnv: &pullEnv{t: t, kv: newMemKV(), fx: newFakeExecutor(), host: &fakeHost{pages: map[string]string{}, dots: map[string]int{}}},
		srv:     srv, dir: dir, web: web, link: link, clk: &syncClock{at: time.Now()}, ui: &fakeUI{trees: map[string]sdui.Node{}},
		fast: feedPace{delay: time.Millisecond, ping: 50 * time.Millisecond, docs: time.Hour, first: 2 * time.Millisecond, most: 20 * time.Millisecond, records: batchRecords},
	}
	e.a = e.open(e.kv, "mac-1", e.fx)
	e.team = e.connect(e.a)
	return e
}

func (e *teamEnv) open(kv storage, mac string, fx *fakeExecutor) *app {
	return e.openWith(kv, mac, fx, e.host, e.ui)
}

func (e *teamEnv) openWith(kv storage, mac string, fx *fakeExecutor, host *fakeHost, ui *fakeUI) *app {
	a := newTestAppOn(e.t, kv, e.clk.now)
	a.engines.platformID = func(context.Context) (string, error) {
		e.asks.Add(1)
		return mac, nil
	}
	a.engines.name = func(context.Context) string { return "MacBook " + mac }
	a.engines.awake = func() time.Duration { return 0 }
	a.feeds.pace = e.fast
	a.feeds.home = "/Users/me"
	a.links.pace = viewPace{poll: 50 * time.Millisecond, ask: 5 * time.Millisecond, gap: time.Millisecond, large: time.Hour, fetch: 8 * time.Second}
	a.wire(fx, host)
	a.uiHost = ui
	e.t.Cleanup(a.stopWork)
	a.startLoop()
	return a
}

func (e *teamEnv) reopen(mac string) {
	e.a.stopWork()
	e.fx = newFakeExecutor()
	e.a = e.open(e.kv, mac, e.fx)
}

func (e *teamEnv) connect(a *app) teamServer {
	t := e.t
	host, err := e.srv.HostLink(t.Context())
	require.NoError(t, err)
	inv, err := boardwire.ParseInvite(host)
	require.NoError(t, err)
	client, err := newBoardClient(e.web.URL, nil)
	require.NoError(t, err)
	key, err := a.teams.deviceKey(t.Context(), client.server)
	require.NoError(t, err)
	public := key.Public().(ed25519.PublicKey)
	got, err := client.join(t.Context(), boardwire.JoinArgs{Code: inv.Code, Host: true, Name: "Nori", Kind: boardwire.DeviceMac, Device: "MacBook", Key: public})
	require.NoError(t, err)
	team := teamServer{URL: client.server, Person: got.Person, Name: "Nori", Device: got.Device, Host: true, Public: public}
	require.NoError(t, a.teams.connect(t.Context(), team, got.Token))
	return team
}

func (e *teamEnv) share(b Board) boardShare {
	require.NoError(e.t, e.a.shareStart(e.t.Context(), testWS, b.ID, e.team, nil))
	return e.live(b.ID)
}

func (e *teamEnv) live(board string) boardShare {
	e.t.Helper()
	var sh boardShare
	testutil.Eventually(e.t, func() bool {
		sh, _ = e.a.store.share(testWS, board)
		return sh.Phase == phaseLive && len(sh.Sending) == 0 && e.same(board)
	}, waitFor)
	return sh
}

func (e *teamEnv) there(board string) map[string]string {
	sh, ok := e.a.store.share(testWS, board)
	if !ok {
		return nil
	}
	client, err := e.a.teams.client(e.t.Context(), sh.Server, board)
	require.NoError(e.t, err)
	var out boardwire.ManifestReply
	if err := client.call(e.t.Context(), boardwire.MethodManifest, board, boardwire.EngineArgs{Engine: sh.Engine}, &out); err != nil {
		return nil
	}
	return out.Records
}

func (e *teamEnv) here(board string) map[string]string {
	sh, _ := e.a.store.share(testWS, board)
	out, err := (&boardFeed{a: e.a, ws: testWS, board: board}).outgoing(e.t.Context(), sh)
	require.NoError(e.t, err)
	all, err := e.a.boardRecords(e.t.Context(), out)
	require.NoError(e.t, err)
	hashes := map[string]string{}
	for _, r := range all.records {
		hashes[r.Key] = r.Hash
	}
	return hashes
}

func (e *teamEnv) same(board string) bool {
	return maps.Equal(e.here(board), e.there(board))
}

func (e *teamEnv) post(card, text string) {
	_, err := e.a.tl.append(e.t.Context(), testWS, card, Entry{Kind: entryPost, By: userLocal, Text: text})
	require.NoError(e.t, err)
}

func (e *teamEnv) sleep(d time.Duration) { e.clk.advance(d) }

func (e *teamEnv) quiet(fx *fakeExecutor) {
	e.t.Helper()
	fx.Set(func(f *fakeExecutor) {
		require.Empty(e.t, f.Starts)
		require.Empty(e.t, f.Delivers)
		require.Empty(e.t, f.Reopens)
		require.Empty(e.t, f.Lands)
		require.Empty(e.t, f.Answers)
		require.Empty(e.t, f.Stops)
	})
}

func (f *fakeExecutor) busy() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.Starts)+len(f.Delivers)+len(f.Reopens)+len(f.Lands)+len(f.Answers)+len(f.Stops) > 0
}

type dyingKV struct {
	*memKV
	mu   sync.Mutex
	left int
	dead bool
}

func (k *dyingKV) spend() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.left == 0 {
		k.dead = true
		return errors.New("the Mac lost its power")
	}
	k.left--
	return nil
}

func (k *dyingKV) died() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.dead
}

func (k *dyingKV) StorageSet(ctx context.Context, key string, v any) error {
	if err := k.spend(); err != nil {
		return err
	}
	return k.memKV.StorageSet(ctx, key, v)
}

func (k *dyingKV) StorageDelete(ctx context.Context, key string) error {
	if err := k.spend(); err != nil {
		return err
	}
	return k.memKV.StorageDelete(ctx, key)
}

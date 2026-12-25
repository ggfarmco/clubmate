package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func openEvents(t *testing.T, base, token string) (*http.Response, *bufio.Reader) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/v1/events", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { res.Body.Close() })
	require.Equal(t, http.StatusOK, res.StatusCode)
	return res, bufio.NewReader(res.Body)
}

func streamID(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	data, ok := strings.CutPrefix(frame(t, r), "event: stream\ndata: ")
	require.True(t, ok)
	var out streamFrame
	require.NoError(t, json.Unmarshal([]byte(data), &out))
	return out.ID
}

func frame(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	var lines []string
	for {
		line, err := r.ReadString('\n')
		require.NoError(t, err)
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			return strings.Join(lines, "\n")
		}
		lines = append(lines, line)
	}
}

func (b *fakeBackend) uiCalls() ([]pluginsdk.UISubscribe, []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.subs), slices.Clone(b.unsubs)
}

func (f *fixture) watchStream(t *testing.T, token, ws string, slots ...string) *bufio.Reader {
	t.Helper()
	_, r := openEvents(t, f.ts.URL, token)
	frame(t, r)
	f.call(t, token, "uiWatch", map[string]any{"stream": streamID(t, r), "workspace": ws, "slots": slots})
	return r
}

func TestTwoPhonesGetTheirOwnTrees(t *testing.T) {
	f := newFixture(t)
	iphone, ipad := f.watchStream(t, f.pair(t, "iphone"), "prj_1", "factory.main"), f.watchStream(t, f.pair(t, "ipad"), "prj_1", "factory.main")
	subs, _ := f.backend.uiCalls()
	require.Equal(t, []pluginsdk.UISubscribe{{WorkspaceID: "prj_1", Viewer: "iphone", Presence: true}, {WorkspaceID: "prj_1", Viewer: "ipad", Presence: true}}, subs)

	send := func(sub, text string, rev int64) {
		f.srv.uiUpdated(pluginsdk.UIUpdate{Subscription: sub, View: pluginsdk.SlotView{WorkspaceID: "prj_1", Slot: "factory.main", Rev: rev, Tree: json.RawMessage(text)}})
	}
	send("uisub_1", `"iphone page"`, 1)
	send("uisub_2", `"ipad page"`, 2)
	assert.Contains(t, frame(t, iphone), "iphone page")
	assert.Contains(t, frame(t, ipad), "ipad page")
	send("uisub_1", `null`, 3)
	assert.Contains(t, frame(t, iphone), `"tree":{"type":"empty"`)
}

func TestPhoneThatGoesDuringItsSubscribeLeavesNone(t *testing.T) {
	was := openWait
	t.Cleanup(func() { openWait = was })
	for _, wait := range []time.Duration{time.Minute, 20 * time.Millisecond} {
		openWait = wait
		f := newFixture(t)
		f.pair(t, "iphone")
		f.backend.subEntered, f.backend.subRelease = make(chan struct{}, 1), make(chan error)
		d := f.srv.devices.list()[0]
		st, ok := f.srv.hub.open(d, "", false, func() bool { return true })
		require.True(t, ok)
		ctx, cancel := context.WithCancel(t.Context())
		watched := make(chan error, 1)
		go func() {
			watched <- f.srv.uiWatch(ctx, d, uiWatchRequest{Stream: st.id, Workspace: "prj_1", Slots: []string{"factory.main"}})
		}()
		<-f.backend.subEntered
		assert.False(t, f.srv.hub.watchedBy(d, "prj_1", "factory.main"))
		cancel()
		if wait < time.Minute {
			require.ErrorIs(t, <-watched, errOpenLate)
			assert.False(t, f.srv.hub.watchedBy(d, "prj_1", "factory.main"))
		}
		closed := make(chan struct{})
		go func() {
			f.srv.closeStream(ctx, st)
			close(closed)
		}()
		f.backend.subRelease <- nil
		<-closed
		testutil.Eventually(t, func() bool {
			_, gone := f.backend.uiCalls()
			return slices.Equal(gone, []string{"uisub_1"})
		}, 2*time.Second)
		_, held := f.srv.hub.space(spaceKey{"prj_1", "iphone"})
		assert.False(t, held)
	}
}

func TestPairingAgainReplacesTheOldOne(t *testing.T) {
	f := newFixture(t)
	old := f.pair(t, "iphone")
	d := f.srv.devices.list()[0]
	st, ok := f.srv.hub.open(d, "", false, func() bool { return true })
	require.True(t, ok)
	require.NoError(t, f.srv.uiWatch(t.Context(), d, uiWatchRequest{Stream: st.id, Workspace: "prj_1", Slots: []string{"factory.main"}}))
	render := func(sub, text string, rev int64) {
		f.srv.uiUpdated(pluginsdk.UIUpdate{Subscription: sub, View: pluginsdk.SlotView{WorkspaceID: "prj_1", Slot: "factory.main", Rev: rev, Tree: json.RawMessage(text)}})
	}
	render("uisub_1", `"old"`, 1)
	tap := func(token string) (int, reply) {
		return f.call(t, token, "uiEvent", map[string]any{"workspace": "prj_1", "slot": "factory.main", "nodeId": "n", "action": "open"})
	}
	numbers := func() []int64 {
		f.backend.mu.Lock()
		defer f.backend.mu.Unlock()
		var out []int64
		for _, ev := range f.backend.uiEvents {
			out = append(out, ev.Pairing)
		}
		return out
	}

	f.backend.pairErr = errors.New("the core is late")
	code, _, _ := f.srv.pairing.issueWithTicket()
	res := f.post(t, "/v1/pair", "", pairRequest{Code: code, Device: deviceInfo{ID: "iphone", Name: "iPhone", Model: "iPhone"}})
	res.Body.Close()
	assert.Equal(t, http.StatusInternalServerError, res.StatusCode)
	tap(old)
	assert.Equal(t, []int64{2}, numbers())

	f.backend.pairErr = nil
	again := f.pair(t, "iphone")
	_, early := tap(again)
	assert.Equal(t, codeNotAllowed, early.Error.Code)
	d = f.srv.devices.list()[0]
	st, ok = f.srv.hub.open(d, "", false, func() bool { return true })
	require.True(t, ok)
	f.backend.subEntered, f.backend.subRelease = make(chan struct{}, 1), make(chan error)
	watched := make(chan error, 1)
	watch := func() {
		watched <- f.srv.uiWatch(t.Context(), d, uiWatchRequest{Stream: st.id, Workspace: "prj_1", Slots: []string{"factory.main"}})
	}
	nothingOld := func(rev int64) {
		t.Helper()
		f.srv.hub.resend(spaceKey{"prj_1", "iphone"}, []string{"factory.main"})
		render("uisub_1", `"old"`, rev)
		assert.Empty(t, st.ui.take())
		_, early := tap(again)
		assert.Equal(t, codeNotAllowed, early.Error.Code)
	}
	for rev, answer := range []error{errors.New("the core is busy"), nil} {
		go watch()
		<-f.backend.subEntered
		nothingOld(int64(2*rev + 2))
		f.backend.subRelease <- answer
		require.ErrorIs(t, <-watched, answer)
		if answer != nil {
			nothingOld(int64(2*rev + 3))
		}
	}
	f.backend.subRelease = nil
	render("uisub_2", `"new"`, 1)
	assert.Len(t, st.ui.take(), 1)
	tap(again)
	require.NoError(t, f.srv.revoke(t.Context(), "iphone"))
	last := f.pair(t, "iphone")
	f.watchStream(t, last, "prj_1", "factory.main")
	tap(last)
	assert.Equal(t, []int64{2, 3, 4}, numbers())
	subs, _ := f.backend.uiCalls()
	assert.Len(t, subs, 3)
}

func TestRevokeOfAPhoneEndsBeforeItIsPairedAgain(t *testing.T) {
	f := newFixture(t)
	pair := func() int {
		code, _, _ := f.srv.pairing.issueWithTicket()
		res := f.post(t, "/v1/pair", "", pairRequest{Code: code, Device: deviceInfo{ID: "iphone", Name: "iPhone", Model: "iPhone"}})
		res.Body.Close()
		return res.StatusCode
	}
	revoke := func() error { return f.srv.revoke(t.Context(), "iphone") }
	restarted := func() []device {
		devices := newDeviceStore(f.kv, f.clock.Now)
		require.NoError(t, devices.load(t.Context()))
		return devices.list()
	}
	marks := func() []string {
		keys, err := f.kv.StorageList(t.Context(), forgetPrefix)
		require.NoError(t, err)
		return keys
	}

	require.Equal(t, http.StatusOK, pair())
	f.kv.failing = pairingsKey
	assert.Equal(t, http.StatusInternalServerError, pair())
	f.kv.failing = forgetPrefix
	require.Error(t, revoke())
	assert.Len(t, f.srv.devices.list(), 1)
	assert.Len(t, restarted(), 1)

	f.kv.failing = devicePrefix
	require.Error(t, revoke())
	assert.Equal(t, http.StatusInternalServerError, pair())
	assert.Empty(t, f.srv.devices.list())
	assert.Empty(t, restarted())
	f.kv.failing, f.backend.forgetErr = "", errors.New("the core is late")
	assert.Equal(t, http.StatusInternalServerError, pair())
	assert.Len(t, marks(), 1)
	assert.Equal(t, []string{"pair iphone 1"}, f.backend.viewerCalls)

	f.backend.forgetErr = nil
	require.Equal(t, http.StatusOK, pair())
	assert.Empty(t, marks())
	assert.Len(t, restarted(), 1)

	f.backend.forgetHold = make(chan struct{})
	revoked, paired := make(chan error, 1), make(chan int, 1)
	go func() { revoked <- revoke() }()
	<-f.backend.forgetHold
	go func() { paired <- pair() }()
	select {
	case <-paired:
		t.Error("paired before the core forgot the phone")
	case <-time.After(testutil.Timeout(50 * time.Millisecond)):
	}
	f.backend.forgetHold <- struct{}{}
	require.NoError(t, <-revoked)
	assert.Equal(t, http.StatusOK, <-paired)
	assert.Equal(t, []string{"pair iphone 1", "forget iphone 1", "pair iphone 2", "forget iphone 2", "pair iphone 3"}, f.backend.viewerCalls)
}

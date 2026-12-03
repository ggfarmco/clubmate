package main

import (
	"bufio"
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

type fakeUI2 struct {
	mu      sync.Mutex
	opens   []pluginsdk.UIOpen
	closes  []string
	acks    []frameAck
	acts    []uiActCall
	windows []uiWindowCall
	onOpen  func(sub string)
}

type frameAck struct {
	sub string
	rev int64
}

func (b *fakeBackend) UIScreens(context.Context) ([]json.RawMessage, error) {
	return []json.RawMessage{json.RawMessage(`{"id":"cron.jobs","plugin":"cron","scope":"workspace"}`), json.RawMessage(`{"id":"settings.general","plugin":"settings","scope":"app"}`)}, nil
}

func (b *fakeBackend) UIOpen(_ context.Context, p pluginsdk.UIOpen) (string, error) {
	b.ui2.mu.Lock()
	b.ui2.opens = append(b.ui2.opens, p)
	sub, hook := "scr_"+strconv.Itoa(len(b.ui2.opens)), b.ui2.onOpen
	b.ui2.mu.Unlock()
	if hook != nil {
		hook(sub)
	}
	return sub, nil
}

func (b *fakeBackend) UIClose(_ context.Context, sub string) error {
	b.ui2.mu.Lock()
	defer b.ui2.mu.Unlock()
	b.ui2.closes = append(b.ui2.closes, sub)
	return nil
}

func (b *fakeBackend) UIFrameAck(_ context.Context, sub string, rev int64) error {
	b.ui2.mu.Lock()
	defer b.ui2.mu.Unlock()
	b.ui2.acks = append(b.ui2.acks, frameAck{sub: sub, rev: rev})
	return nil
}

func (b *fakeBackend) UIAct(_ context.Context, p uiActCall) (json.RawMessage, error) {
	b.ui2.mu.Lock()
	defer b.ui2.mu.Unlock()
	b.ui2.acts = append(b.ui2.acts, p)
	return json.RawMessage(`{"result":"ok"}`), nil
}

func (b *fakeBackend) UIWindow(_ context.Context, p uiWindowCall) (json.RawMessage, error) {
	b.ui2.mu.Lock()
	defer b.ui2.mu.Unlock()
	b.ui2.windows = append(b.ui2.windows, p)
	return json.RawMessage(`{"more":true}`), nil
}

func (u *fakeUI2) snapshot() fakeUI2 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return fakeUI2{opens: append([]pluginsdk.UIOpen(nil), u.opens...), closes: append([]string(nil), u.closes...), acks: append([]frameAck(nil), u.acks...), acts: append([]uiActCall(nil), u.acts...), windows: append([]uiWindowCall(nil), u.windows...)}
}

func TestOpenSendsFramesOnlyToItsStream(t *testing.T) {
	f := newFixture(t)
	phone, pad := f.pair(t, "phone"), f.pair(t, "ipad")
	_, phoneHello := f.call(t, phone, "hello", helloRequest{App: &phoneApp{Version: "1.3", Build: "1600", UI: &phoneUI{V: 2, Nodes: map[string]int{"list": 1}, Expr: 1}}})
	require.Nil(t, phoneHello.Error)
	phoneStream, phoneID := f.screenStream(t, phone)
	padStream, padID := f.screenStream(t, pad)

	f.openScreen(t, phone, phoneID, "s1")
	f.openScreen(t, pad, padID, "s1")
	f.srv.uiFrame(pluginsdk.UIFrame{Subscription: "scr_1", Frame: json.RawMessage(`{"epoch":"e1","rev":3,"hash":"h","tree":{"type":"list","id":"$"}}`)})
	f.srv.uiFrame(pluginsdk.UIFrame{Subscription: "scr_2", Frame: json.RawMessage(`{"epoch":"e1","rev":5,"same":true}`)})

	assert.Equal(t, `event: ui2`+"\n"+`data: {"sid":"s1","epoch":"e1","rev":3,"hash":"h","tree":{"type":"list","id":"$"}}`, frame(t, phoneStream))
	assert.Equal(t, `event: ui2`+"\n"+`data: {"sid":"s1","epoch":"e1","rev":5,"same":true}`, frame(t, padStream))
	testutil.Eventually(t, func() bool { return len(f.backend.ui2.snapshot().acks) == 2 }, time.Second)
	got := f.backend.ui2.snapshot()
	assert.ElementsMatch(t, []frameAck{{sub: "scr_1", rev: 3}, {sub: "scr_2", rev: 5}}, got.acks)
	assert.Equal(t, pluginsdk.UIOpen{WorkspaceID: "prj_1", Route: "cron.jobs", Params: sdui.Params{"job": "j1"}, Env: phoneEnv, Caps: json.RawMessage(`{"nodes":{"list":1},"expr":1}`), MinInterval: phoneMinInterval}, got.opens[0])
}

func TestFrameThatComesBeforeOpenRepliesIsSentAndStaleOnesAreDropped(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	r, id := f.screenStream(t, token)
	f.backend.ui2.onOpen = func(sub string) {
		f.srv.uiFrame(pluginsdk.UIFrame{Subscription: "scr_closed", Frame: json.RawMessage(`{"epoch":"e1","rev":7}`)})
		f.srv.uiFrame(pluginsdk.UIFrame{Subscription: sub, Frame: json.RawMessage(`{"epoch":"e1","rev":1,"gone":true}`)})
	}

	f.openScreen(t, token, id, "s1")
	f.srv.uiFrame(pluginsdk.UIFrame{Subscription: "scr_late", Frame: json.RawMessage(`{"epoch":"e1","rev":2}`)})

	assert.Equal(t, `event: ui2`+"\n"+`data: {"sid":"s1","epoch":"e1","rev":1,"gone":true}`, frame(t, r))
	f.srv.hub.mu.Lock()
	defer f.srv.hub.mu.Unlock()
	assert.Empty(t, f.srv.hub.orphans.frames)
}

func TestFrameWithoutARevClosesItsScreenWithAnError(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	r, id := f.screenStream(t, token)
	f.openScreen(t, token, id, "s1")

	f.srv.uiFrame(pluginsdk.UIFrame{Subscription: "scr_1", Frame: json.RawMessage(`{"epoch":"e1","same":true}`)})

	assert.Equal(t, `event: ui2`+"\n"+`data: {"sid":"s1","error":"This section could not be shown"}`, frame(t, r))
	got := f.backend.ui2.snapshot()
	assert.Equal(t, []string{"scr_1"}, got.closes)
	assert.Empty(t, got.acks)
}

func TestReplacingAScreenInAnotherWorkspaceAnnouncesBoth(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	_, id := f.screenStream(t, token)
	f.openScreen(t, token, id, "s1")

	args := openArgs(id, "s1", "cron.jobs")
	args["workspace"] = "prj_2"
	_, got := f.call(t, token, "uiOpen", args)

	require.Nil(t, got.Error)
	assert.Equal(t, []contract.RemoteWatching{
		{Workspace: "prj_1", Sections: []string{"cron"}},
		{Workspace: "prj_2", Sections: []string{"cron"}},
		{Workspace: "prj_1", Sections: []string{}},
	}, f.watched.all())
}

func TestOpenRefusesAForeignStream(t *testing.T) {
	f := newFixture(t)
	owner, other := f.pair(t, "phone"), f.pair(t, "ipad")
	_, id := f.screenStream(t, owner)
	tests := []struct {
		name, token, stream string
	}{
		{"unknown stream", owner, "nope"},
		{"another device's stream", other, id},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, got := f.call(t, tt.token, "uiOpen", openArgs(tt.stream, "s1", "cron.jobs"))
			require.NotNil(t, got.Error)
			assert.Equal(t, codeInvalidParams, got.Error.Code)
		})
	}
	assert.Empty(t, f.backend.ui2.snapshot().opens)
}

func TestOpenRefusesAnAppScopeRoute(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	_, id := f.screenStream(t, token)

	_, open := f.call(t, token, "uiOpen", openArgs(id, "s1", "settings.general"))
	_, act := f.call(t, token, "uiAct", map[string]any{"workspace": "prj_1", "route": "settings.general", "action": "save"})

	for _, refused := range []reply{open, act} {
		require.NotNil(t, refused.Error)
		assert.Equal(t, codeNotAllowed, refused.Error.Code)
	}
	got := f.backend.ui2.snapshot()
	assert.Empty(t, got.opens)
	assert.Empty(t, got.acts)
}

func TestOpenRefusesAScreenPastTheStreamAndDeviceLimits(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	_, first := f.screenStream(t, token)
	_, second := f.screenStream(t, token)
	_, third := f.screenStream(t, token)
	for i := range maxStreamScreens {
		f.openScreen(t, token, first, "s"+strconv.Itoa(i))
	}

	_, streamFull := f.call(t, token, "uiOpen", openArgs(first, "extra", "cron.jobs"))
	_, again := f.call(t, token, "uiOpen", openArgs(first, "s0", "cron.jobs"))
	for i := range maxDeviceScreens - maxStreamScreens {
		f.openScreen(t, token, second, "s"+strconv.Itoa(i))
	}
	_, deviceFull := f.call(t, token, "uiOpen", openArgs(third, "s0", "cron.jobs"))
	pad := f.pair(t, "ipad")
	_, padStream := f.screenStream(t, pad)
	_, otherDevice := f.call(t, pad, "uiOpen", openArgs(padStream, "s0", "cron.jobs"))

	for _, refused := range []reply{streamFull, deviceFull} {
		require.NotNil(t, refused.Error)
		assert.Equal(t, codeInvalidParams, refused.Error.Code)
	}
	assert.Nil(t, again.Error)
	assert.Nil(t, otherDevice.Error)
}

func TestStreamCloseClosesItsScreens(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	res, r := f.openEvents(t, token, "")
	frame(t, r)
	id := streamID(t, r)
	f.openScreen(t, token, id, "s1")
	f.openScreen(t, token, id, "s2")

	_, closed := f.call(t, token, "uiClose", map[string]any{"stream": id, "sid": "s1"})
	require.Nil(t, closed.Error)
	assert.Equal(t, []string{"scr_1"}, f.backend.ui2.snapshot().closes)
	res.Body.Close()

	testutil.Eventually(t, func() bool { return len(f.backend.ui2.snapshot().closes) == 2 }, time.Second)
	assert.Equal(t, []string{"scr_1", "scr_2"}, f.backend.ui2.snapshot().closes)
}

func TestWindowGoesToTheScreensSubscription(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	_, id := f.screenStream(t, token)
	f.openScreen(t, token, id, "s1")

	_, got := f.call(t, token, "uiWindow", map[string]any{"stream": id, "sid": "s1", "node": "rows", "before": 20})
	_, unknown := f.call(t, token, "uiWindow", map[string]any{"stream": id, "sid": "s2", "node": "rows", "before": 20})

	assert.JSONEq(t, `{"more":true}`, string(got.Result))
	require.NotNil(t, unknown.Error)
	assert.Equal(t, []uiWindowCall{{Subscription: "scr_1", windowRange: windowRange{Node: "rows", Before: 20}}}, f.backend.ui2.snapshot().windows)
}

func TestActWithARequestIDRunsOnce(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	args := map[string]any{"workspace": "prj_1", "route": "cron.jobs", "params": map[string]string{"job": "j1"}, "action": "run", "requestId": "a1"}

	_, first := f.call(t, token, "uiAct", args)
	_, again := f.call(t, token, "uiAct", args)

	assert.JSONEq(t, `{"result":"ok"}`, string(first.Result))
	assert.JSONEq(t, `{"result":"ok"}`, string(again.Result))
	assert.Equal(t, []uiActCall{{WorkspaceID: "prj_1", Route: "cron.jobs", Params: sdui.Params{"job": "j1"}, Action: "run", RequestID: "a1", Device: "phone"}}, f.backend.ui2.snapshot().acts)
}

func TestSlowStreamGetsTheLatestViewNotEveryFrame(t *testing.T) {
	q := newFrameQueue()
	q.push(screenFrame{sid: "s1", sub: "scr_1", frame: json.RawMessage(`{"rev":1}`)})
	q.push(screenFrame{sid: "s2", sub: "scr_2", frame: json.RawMessage(`{"rev":1}`)})
	q.push(screenFrame{sid: "s1", sub: "scr_3", frame: json.RawMessage(`{"rev":4}`)})

	assert.Equal(t, []screenFrame{
		{sid: "s1", sub: "scr_3", frame: json.RawMessage(`{"rev":4}`)},
		{sid: "s2", sub: "scr_2", frame: json.RawMessage(`{"rev":1}`)},
	}, q.take())
}

func TestHelloKeepsThePhoneUIAndSeesItsChange(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	first := &phoneApp{Version: "1.3", Build: "1600", UI: &phoneUI{V: 2, Nodes: map[string]int{"list": 1}}}
	next := &phoneApp{Version: "1.3", Build: "1600", UI: &phoneUI{V: 2, Nodes: map[string]int{"list": 2}}}

	f.call(t, token, "hello", helloRequest{App: first})
	f.call(t, token, "hello", helloRequest{App: next})

	assert.Equal(t, next, f.srv.devices.list()[0].App)
}

var phoneEnv = sdui.Env{Idiom: "phone", Width: "compact", Input: "touch"}

func openArgs(stream, sid, route string) map[string]any {
	return map[string]any{"stream": stream, "sid": sid, "workspace": "prj_1", "route": route, "params": map[string]string{"job": "j1"}, "env": phoneEnv}
}

func (f *fixture) screenStream(t *testing.T, token string) (*bufio.Reader, string) {
	t.Helper()
	_, r := f.openEvents(t, token, "")
	frame(t, r)
	return r, streamID(t, r)
}

func (f *fixture) openScreen(t *testing.T, token, stream, sid string) {
	t.Helper()
	_, got := f.call(t, token, "uiOpen", openArgs(stream, sid, "cron.jobs"))
	require.Nil(t, got.Error)
}

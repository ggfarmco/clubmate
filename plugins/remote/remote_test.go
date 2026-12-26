package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

var errValueTooLarge = errors.New("value too large")

type fixture struct {
	ts          *httptest.Server
	relayServer *httptest.Server
	srv         *server
	backend     *fakeBackend
	kv          *memKV
	clock       *clock
	topics      *topicLog
	watched     *watchLog
}

type watchLog struct {
	mu   sync.Mutex
	list []contract.RemoteWatching
}

type topicLog struct {
	mu     sync.Mutex
	topics []string
}

type fakeBackend struct {
	mu          sync.Mutex
	runs        []runCall
	events      []pluginsdk.Event
	lists       int
	headEntered chan struct{}
	headRelease chan struct{}
	subs        []pluginsdk.UISubscribe
	unsubs      []string
	subEntered  chan struct{}
	subRelease  chan error
	pairErr     error
	forgetErr   error
	forgetHold  chan struct{}
	viewerCalls []string
	uiEvents    []pluginsdk.UIEvent
	views       []pluginsdk.SlotView
	sessions    json.RawMessage
	activity    json.RawMessage
	boards      func(context.Context) (json.RawMessage, error)
	workspaces  []pluginsdk.Workspace
	addFails    int
	adds        int
	reply       json.RawMessage
	runErr      error
	runEntered  chan struct{}
	runRelease  chan struct{}
	reports     []contract.PhoneReport
	reportErr   error
	commands    []commandInfo
}

type runCall struct {
	id, workspace string
	args          string
}

type memKV struct {
	mu      sync.Mutex
	limit   int
	data    map[string][]byte
	fail    error
	failing string
	entered chan struct{}
	release chan struct{}
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *apiError       `json:"error"`
}

func TestRPCNeedsAKnownToken(t *testing.T) {
	f := newFixture(t)
	for _, token := range []string{"", "cmt_unknown"} {
		status, body := f.call(t, token, "hello", nil)
		assert.Equal(t, http.StatusUnauthorized, status)
		assert.Equal(t, codeUnauthorized, body.Error.Code)
	}
}

func TestCommandRunsOnlyRemoteCommands(t *testing.T) {
	f := newFixture(t)
	f.srv.identity.comp.Model = modelLaptop
	token := f.pair(t, "phone")

	_, hello := f.call(t, token, "hello", nil)
	_, ok := f.call(t, token, "command", map[string]any{"id": "agents.sessions", "workspace": "prj_1", "args": map[string]any{"x": 1}})
	_, denied := f.call(t, token, "command", map[string]any{"id": "agents.delete", "workspace": "prj_1"})

	assert.JSONEq(t, `{"computer":{"id":"cmp","name":"Mac","colour":"","model":"laptop"},"version":"1.2.3","commands":["agents.sessions"],"topics":["agents.changed","agents.usage","awake.changed","backlog.changed","docs.changed","docs.opened","factory.board.changed","notify.posted","plugin.changed","remote.identity","voice.changed","voice.conversation-changed","voice.settings-changed"],"ui":true,"requests":true,"reports":true,"rename":true}`, string(hello.Result))
	assert.JSONEq(t, `{"ran":"agents.sessions"}`, string(ok.Result))
	assert.Equal(t, []runCall{{id: "agents.sessions", workspace: "prj_1", args: `{"x":1}`}}, f.backend.calls())
	assert.Equal(t, codeNotAllowed, denied.Error.Code)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{backend: &fakeBackend{}, kv: &memKV{data: map[string][]byte{}}, clock: &clock{now: time.Unix(1_800_000_000, 0)}, topics: &topicLog{}, watched: &watchLog{}}
	f.srv = &server{
		backend:  f.backend,
		devices:  newDeviceStore(f.kv, f.clock.Now),
		pairing:  newPairing(f.clock.Now),
		hub:      newHub(func() {}),
		identity: &identity{kv: f.kv, rename: func(context.Context, string) (contract.Computer, error) { return contract.Computer{ID: "cmp"}, nil }, publish: f.topics.add, system: "Mac", comp: computer{ID: "cmp", Name: "Mac"}},
		relay:    newRelayClient(f.kv, http.DefaultClient),
		requests: newRequestLog(f.kv, f.clock.Now),
		presence: fixedPresence(false),
		quiet:    newQuietLog(f.kv, f.clock.Now),
		changed:  func() {},
		watching: f.watched.add,
		ping:     time.Hour,
		now:      f.clock.Now,
	}
	f.srv.hub.now = f.clock.Now
	f.srv.relay.bind(t.Context())
	f.ts = httptest.NewServer(f.srv.handler())
	t.Cleanup(func() {
		f.srv.hub.closeAll()
		f.ts.Close()
	})
	return f
}

func (f *fixture) pair(t *testing.T, deviceID string) string {
	t.Helper()
	return f.pairDevice(t, deviceInfo{ID: deviceID, Name: "iPhone", Model: "iPhone"}).Token
}

func (f *fixture) pairDevice(t *testing.T, d deviceInfo) pairResponse {
	t.Helper()
	code, _, _ := f.srv.pairing.issueWithTicket()
	var out pairResponse
	res := f.post(t, "/v1/pair", "", pairRequest{Code: code, Device: d})
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	return out
}

func (f *fixture) call(t *testing.T, token, method string, params any) (int, reply) {
	t.Helper()
	raw, err := json.Marshal(params)
	require.NoError(t, err)
	res := f.post(t, "/v1/rpc", token, rpcRequest{Method: method, Params: raw})
	defer res.Body.Close()
	var out reply
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	return res.StatusCode, out
}

func (f *fixture) post(t *testing.T, path, token string, body any) *http.Response {
	t.Helper()
	return post(t, f.ts.URL, path, token, body)
}

func post(t *testing.T, base, path, token string, body any) *http.Response {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+path, bytes.NewReader(raw))
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return res
}

func (b *fakeBackend) Commands(context.Context) ([]commandInfo, error) {
	b.mu.Lock()
	b.lists++
	commands := b.commands
	b.mu.Unlock()
	if commands != nil {
		return commands, nil
	}
	return []commandInfo{{ID: "agents.sessions", Remote: true, Running: true}, {ID: "agents.delete", Running: true}, {ID: "agents.stopped", Remote: true}}, nil
}

func (b *fakeBackend) Run(ctx context.Context, id, workspace string, args json.RawMessage) (json.RawMessage, error) {
	if id == cmdid.FactoryPresence {
		if b.boards == nil {
			return nil, errTriggersDown
		}
		return b.boards(ctx)
	}
	b.mu.Lock()
	entered, release := b.runEntered, b.runRelease
	b.runEntered, b.runRelease = nil, nil
	b.mu.Unlock()
	if entered != nil {
		close(entered)
		<-release
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runs = append(b.runs, runCall{id: id, workspace: workspace, args: string(args)})
	if err := b.runErr; err != nil {
		b.runErr = nil
		return nil, err
	}
	if b.reply != nil {
		return b.reply, nil
	}
	if id == triggersAddCommand {
		b.adds++
		if b.addFails > 0 {
			b.addFails--
			return nil, errTriggersDown
		}
		return json.RawMessage(`{"id":"tr_` + strconv.Itoa(b.adds) + `"}`), nil
	}
	if id == sessionsCommand && b.sessions != nil {
		return b.sessions, nil
	}
	if id == activityCommand && b.activity != nil {
		return b.activity, nil
	}
	return json.RawMessage(`{"ran":"` + id + `"}`), nil
}

func (b *fakeBackend) Workspaces(context.Context) ([]pluginsdk.Workspace, error) {
	if b.workspaces != nil {
		return b.workspaces, nil
	}
	return []pluginsdk.Workspace{{ID: "prj_1", Name: "demo", Folders: []pluginsdk.Folder{{Path: "/tmp/demo", Seen: true, Worktree: "/tmp/demo-wt"}}}}, nil
}

func (b *fakeBackend) Events(_ context.Context, after int64) ([]pluginsdk.Event, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []pluginsdk.Event
	for _, ev := range b.events {
		if ev.Seq > after {
			out = append(out, ev)
		}
	}
	return out, nil
}

func (b *fakeBackend) Head(context.Context) (int64, error) {
	if b.headRelease != nil {
		b.headEntered <- struct{}{}
		<-b.headRelease
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var head int64
	for _, ev := range b.events {
		head = max(head, ev.Seq)
	}
	return head, nil
}

func (b *fakeBackend) Version(context.Context) (string, error) {
	return "1.2.3", nil
}

func (b *fakeBackend) UISections(context.Context) ([]json.RawMessage, error) {
	return []json.RawMessage{json.RawMessage(`{"id":"cron","scope":"workspace"}`), json.RawMessage(`{"id":"settings","scope":"app"}`)}, nil
}

func (b *fakeBackend) UIGet(context.Context, string, string, ...string) ([]pluginsdk.SlotView, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.views), nil
}

func (b *fakeBackend) UIEvent(_ context.Context, ev pluginsdk.UIEvent) (json.RawMessage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.uiEvents = append(b.uiEvents, ev)
	return json.RawMessage(`{"ok":true}`), nil
}

func (b *fakeBackend) UISubscribe(ctx context.Context, p pluginsdk.UISubscribe) (string, error) {
	if b.subRelease != nil {
		b.subEntered <- struct{}{}
		select {
		case err := <-b.subRelease:
			if err != nil {
				return "", err
			}
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subs = append(b.subs, p)
	return "uisub_" + strconv.Itoa(len(b.subs)), nil
}

func (b *fakeBackend) ForgetViewer(_ context.Context, viewer string, pairing int64) error {
	if b.forgetHold != nil {
		b.forgetHold <- struct{}{}
		<-b.forgetHold
	}
	return b.noteViewer("forget", viewer, pairing, b.forgetErr)
}

func (b *fakeBackend) PairViewer(_ context.Context, viewer string, pairing int64) error {
	return b.noteViewer("pair", viewer, pairing, b.pairErr)
}

func (b *fakeBackend) Grant(context.Context, string) (string, error) { return "ticket", nil }

func (b *fakeBackend) PinDevice(_ context.Context, _ string, key []byte) ([]byte, error) {
	return key, nil
}

func (b *fakeBackend) ForgetDevice(context.Context, string) error { return nil }

func (b *fakeBackend) noteViewer(call, viewer string, pairing int64, err error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil {
		b.viewerCalls = append(b.viewerCalls, fmt.Sprintf("%s %s %d", call, viewer, pairing))
	}
	return err
}

func (b *fakeBackend) UIUnsubscribe(ctx context.Context, sub string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.unsubs = append(b.unsubs, sub)
	return nil
}

func (m *memKV) StorageGet(_ context.Context, key string, out any) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, ok := m.data[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (m *memKV) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.limit > 0 && len(raw) > m.limit {
		m.mu.Unlock()
		return errValueTooLarge
	}
	fail, entered, release := m.failOf(key), m.entered, m.release
	m.entered, m.release = nil, nil
	m.mu.Unlock()
	if entered != nil {
		close(entered)
		<-release
	}
	if fail != nil {
		return fail
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = raw
	return nil
}

func (m *memKV) failOf(key string) error {
	if m.failing != "" && strings.HasPrefix(key, m.failing) {
		return errors.New("the disk is full")
	}
	return m.fail
}

func (m *memKV) StorageDelete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.failOf(key); err != nil {
		return err
	}
	delete(m.data, key)
	return nil
}

func (m *memKV) StorageList(_ context.Context, prefix string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []string
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (b *fakeBackend) calls() []runCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.runs)
}

func (l *watchLog) add(w contract.RemoteWatching) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, w)
}

func (l *topicLog) add(topic string, _ any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.topics = append(l.topics, topic)
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

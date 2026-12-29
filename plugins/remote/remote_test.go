package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

var errValueTooLarge = errors.New("value too large")

type fixtureBudget struct{}

func (fixtureBudget) reserve(netip.Addr, time.Time) (func(bool), error) { return func(bool) {}, nil }

type spentBudget struct{}

func (spentBudget) reserve(netip.Addr, time.Time) (func(bool), error) { return nil, errAdmission }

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

func (b *fakeBackend) Plugins(context.Context) ([]contract.PluginState, error) { return nil, nil }

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{backend: &fakeBackend{}, kv: &memKV{data: map[string][]byte{}}, clock: &clock{now: time.Unix(1_800_000_000, 0)}, topics: &topicLog{}, watched: &watchLog{}}
	f.srv = &server{
		access:   func() bool { return true },
		attempts: fixtureBudget{},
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
	f.ts = httptest.NewServer(f.srv.directHandler(proxyConfig{}, f.srv.handler()))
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
	out := pairResponse{Token: newSecret(tokenPrefix), RelayTicket: newSecret(ticketPrefix)}
	out.Admission = contract.LineAdmission{MachineGeneration: "m", DeviceGeneration: d.ID + "-1", Operation: "o"}
	f.srv.devices.accept(d, out.Admission, contract.DeviceBinding{Device: d.ID, TokenHash: hashToken(out.Token), TicketHash: hashToken(out.RelayTicket), PublicKey: phoneKey.Public().(ed25519.PublicKey), Operation: "o"})
	require.NoError(t, f.srv.devices.persist(t.Context(), d.ID))
	return out
}

// phoneKey signs for every phone of a fixture that needs no key of its own.
var phoneKey = ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))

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
	if (id == cmdid.FactoryPresence || id == activityCommand) && pluginsdk.RemoteApp(ctx) {
		return nil, errors.New(id + " works only on the Mac itself")
	}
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
	return []pluginsdk.Workspace{{ID: "prj_1", Name: "demo", Folders: []pluginsdk.Folder{{Path: "/tmp/demo", Seen: true}}}}, nil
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

func (b *fakeBackend) Grant(context.Context, device, []byte, string) (string, error) {
	return "ticket", nil
}

func (b *fakeBackend) PinDevice(_ context.Context, p contract.DevicePinParams) (contract.DevicePinResult, error) {
	return contract.DevicePinResult{PublicKey: p.PublicKey}, nil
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

func TestOldMacPathsAlwaysAskForUpdate(t *testing.T) {
	for path, status := range map[string]int{"/v1/pair": 403, "/v1/rpc": 200, "/v1/events": 426, "/v1/unknown": 426} {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r = r.WithContext(context.WithValue(r.Context(), pairingKey{}, pairingSpent))
		w := httptest.NewRecorder()
		(&server{}).handler().ServeHTTP(w, r)
		require.Equal(t, status, w.Code)
		var body errorBody
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.Equal(t, "Update Clubmate on this device", body.Error.Message)
	}
}

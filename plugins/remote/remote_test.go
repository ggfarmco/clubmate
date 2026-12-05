package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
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
	uiEvents    []pluginsdk.UIEvent
	views       []pluginsdk.SlotView
	sessions    json.RawMessage
	activity    json.RawMessage
	workspaces  []pluginsdk.Workspace
	addFails    int
	adds        int
	reply       json.RawMessage
	runErr      error
	runEntered  chan struct{}
	runRelease  chan struct{}
	reports     []submitReport
	commands    []commandInfo
	ui2         fakeUI2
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

func TestPairIssuesTokenReplacingTheDevicesOldOne(t *testing.T) {
	f := newFixture(t)
	first := f.pair(t, "phone-1")
	_, stream := f.openEvents(t, first, "")
	require.Equal(t, ": connected", frame(t, stream))
	streamID(t, stream)

	assert.Regexp(t, `^cmt_[A-Za-z0-9_-]{43}$`, first)
	stored := f.kv.get(deviceKey("phone-1"))
	assert.NotContains(t, stored, first)
	assert.Contains(t, stored, hashToken(first))
	second := f.pair(t, "phone-1")
	_, err := stream.ReadString('\n')
	assert.ErrorIs(t, err, io.EOF)
	assert.Equal(t, http.StatusUnauthorized, f.rpcStatus(t, first))
	assert.Equal(t, http.StatusOK, f.rpcStatus(t, second))
	assert.Len(t, f.srv.devices.list(), 1)
}

func TestPairRejectsBadCodes(t *testing.T) {
	tests := []struct {
		name string
		code func(t *testing.T, f *fixture) string
	}{
		{"wrong", func(t *testing.T, f *fixture) string {
			f.srv.pairing.issueWithTicket()
			return "WRONG"
		}},
		{"reused", func(t *testing.T, f *fixture) string {
			code, _, _ := f.srv.pairing.issueWithTicket()
			f.postPair(t, code, "first")
			return code
		}},
		{"expired", func(t *testing.T, f *fixture) string {
			code, _, _ := f.srv.pairing.issueWithTicket()
			f.clock.advance(codeTTL)
			return code
		}},
		{"locked out", func(t *testing.T, f *fixture) string {
			code, _, _ := f.srv.pairing.issueWithTicket()
			for range maxFailures {
				f.postPair(t, "WRONG", "x")
			}
			return code
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			status, body := f.postPair(t, tt.code(t, f), "phone")
			assert.Equal(t, http.StatusForbidden, status)
			assert.Equal(t, codePairingFailed, body.Error.Code)
		})
	}
}

func TestPairingLockoutIsPerSource(t *testing.T) {
	tests := []struct {
		name    string
		sources int
		want    bool
	}{
		{"one source locked out", 1, true},
		{"global cap reached", maxTotalFailures / maxFailures, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newPairing(time.Now)
			code, _, _ := p.issueWithTicket()
			for i := range tt.sources {
				for range maxFailures {
					p.try("WRONG", strconv.Itoa(i))
				}
			}

			_, blocked := p.try(code, "0")
			_, other := p.try(code, "other")

			assert.NotEqual(t, pairOK, blocked)
			assert.Equal(t, tt.want, other == pairOK)
		})
	}
}

func TestPairKeepsOldTokenAndCodeWhenSaveFails(t *testing.T) {
	f := newFixture(t)
	old := f.pair(t, "phone")
	code, _, _ := f.srv.pairing.issueWithTicket()
	f.kv.failWith(errors.New("disk full"))

	status, _ := f.postPair(t, code, "phone")
	f.kv.failWith(nil)

	assert.Equal(t, http.StatusInternalServerError, status)
	assert.Equal(t, http.StatusOK, f.rpcStatus(t, old))
	assert.Len(t, f.srv.devices.list(), 1)
	status, _ = f.postPair(t, code, "phone")
	assert.Equal(t, http.StatusOK, status)
}

func TestRevokeDuringAFailedRepairStaysRevoked(t *testing.T) {
	f := newFixture(t)
	old := f.pair(t, "phone")
	f.kv.failWith(errors.New("disk full"))
	entered, release := f.kv.holdNextSet()
	paired := make(chan struct{})
	go func() {
		_, _, _ = f.srv.devices.add(t.Context(), deviceInfo{ID: "phone", Name: "iPhone", Model: "iPhone"})
		close(paired)
	}()
	<-entered
	revoked := make(chan error)
	go func() { revoked <- f.srv.devices.revoke(t.Context(), "phone") }()
	testutil.Eventually(t, func() bool { return parkedOnMutex(".(*deviceStore).revoke(") }, time.Second)

	close(release)
	<-paired
	f.kv.failWith(nil)
	<-revoked

	assert.Equal(t, http.StatusUnauthorized, f.rpcStatus(t, old))
	assert.Empty(t, f.srv.devices.list())
}

func TestRevokeDuringLastSeenSaveStaysRevoked(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	f.clock.advance(seenPersistAt)
	entered, release := f.kv.holdNextSet()
	go f.srv.devices.authenticate(t.Context(), token)
	<-entered
	revoked := make(chan error)
	go func() { revoked <- f.srv.devices.revoke(t.Context(), "phone") }()
	testutil.Eventually(t, func() bool { return parkedOnMutex(".(*deviceStore).revoke(") }, time.Second)

	close(release)
	require.NoError(t, <-revoked)

	assert.Empty(t, f.kv.get(deviceKey("phone")))
}

func TestDevicesMigrateFromLegacyList(t *testing.T) {
	kv := &memKV{data: map[string][]byte{
		legacyDevicesKey:   []byte(`[{"id":"phone","tokenHash":"new"},{"id":"pad","tokenHash":"pad"}]`),
		deviceKey("phone"): []byte(`{"id":"phone","tokenHash":"old"}`),
		deviceKey("mac"):   []byte(`{"id":"mac","tokenHash":"mac"}`),
	}}

	for range 2 {
		s := newDeviceStore(kv, time.Now)
		require.NoError(t, s.load(t.Context()))

		hashes := map[string]string{}
		for _, d := range s.list() {
			hashes[d.ID] = d.TokenHash
		}
		assert.Equal(t, map[string]string{"phone": "new", "pad": "pad", "mac": "mac"}, hashes)
		keys, err := kv.StorageList(t.Context(), "")
		require.NoError(t, err)
		assert.Equal(t, []string{deviceKey("mac"), deviceKey("pad"), deviceKey("phone")}, keys)
	}
}

func TestPairLeavesTheColourToTheMacsCall(t *testing.T) {
	f := newFixture(t)
	code, _, _ := f.srv.pairing.issueWithTicket()

	res := f.post(t, "/v1/pair", "", map[string]any{"code": code, "device": map[string]any{"id": "phone", "macs": []macInfo{{Name: "Studio", Colour: "blue"}}}})
	defer res.Body.Close()
	var got pairResponse
	require.NoError(t, json.NewDecoder(res.Body).Decode(&got))

	assert.Equal(t, computer{ID: "cmp", Name: "Mac"}, got.Computer)
	assert.Nil(t, f.srv.devices.list()[0].Macs)
	assert.Empty(t, f.kv.get(computerKey))
}

func TestMacsCallPicksTheFirstColourOtherMacsDontUse(t *testing.T) {
	all := make([]macInfo, 0, len(colourOrder))
	for _, c := range colourOrder {
		all = append(all, macInfo{Name: c, Colour: c})
	}
	tests := []struct {
		name string
		macs []macInfo
		want string
	}{
		{"no other macs", nil, "blue"},
		{"blue and magenta taken", []macInfo{{Name: "Studio", Colour: "blue"}, {Name: "Air", Colour: "magenta"}}, "sky"},
		{"every colour taken", all, "blue"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			token := f.pairDevice(t, deviceInfo{ID: "phone"}).Token

			_, res := f.call(t, token, "macs", macsRequest{Macs: tt.macs})

			assert.Nil(t, res.Error)
			assert.JSONEq(t, `null`, string(res.Result))
			assert.Equal(t, tt.want, f.srv.identity.get().Colour)
			assert.Equal(t, tt.macs, f.srv.devices.list()[0].Macs)
			assert.Contains(t, f.kv.get(computerKey), `"colour":"`+tt.want+`"`)
		})
	}
}

func TestColourIsPickedOnceOnTheFirstMacsCall(t *testing.T) {
	f := newFixture(t)
	phone := f.pairDevice(t, deviceInfo{ID: "phone"}).Token
	pad := f.pairDevice(t, deviceInfo{ID: "pad"}).Token

	f.call(t, phone, "macs", macsRequest{Macs: []macInfo{{Name: "Studio", Colour: "blue"}}})
	f.call(t, pad, "macs", macsRequest{Macs: []macInfo{{Name: "Air", Colour: "magenta"}}})

	assert.Equal(t, "magenta", f.srv.identity.get().Colour)
}

func TestSetIdentityColour(t *testing.T) {
	tests := []struct {
		name   string
		colour string
		want   computer
		code   string
		topics []string
	}{
		{"known token", "purple", computer{ID: "cmp", Name: "Mac", Colour: "purple"}, "", []string{identityTopic, changedTopic}},
		{"unknown token", "red", computer{ID: "cmp", Name: "Mac"}, codeInvalidParams, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			token, _, err := f.srv.devices.add(t.Context(), deviceInfo{ID: "phone"})
			require.NoError(t, err)

			_, res := f.call(t, token, "setIdentityColour", colourRequest{Colour: tt.colour})

			if tt.code != "" {
				require.NotNil(t, res.Error)
				assert.Equal(t, tt.code, res.Error.Code)
			} else {
				var got identityResult
				require.NoError(t, json.Unmarshal(res.Result, &got))
				assert.Equal(t, tt.want, got.Computer)
			}
			assert.Equal(t, tt.want, f.srv.identity.get())
			assert.Equal(t, tt.topics, f.topics.list())
		})
	}
}

func TestSetIdentityName(t *testing.T) {
	tests := []struct {
		name   string
		set    string
		want   computer
		code   string
		topics []string
	}{
		{"own name", "  Studio  ", computer{ID: "cmp", Name: "Studio"}, "", []string{identityTopic, changedTopic}},
		{"empty is the system name", "", computer{ID: "cmp", Name: "Mac"}, "", nil},
		{"two lines", "Stu\ndio", computer{ID: "cmp", Name: "Mac"}, codeInvalidParams, nil},
		{"too long", strings.Repeat("é", maxNameRunes+1), computer{ID: "cmp", Name: "Mac"}, codeInvalidParams, nil},
		{"joiner in an emoji sequence", "👩\u200D💻", computer{ID: "cmp", Name: "👩\u200D💻"}, "", []string{identityTopic, changedTopic}},
		{"format character", "Stu\u202Edio", computer{ID: "cmp", Name: "Mac"}, codeInvalidParams, nil},
		{"line separator", "Stu\u2028dio", computer{ID: "cmp", Name: "Mac"}, codeInvalidParams, nil},
		{"too many bytes", strings.Repeat("😀", 33), computer{ID: "cmp", Name: "Mac"}, codeInvalidParams, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			token, _, err := f.srv.devices.add(t.Context(), deviceInfo{ID: "phone"})
			require.NoError(t, err)

			_, res := f.call(t, token, "setIdentityName", nameRequest{Name: tt.set})

			if tt.code != "" {
				require.NotNil(t, res.Error)
				assert.Equal(t, tt.code, res.Error.Code)
			} else {
				var got identityResult
				require.NoError(t, json.Unmarshal(res.Result, &got))
				assert.Equal(t, tt.want, got.Computer)
			}
			assert.Equal(t, tt.want, f.srv.identity.get())
			assert.Equal(t, tt.topics, f.topics.list())
		})
	}
}

func TestNameSurvivesRestartUntilReset(t *testing.T) {
	kv := &memKV{data: map[string][]byte{}}
	comp, err := loadComputer(t.Context(), kv, "MacBook", "laptop")
	require.NoError(t, err)
	ident := &identity{kv: kv, publish: func(string, any) {}, system: "MacBook", comp: comp}

	_, err = ident.setName(t.Context(), "Travel")
	require.NoError(t, err)
	got, err := loadComputer(t.Context(), kv, "MacBook Pro", "laptop")
	require.NoError(t, err)
	assert.Equal(t, computer{ID: comp.ID, Name: "Travel", Model: "laptop"}, got)

	_, err = ident.setName(t.Context(), "")
	require.NoError(t, err)
	got, err = loadComputer(t.Context(), kv, "MacBook Pro", "laptop")
	require.NoError(t, err)
	assert.Equal(t, "MacBook Pro", got.Name)

	_, err = ident.setName(t.Context(), "MacBook")
	require.NoError(t, err)
	got, err = loadComputer(t.Context(), kv, "MacBook Air", "laptop")
	require.NoError(t, err)
	assert.Equal(t, "MacBook Air", got.Name, "the macOS name typed as the own name follows a later macOS rename")
}

func TestSessionCallerCannotPairOrChangeAccess(t *testing.T) {
	f := newFixture(t)
	a := &app{ready: make(chan struct{}), srv: f.srv, ident: f.srv.identity}
	close(a.ready)
	f.pair(t, "phone")
	f.srv.pairing.issueWithTicket()
	args := json.RawMessage(`{"enabled":true,"port":1234,"device":"phone","url":"https://relay.example","token":"cmr_x","path":"/nope.zip","on":true}`)
	ids := []string{"remote.enable", "remote.set-port", "remote.pair", "remote.cancel-pair", "remote.revoke", "remote.set-push-relay", "remote.report-upload", "remote.set-report-inbox", "remote.set-tunnel", "remote.tunnel-rotate"}

	for _, id := range ids {
		for _, cmd := range []pluginsdk.CommandRun{{ID: id, Args: args, Caller: "agt_1"}, {ID: id, Args: args, Agent: true}} {
			_, err := a.command(t.Context(), nil, cmd)
			assert.ErrorIs(t, err, errUnknownCommand, "%s agent=%v caller=%q", id, cmd.Agent, cmd.Caller)
		}
	}
	untouched := len(f.srv.devices.list())
	active := f.srv.pairing.active
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "remote.revoke", Args: args})

	require.NoError(t, err)
	assert.Equal(t, 1, untouched)
	assert.True(t, active)
	assert.False(t, a.enabled)
	assert.False(t, f.srv.relay.configured())
	assert.Empty(t, f.srv.devices.list())
}

func TestMacsReplaceTheDevicesListAndDriveTheTitleDot(t *testing.T) {
	f := newFixture(t)
	a := &app{srv: f.srv, ident: f.srv.identity, titleBar: true}
	phone := f.pairDevice(t, deviceInfo{ID: "phone", Name: "iPhone"}).Token
	f.call(t, phone, "macs", macsRequest{Macs: []macInfo{{Name: "Studio", Colour: "sky"}}})
	f.clock.advance(time.Minute)
	pad := f.pairDevice(t, deviceInfo{ID: "pad", Name: "iPad"}).Token
	f.call(t, pad, "macs", macsRequest{Macs: []macInfo{{Name: "Studio", Colour: "sky"}, {Name: "Air", Colour: "purple"}}})

	both := a.status()
	f.call(t, phone, "macs", macsRequest{Macs: []macInfo{{Name: "Mini", Colour: "indigo"}}})
	replaced := a.status()
	a.titleBar = false
	off := a.status()

	assert.Equal(t, []otherMac{{Name: "Air", Colour: "purple", Devices: []string{"iPad"}}, {Name: "Studio", Colour: "sky", Devices: []string{"iPad", "iPhone"}}}, both.OtherMacs)
	assert.True(t, both.TitleDot)
	assert.Equal(t, []otherMac{{Name: "Air", Colour: "purple", Devices: []string{"iPad"}}, {Name: "Mini", Colour: "indigo", Devices: []string{"iPhone"}}, {Name: "Studio", Colour: "sky", Devices: []string{"iPad"}}}, replaced.OtherMacs)
	assert.False(t, off.TitleDot)
}

func TestPairHostsError(t *testing.T) {
	assert.NoError(t, pairHostsError(status{Hosts: []string{"100.64.0.1"}}))
	assert.NoError(t, pairHostsError(status{PairReady: true}))
	assert.EqualError(t, pairHostsError(status{}), "pairing needs a Tailscale address: no Tailscale address")
	assert.EqualError(t, pairHostsError(status{Error: "listen tcp: busy"}), "pairing needs a Tailscale address: listen tcp: busy")
}

func TestPairHintSaysWhyThereIsNoWayToPair(t *testing.T) {
	assert.Equal(t, "No Tailscale address (no Tailscale address); the relay path is still connecting.", pairHint(status{Tunnel: tunnelStatus{State: tunnelConnecting}}))
	assert.Equal(t, "No Tailscale address (listen tcp: busy) and the relay path is down: Relay unreachable, trying again", pairHint(status{Error: "listen tcp: busy", Tunnel: tunnelStatus{State: tunnelError, Detail: "Relay unreachable, trying again"}}))
	assert.Equal(t, "No Tailscale address (no Tailscale address). Turn on the relay path to pair without Tailscale.", pairHint(status{Tunnel: tunnelStatus{State: tunnelOff}}))
}

func TestResumeAfter(t *testing.T) {
	assert.Equal(t, int64(math.MaxInt64), resumeAfter(0))
	assert.Equal(t, int64(7), resumeAfter(7))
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

	assert.JSONEq(t, `{"computer":{"id":"cmp","name":"Mac","colour":"","model":"laptop"},"version":"1.2.3","commands":["agents.sessions"],"topics":["agents.changed","agents.usage","awake.changed","backlog.changed","docs.changed","docs.opened","notify.posted","plugin.changed","remote.identity","voice.changed","voice.settings-changed"],"ui":true,"requests":true,"reports":true,"rename":true,"ui2":{"v":2,"routes":[{"id":"cron.jobs","plugin":"cron","scope":"workspace"}]}}`, string(hello.Result))
	assert.JSONEq(t, `{"ran":"agents.sessions"}`, string(ok.Result))
	assert.Equal(t, []runCall{{id: "agents.sessions", workspace: "prj_1", args: `{"x":1}`}}, f.backend.calls())
	assert.Equal(t, codeNotAllowed, denied.Error.Code)
}

func TestHelloRecordsThePhoneAppAcrossARestartAndABadOneReadsAsUnknown(t *testing.T) {
	f := newFixture(t)
	a := &app{srv: f.srv, ident: f.srv.identity}
	phone := f.pair(t, "phone")
	pad := f.pairDevice(t, deviceInfo{ID: "pad", Name: "iPad"}).Token
	sent := phoneApp{Version: "1.2", Build: "1530", Features: []string{"enumFallback"}}

	_, hello := f.call(t, phone, "hello", helloRequest{App: &sent})
	f.call(t, pad, "hello", helloRequest{App: &sent})
	_, bad := f.call(t, pad, "hello", map[string]any{"app": map[string]any{"build": strings.Repeat("9", maxDeviceField+1)}})
	reloaded := newDeviceStore(f.kv, f.clock.Now)
	require.NoError(t, reloaded.load(t.Context()))
	f.srv.devices = reloaded

	apps := map[string]*phoneApp{}
	for _, d := range a.devices() {
		apps[d.ID] = d.App
	}
	assert.Nil(t, hello.Error)
	assert.Nil(t, bad.Error)
	assert.Equal(t, map[string]*phoneApp{"phone": &sent, "pad": nil}, apps)
}

func TestModelFromBattery(t *testing.T) {
	assert.Equal(t, modelLaptop, modelFromBattery("Now drawing from 'AC Power'\n -InternalBattery-0 (id=23134307)\t80%; AC attached; not charging present: true\n"))
	assert.Equal(t, modelDesktop, modelFromBattery("Now drawing from 'AC Power'\n"))
}

func TestRemoteHelloListsAliases(t *testing.T) {
	f := newFixture(t)
	f.backend.commands = []commandInfo{{ID: "agents.graph-show", Aliases: []string{"graphs.show"}, Remote: true, Running: true}}
	token := f.pair(t, "phone")

	_, hello := f.call(t, token, "hello", nil)
	_, old := f.call(t, token, "command", map[string]any{"id": "graphs.show", "workspace": "prj_1"})

	var got struct {
		Commands []string `json:"commands"`
	}
	require.NoError(t, json.Unmarshal(hello.Result, &got))
	assert.Equal(t, []string{"agents.graph-show", "graphs.show"}, got.Commands)
	assert.Nil(t, old.Error)
}

func TestCommandListIsCachedUntilAPluginChanges(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")

	f.call(t, token, "hello", nil)
	f.call(t, token, "command", map[string]any{"id": "agents.sessions"})
	f.srv.forgetCommands()
	f.call(t, token, "command", map[string]any{"id": "agents.sessions"})

	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	assert.Equal(t, 2, f.backend.lists)
}

func TestRPCIsGzippedButEventsAreNot(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	request := func(method, path string, body io.Reader) *http.Response {
		req, err := http.NewRequestWithContext(t.Context(), method, f.ts.URL+path, body)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept-Encoding", "gzip, deflate, br")
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { res.Body.Close() })
		return res
	}

	rpc := request(http.MethodPost, "/v1/rpc", strings.NewReader(`{"method":"workspaces"}`))
	events := request(http.MethodGet, "/v1/events", nil)

	assert.Equal(t, "gzip", rpc.Header.Get("Content-Encoding"))
	gz, err := gzip.NewReader(rpc.Body)
	require.NoError(t, err)
	var out reply
	require.NoError(t, json.NewDecoder(gz).Decode(&out))
	assert.Contains(t, string(out.Result), `"prj_1"`)
	assert.Empty(t, events.Header.Get("Content-Encoding"))
}

func TestWorkspacesListFoldersAndLegacyRoots(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")

	_, got := f.call(t, token, "workspaces", nil)

	assert.JSONEq(t, `[{"id":"prj_1","name":"demo","folders":[{"path":"/tmp/demo","worktree":"/tmp/demo-wt","seen":true}],"roots":["/tmp/demo-wt"]}]`, string(got.Result))
}

func TestWorkspacesMarkHome(t *testing.T) {
	f := newFixture(t)
	f.backend.workspaces = []pluginsdk.Workspace{{ID: "prj_1", Name: "demo"}, {ID: "prj_h", Name: "Home", Home: true}}
	token := f.pair(t, "phone")

	_, got := f.call(t, token, "workspaces", nil)

	assert.JSONEq(t, `[{"id":"prj_1","name":"demo","folders":[],"roots":[]},{"id":"prj_h","name":"Home","folders":[],"roots":[],"home":true}]`, string(got.Result))
}

func TestWorkspacesCarryActivityFromAgents(t *testing.T) {
	f := newFixture(t)
	f.backend.workspaces = []pluginsdk.Workspace{{ID: "prj_1", Name: "shop"}, {ID: "prj_2", Name: "docs"}}
	f.backend.activity = json.RawMessage(`{"prj_1":{"needsYou":2,"running":1,"lastActiveAt":"2026-11-23T08:38:00Z"}}`)
	token := f.pair(t, "phone")

	_, got := f.call(t, token, "workspaces", nil)

	assert.JSONEq(t, `[{"id":"prj_1","name":"shop","folders":[],"roots":[],"activity":{"needsYou":2,"running":1,"lastActiveAt":"2026-11-23T08:38:00Z"}},{"id":"prj_2","name":"docs","folders":[],"roots":[]}]`, string(got.Result))
	assert.Contains(t, f.backend.calls(), runCall{id: activityCommand})
}

func TestWorkspacesListWithoutActivityWhenAgentsFails(t *testing.T) {
	f := newFixture(t)
	f.backend.workspaces = []pluginsdk.Workspace{{ID: "prj_1", Name: "shop"}}
	f.backend.activity = json.RawMessage(`{"prj_1":{"running":1}}`)
	token := f.pair(t, "phone")
	f.backend.runErr = errors.New("unknown command")

	_, got := f.call(t, token, "workspaces", nil)

	assert.JSONEq(t, `[{"id":"prj_1","name":"shop","folders":[],"roots":[]}]`, string(got.Result))
}

func TestEventsStreamLiveAllowlistedTopics(t *testing.T) {
	f := newFixture(t)
	res, r := f.openEvents(t, f.pair(t, "phone"), "")

	assert.Equal(t, "nosniff", res.Header.Get("X-Content-Type-Options"))
	assert.Equal(t, ": connected", frame(t, r))
	streamID(t, r)
	f.srv.hub.publish(pluginsdk.Event{Seq: 6, Topic: "ui.opened", Payload: json.RawMessage(`{}`)})
	f.srv.hub.publish(pluginsdk.Event{Seq: 7, Topic: "agents.changed", Workspace: "prj_1", Payload: json.RawMessage(`{"workspace":"prj_1","session":"s"}`)})
	assert.Equal(t, "id: 7\nevent: bus\ndata: {\"seq\":7,\"topic\":\"agents.changed\",\"workspace\":\"prj_1\",\"payload\":{\"workspace\":\"prj_1\",\"session\":\"s\"}}", frame(t, r))
}

func TestEventsResumeFromLastEventID(t *testing.T) {
	f := newFixture(t)
	f.backend.events = []pluginsdk.Event{
		{Seq: 1, Topic: "agents.changed", Payload: json.RawMessage(`{}`)},
		{Seq: 2, Topic: "agents.changed", Payload: json.RawMessage(`{}`)},
		{Seq: 3, Topic: "ui.opened", Payload: json.RawMessage(`{}`)},
		{Seq: 4, Topic: "notify.posted", Payload: json.RawMessage(`{}`)},
	}
	_, r := f.openEvents(t, f.pair(t, "phone"), "1")

	assert.Equal(t, ": connected", frame(t, r))
	streamID(t, r)
	assert.True(t, strings.HasPrefix(frame(t, r), "id: 2\n"))
	assert.True(t, strings.HasPrefix(frame(t, r), "id: 4\n"))
	f.srv.hub.publish(pluginsdk.Event{Seq: 4, Topic: "notify.posted", Payload: json.RawMessage(`{}`)})
	f.srv.hub.publish(pluginsdk.Event{Seq: 5, Topic: "agents.changed", Payload: json.RawMessage(`{}`)})
	assert.True(t, strings.HasPrefix(frame(t, r), "id: 5\n"))
}

func TestEventsCursorAheadOfBusStartsLive(t *testing.T) {
	f := newFixture(t)
	f.backend.events = []pluginsdk.Event{{Seq: 3, Topic: "agents.changed", Payload: json.RawMessage(`{}`)}}
	_, r := f.openEvents(t, f.pair(t, "phone"), "100")

	assert.Equal(t, ": connected", frame(t, r))
	streamID(t, r)
	f.srv.hub.publish(pluginsdk.Event{Seq: 4, Topic: "agents.changed", Payload: json.RawMessage(`{}`)})
	assert.True(t, strings.HasPrefix(frame(t, r), "id: 4\n"))
}

func TestEventsStaleCursorGetsResetInsteadOfReplay(t *testing.T) {
	for _, tt := range []struct {
		name  string
		age   time.Duration
		first string
	}{
		{"recent gap replays", resumeMaxAge - time.Hour, "id: 1\n"},
		{"old gap resets", resumeMaxAge + time.Hour, "event: reset\ndata: {\"seq\":2}"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			at := f.clock.Now().Add(-tt.age)
			f.backend.events = []pluginsdk.Event{
				{Seq: 1, Topic: "agents.changed", Time: at, Payload: json.RawMessage(`{}`)},
				{Seq: 2, Topic: "notify.posted", Time: at, Payload: json.RawMessage(`{}`)},
			}
			_, r := f.openEvents(t, f.pair(t, "phone"), "0")

			assert.Equal(t, ": connected", frame(t, r))
			streamID(t, r)
			assert.True(t, strings.HasPrefix(frame(t, r), tt.first))
		})
	}
}

func TestEventsBurstPastBufferCatchesUpWithoutDropping(t *testing.T) {
	f := newFixture(t)
	f.backend.headEntered, f.backend.headRelease = make(chan struct{}), make(chan struct{})
	_, r := f.openEvents(t, f.pair(t, "phone"), "100000")
	assert.Equal(t, ": connected", frame(t, r))
	streamID(t, r)
	<-f.backend.headEntered
	publish := func(seq int) {
		ev := pluginsdk.Event{Seq: int64(seq), Topic: "agents.changed", Payload: json.RawMessage(`{}`)}
		f.backend.mu.Lock()
		f.backend.events = append(f.backend.events, ev)
		f.backend.mu.Unlock()
		f.srv.hub.publish(ev)
	}
	burst := streamBuffer + 50
	for seq := 1; seq <= burst; seq++ {
		publish(seq)
	}
	close(f.backend.headRelease)
	publish(burst + 1)
	for seq := 1; seq <= burst+1; seq++ {
		require.True(t, strings.HasPrefix(frame(t, r), "id: "+strconv.Itoa(seq)+"\n"), "seq %d", seq)
	}
}

func TestRevokeClosesStreamsAndToken(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	_, r := f.openEvents(t, token, "")
	assert.Equal(t, ": connected", frame(t, r))
	streamID(t, r)
	assert.True(t, f.srv.hub.connected("phone"))

	require.NoError(t, f.srv.revoke(t.Context(), "phone"))

	_, err := r.ReadString('\n')
	assert.ErrorIs(t, err, io.EOF)
	assert.Equal(t, http.StatusUnauthorized, f.rpcStatus(t, token))
}

func TestRestartMovesListenersToTheNewPort(t *testing.T) {
	loopback := netip.MustParseAddr("127.0.0.1")
	l := newListeners(http.NotFoundHandler(), "", func() ([]netip.Addr, error) { return []netip.Addr{loopback}, nil })
	t.Cleanup(l.stop)
	before, after := freePort(t), freePort(t)
	require.True(t, l.start(before))

	require.True(t, l.restart(after))

	st := l.state()
	assert.Equal(t, []string{netip.AddrPortFrom(loopback, uint16(after)).String()}, st.listening)
	assert.Equal(t, after, st.port)
	_, err := net.Dial("tcp", netip.AddrPortFrom(loopback, uint16(before)).String())
	assert.Error(t, err)
}

func TestTailnetAddrs(t *testing.T) {
	addrs := []net.Addr{
		ipNet("192.168.1.5"),
		ipNet("fd7a:115c:a1e0::5"),
		ipNet("100.101.1.2"),
		ipNet("100.128.0.1"),
		ipNet("100.63.255.255"),
		ipNet("fd7a:115c:a1e1::5"),
		ipNet("::ffff:100.64.0.1"),
		ipNet("127.0.0.1"),
		&net.IPAddr{IP: net.ParseIP("100.101.1.2")},
	}
	want := []netip.Addr{netip.MustParseAddr("100.64.0.1"), netip.MustParseAddr("100.101.1.2"), netip.MustParseAddr("fd7a:115c:a1e0::5")}
	assert.Equal(t, want, tailnetAddrs(addrs))
}

func TestParseTailscaleKeepsTailnetIPs(t *testing.T) {
	got, _ := parseTailscale([]byte(`{"BackendState":"Running","Self":{"DNSName":"mac.tail1.ts.net.","TailscaleIPs":["fd7a:115c:a1e0::5","100.101.1.2","192.168.1.5"]}}`))

	assert.Equal(t, "mac.tail1.ts.net", got.dns)
	assert.Equal(t, []netip.Addr{netip.MustParseAddr("100.101.1.2"), netip.MustParseAddr("fd7a:115c:a1e0::5")}, got.ips)
}

func TestTailscaleAppBinaryRunsAsCLI(t *testing.T) {
	bin := fakeTailscale(t, `[ "$TAILSCALE_BE_CLI" = 1 ] && echo '{"BackendState":"Running","Self":{"TailscaleIPs":["100.101.1.2"]}}' || echo 'The Tailscale GUI failed to start'`)

	got := runTailscale(context.Background(), bin)

	assert.Equal(t, tailscaleSelf{installed: true, ips: []netip.Addr{netip.MustParseAddr("100.101.1.2")}}, got)
}

func TestTailscaleOutputThatIsNotJSON(t *testing.T) {
	keepsLast := fakeTailscale(t, `echo 'The Tailscale GUI failed to start'`)
	assert.Equal(t, tailscaleSelf{installed: true, failed: true}, runTailscale(context.Background(), keepsLast))

	exitsWithError := fakeTailscale(t, `echo 'failed to connect to local Tailscale service'; exit 1`)
	assert.Equal(t, tailscaleSelf{installed: true, reason: errTailscaleDown}, runTailscale(context.Background(), exitsWithError), "an error exit means no addresses, never the last ones")
}

func fakeTailscale(t *testing.T, script string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "Tailscale")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o755))
	return bin
}

func TestTailscaleCLIWithoutAddressesListensNowhere(t *testing.T) {
	tailnet := []netip.Addr{netip.MustParseAddr("100.101.1.2")}
	a := &app{upAddrs: func() ([]netip.Addr, error) { return tailnet, nil }}
	a.setTailscale(tailscaleSelf{installed: true, ips: tailnet})
	a.setTailscale(tailscaleSelf{installed: true, failed: true})
	ips, err := a.scanAddrs()
	require.NoError(t, err)
	assert.Equal(t, tailnet, ips, "a lookup that timed out keeps the last addresses")

	a.setTailscale(tailscaleSelf{installed: true})
	ips, err = a.scanAddrs()
	assert.Equal(t, noTailnetError{errNoTailnet}, err)
	assert.Empty(t, ips)
}

func TestStoppedTailscaleGivesItsReasonAndNoAddress(t *testing.T) {
	self, ok := parseTailscale([]byte(`{"BackendState":"Stopped","Self":{"DNSName":"mac.tail1.ts.net.","TailscaleIPs":["100.74.77.39","fd7a:115c:a1e0::5"]}}`))
	require.True(t, ok)
	assert.Equal(t, tailscaleSelf{reason: errTailscaleOff}, self)

	login, _ := parseTailscale([]byte(`{"BackendState":"NeedsLogin","Self":{"TailscaleIPs":["100.74.77.39"]}}`))
	assert.Equal(t, errTailscaleLogin, login.reason)

	a := &app{upAddrs: func() ([]netip.Addr, error) { return nil, nil }}
	self.installed = true
	a.setTailscale(self)
	l := newListeners(http.NotFoundHandler(), "", a.scanAddrs)
	l.start(0)
	t.Cleanup(l.stop)
	st := l.state()
	assert.Equal(t, listenState{err: errTailscaleOff, offline: true}, st)
}

func TestTailscaleAddressesNotOnAnInterfaceAreNotBound(t *testing.T) {
	v4, v6 := netip.MustParseAddr("100.74.77.39"), netip.MustParseAddr("fd7a:115c:a1e0::5")
	var present []netip.Addr
	a := &app{upAddrs: func() ([]netip.Addr, error) { return present, nil }}
	a.setTailscale(tailscaleSelf{installed: true, ips: []netip.Addr{v4, v6}})
	l := newListeners(http.NotFoundHandler(), "", a.scanAddrs)
	l.start(0)
	t.Cleanup(l.stop)
	assert.Equal(t, listenState{err: errTailscaleNotUp, offline: true}, l.state(), "no bind attempt, so no bind error")

	present = []netip.Addr{v6}
	ips, err := a.scanAddrs()
	require.NoError(t, err)
	assert.Equal(t, []netip.Addr{v6}, ips)
}

func TestTailnetStateSaysHowBadItIs(t *testing.T) {
	relay := tunnelStatus{State: tunnelConnected}
	cases := []struct {
		name    string
		st      status
		offline bool
		want    tailnetView
	}{
		{"access off", status{}, false, tailnetView{tailnetOff, severityNote, "Off"}},
		{"listening", status{Enabled: true, Port: 47621, Listening: []string{"100.1.2.3:47621"}, Hosts: []string{"mac.ts.net", "100.1.2.3"}}, false, tailnetView{tailnetOK, severityOK, "Listening on mac.ts.net:47621"}},
		{"stopped, relay connected", status{Enabled: true, Error: errTailscaleOff, Tunnel: relay}, true, tailnetView{tailnetOff, severityNote, "Tailscale is stopped on this Mac. Phones connect through the relay."}},
		{"stopped, relay connecting", status{Enabled: true, Error: errTailscaleOff, Tunnel: tunnelStatus{State: tunnelConnecting}}, true, tailnetView{tailnetOff, severityWarn, "Tailscale is stopped on this Mac. The relay path is still connecting."}},
		{"no path", status{Enabled: true, Error: errNoTailnet, Tunnel: tunnelStatus{State: tunnelError}}, true, tailnetView{tailnetOff, severityError, "No Tailscale address."}},
		{"bind error, no relay", status{Enabled: true, Error: "listen tcp 100.1.2.3:47621: bind: address already in use"}, false, tailnetView{tailnetError, severityError, "listen tcp 100.1.2.3:47621: bind: address already in use"}},
		{"bind error, relay connected", status{Enabled: true, Error: "listen tcp: busy", Tunnel: relay}, false, tailnetView{tailnetError, severityWarn, "listen tcp: busy"}},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, tailnetState(c.st, c.offline), c.name)
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{backend: &fakeBackend{}, kv: &memKV{data: map[string][]byte{}}, clock: &clock{now: time.Unix(1_800_000_000, 0)}, topics: &topicLog{}, watched: &watchLog{}}
	f.srv = &server{
		backend:  f.backend,
		devices:  newDeviceStore(f.kv, f.clock.Now),
		pairing:  newPairing(f.clock.Now),
		hub:      newHub(func() {}),
		identity: &identity{kv: f.kv, publish: f.topics.add, system: "Mac", comp: computer{ID: "cmp", Name: "Mac"}},
		relay:    newRelayClient(f.kv, http.DefaultClient),
		requests: newRequestLog(f.kv, f.clock.Now),
		presence: fixedPresence(false),
		quiet:    newQuietLog(f.kv, f.clock.Now),
		changed:  func() {},
		watching: f.watched.add,
		ping:     time.Hour,
		now:      f.clock.Now,
	}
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

func (f *fixture) postPair(t *testing.T, code, deviceID string) (int, reply) {
	t.Helper()
	res := f.post(t, "/v1/pair", "", pairRequest{Code: code, Device: deviceInfo{ID: deviceID}})
	defer res.Body.Close()
	var out reply
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	return res.StatusCode, out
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

func (f *fixture) rpcStatus(t *testing.T, token string) int {
	t.Helper()
	status, _ := f.call(t, token, "workspaces", nil)
	return status
}

func (f *fixture) post(t *testing.T, path, token string, body any) *http.Response {
	t.Helper()
	return post(t, f.ts.URL, path, token, body)
}

func (f *fixture) openEvents(t *testing.T, token, lastEventID string) (*http.Response, *bufio.Reader) {
	t.Helper()
	return openEvents(t, f.ts.URL, token, lastEventID)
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

func openEvents(t *testing.T, base, token, lastEventID string) (*http.Response, *bufio.Reader) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/v1/events", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if lastEventID != "" {
		req.Header.Set(lastEventHeader, lastEventID)
	}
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

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func ipNet(s string) *net.IPNet {
	return &net.IPNet{IP: net.ParseIP(s), Mask: net.CIDRMask(32, 32)}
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

func (b *fakeBackend) UIGet(context.Context, string) ([]pluginsdk.SlotView, error) {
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

func (b *fakeBackend) UISubscribe(_ context.Context, p pluginsdk.UISubscribe) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subs = append(b.subs, p)
	return "uisub_" + strconv.Itoa(len(b.subs)), nil
}

func (b *fakeBackend) UIUnsubscribe(_ context.Context, sub string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.unsubs = append(b.unsubs, sub)
	return nil
}

func (b *fakeBackend) uiCalls() ([]pluginsdk.UISubscribe, []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.subs), slices.Clone(b.unsubs)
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
	fail, entered, release := m.fail, m.entered, m.release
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

func (m *memKV) StorageDelete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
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

func parkedOnMutex(frame string) bool {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	for g := range strings.SplitSeq(string(buf), "\n\n") {
		if strings.Contains(g, "[sync.Mutex.Lock") && strings.Contains(g, frame) {
			return true
		}
	}
	return false
}

func (b *fakeBackend) holdNextRun() (entered, release chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runEntered, b.runRelease = make(chan struct{}), make(chan struct{})
	return b.runEntered, b.runRelease
}

func (b *fakeBackend) failNextRun(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runErr = err
}

func (m *memKV) holdNextSet() (entered, release chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entered, m.release = make(chan struct{}), make(chan struct{})
	return m.entered, m.release
}

func (m *memKV) failWith(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = err
}

func (m *memKV) get(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return string(m.data[key])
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

func (l *watchLog) all() []contract.RemoteWatching {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.list)
}

func (l *topicLog) add(topic string, _ any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.topics = append(l.topics, topic)
}

func (l *topicLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.topics)
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

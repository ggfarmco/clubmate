package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/people"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
)

var ownerHereSubject = pluginsdk.Subject{Kind: contract.KindApp, Person: contract.PersonOwner, Local: true}

// liveHost runs the whole plugin against the real core: its private pipe, its store and its socket.
// Only the key storage and the fingerprint of the machine are replaced.
type liveHost struct {
	t    *testing.T
	core *testutil.PluginHarness
	keys string
	fp   string
	g    *access
	conn *jsonrpc2.Conn
	done chan error
	logs *logs
	// fault runs around each question to the core about this computer or a device.
	fault func(p contract.AdmissionParams, ask func() (contract.AdmissionResult, error)) (contract.AdmissionResult, error)
}

type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) add(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
}

func (l *logs) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

func newLiveHost(t *testing.T) *liveHost {
	t.Helper()
	h := &liveHost{t: t, core: testutil.NewHarness(t), keys: filepath.Join(t.TempDir(), "keys"), fp: "machine-A", logs: &logs{}}
	h.core.Client(t)
	h.core.Child = func(int) bool { return true }
	t.Setenv("CLUBMATE_RUNTIME_DIR", h.core.Dirs.Runtime)
	t.Setenv("CLUBMATE_STATE_DIR", h.core.Dirs.State)
	t.Setenv("CLUBMATE_PLUGIN_STATE_DIR", t.TempDir())
	t.Setenv(testModeEnv, "1")
	t.Setenv(listenEnv, "127.0.0.1:0")
	logMu.Lock()
	old := logSink
	logSink = h.logs.add
	logMu.Unlock()
	t.Cleanup(func() {
		h.stop()
		logMu.Lock()
		logSink = old
		logMu.Unlock()
	})
	return h
}

func (h *liveHost) start() {
	h.t.Helper()
	h.g = newAccess()
	h.g.verifier = func(b hostBackend) machineVerifier {
		v := b.verifier()
		v.fingerprint = func(context.Context) (string, error) { return h.fp, nil }
		v.store = func(id string) keyStore { return testAccount{dir: h.keys, state: filepath.Dir(h.core.KVPath), id: id} }
		call := v.call
		v.call = func(ctx context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
			ask := func() (contract.AdmissionResult, error) { return call(ctx, p) }
			if h.fault != nil {
				return h.fault(p, ask)
			}
			return ask()
		}
		return v
	}
	coreSide, pluginSide := net.Pipe()
	ctx := rpc.WithRemoteInstance(context.Background(), testutil.AdmittedRemote{})
	h.conn = h.core.Srv.ServeConn(ctx, jsonrpc2.NewPlainObjectStream(coreSide), rpc.Caller{PluginID: "remote", PID: os.Getpid()})
	h.done = make(chan error, 1)
	g := h.g
	go func() {
		h.done <- pluginsdk.RunConn(context.Background(), pluginSide, pluginsdk.Plugin{Init: g.init, Command: g.command, BusEvent: g.busEvent, BusClosed: g.busClosed, Shutdown: g.shutdown})
	}()
	require.NoError(h.t, h.conn.Call(h.t.Context(), "plugin.initialize", map[string]any{"protocol": pluginsdk.ProtocolVersion, "pluginId": "remote"}, nil))
	<-g.ready
}

func (h *liveHost) stop() {
	if h.conn == nil {
		return
	}
	h.g.shutdown(context.Background(), nil)
	_ = h.conn.Close()
	<-h.done
	h.conn = nil
}

func (h *liveHost) run(id string, args any) (any, error) {
	raw, err := json.Marshal(args)
	require.NoError(h.t, err)
	return h.g.command(h.t.Context(), nil, pluginsdk.CommandRun{ID: id, Args: raw, By: ownerHereSubject})
}

func (h *liveHost) must(id string, args any) any {
	h.t.Helper()
	out, err := h.run(id, args)
	require.NoError(h.t, err)
	return out
}

func (h *liveHost) link(id string) url.Values {
	h.t.Helper()
	u, err := url.Parse(h.must(id, nil).(pairResult).Link)
	require.NoError(h.t, err)
	return u.Query()
}

func (h *liveHost) address() string {
	return "http://" + h.g.app().ln.state().listening[0]
}

func (h *liveHost) mac() []byte {
	key, err := h.g.app().tun.key(h.t.Context())
	require.NoError(h.t, err)
	return key.Public()
}

// withProxy puts a TLS proxy in front, set up as deploy/proxy says.
func withProxy(t *testing.T) *httptest.Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	at := ln.Addr().String()
	require.NoError(t, ln.Close())
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(&url.URL{Scheme: "http", Host: at})
		r.Out.Header.Set("X-Forwarded-For", "192.0.2.7")
	}}
	ts := httptest.NewTLSServer(proxy)
	t.Cleanup(ts.Close)
	t.Setenv(proxyEnv, at)
	t.Setenv(httpsEnv, ts.URL)
	return ts
}

type phone struct {
	id      string
	key     ed25519.PrivateKey
	token   string
	ticket  string
	line    contract.LineAdmission
	replace bool
}

func newPhone(id string) *phone {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	return &phone{id: id, key: key}
}

// channel is one protected exchange, whatever carries it.
type channel interface {
	noise() *tunnel.Channel
	ask(t *testing.T, method, path, token string, body []byte) (int, []byte)
}

type route func(t *testing.T, ticket string) channel

type socketRig struct{ *testLine }

func (s socketRig) noise() *tunnel.Channel { return s.ch }

func (s socketRig) ask(t *testing.T, method, path, token string, body []byte) (int, []byte) {
	t.Helper()
	header := map[string]string{}
	if token != "" {
		header["Authorization"] = "Bearer " + token
	}
	plain, flags, err := tunnel.PackRequest(tunnel.RequestHead{Method: method, Path: path, Header: header}, body, s.ch.Dict)
	require.NoError(t, err)
	frame, re, err := s.ch.SealRequest(flags, plain)
	require.NoError(t, err)
	s.re = re
	s.write(t, frame)
	m, err := readMessage(t.Context(), s.conn, s.ch)
	require.NoError(t, err)
	raw, out, err := tunnel.Unpack(m, s.ch.Dict, maxTunnelHead)
	require.NoError(t, err)
	var head tunnel.ReplyHead
	require.NoError(t, json.Unmarshal(raw, &head))
	return head.Status, out
}

type relayRig struct{ *fakePhone }

func (r relayRig) noise() *tunnel.Channel { return r.ch }

func (r relayRig) ask(t *testing.T, _, path, token string, body []byte) (int, []byte) {
	t.Helper()
	sealed, re := r.seal(t, path, token, body)
	res, err := r.do(t.Context(), "/v1/d/call", r.ch.ID, sealed)
	if err != nil || res.StatusCode != http.StatusOK {
		return 0, nil // The relay ended the line: the link is spent.
	}
	defer res.Body.Close()
	m, err := r.ch.ReadMessage(res.Body)
	if err != nil {
		return 0, nil
	}
	require.NoError(t, m.Answers(re, 0))
	raw, out, err := tunnel.Unpack(m, r.ch.Dict, tunnel.MaxMessage)
	require.NoError(t, err)
	var head tunnel.ReplyHead
	require.NoError(t, json.Unmarshal(raw, &head))
	return head.Status, out
}

func (h *liveHost) direct() route {
	return func(t *testing.T, _ string) channel {
		return socketRig{dialEdge(t, h.address(), http.DefaultClient, h.mac(), 1)}
	}
}

func (h *liveHost) proxied(ts *httptest.Server) route {
	return func(t *testing.T, _ string) channel {
		return socketRig{dialEdge(t, ts.URL, ts.Client(), h.mac(), 1)}
	}
}

func (h *liveHost) relayed(tr *testRelay) route {
	return func(t *testing.T, ticket string) channel {
		p := &fakePhone{base: tr.ts.URL, ticket: ticket}
		testutil.Eventually(t, func() bool { return p.open(t.Context(), t, h.mac()) == http.StatusOK }, 10*time.Second)
		return relayRig{p}
	}
}

func (p *phone) pairBody(ch channel, code, operation string) []byte {
	raw, _ := json.Marshal(pairRequest{Code: code, Device: deviceInfo{ID: p.id, Name: p.id, Model: "iPhone"}, Operation: operation, Replace: p.replace, Key: p.key.Public().(ed25519.PublicKey), Sign: ch.noise().Sign(p.key, p.id)})
	return raw
}

func (p *phone) pair(t *testing.T, to route, link url.Values) int {
	t.Helper()
	ch, operation := to(t, link.Get("pt")), strings.ToUpper(uuid.NewString())
	status, body := ch.ask(t, http.MethodPost, tunnel.PairPath, "", p.pairBody(ch, link.Get("c"), operation))
	if status == http.StatusOK {
		var out pairResponse
		require.NoError(t, json.Unmarshal(body, &out))
		require.Equal(t, operation, out.Admission.Operation)
		require.NotEmpty(t, out.Computer.ID)
		p.token, p.ticket, p.line = out.Token, out.RelayTicket, out.Admission
	}
	return status
}

func (p *phone) probe(t *testing.T, to route, protocol int) (int, tunnel.ProbeResult) {
	t.Helper()
	ch := to(t, p.ticket)
	raw, err := json.Marshal(map[string]any{"key": p.key.Public(), "sign": ch.noise().Sign(p.key, p.id), "protocol": protocol})
	require.NoError(t, err)
	status, body := ch.ask(t, http.MethodPost, tunnel.ProbePath, p.token, raw)
	var out tunnel.ProbeResult
	if status == http.StatusOK {
		require.NoError(t, json.Unmarshal(body, &out))
	}
	return status, out
}

// signIn opens a line and signs in to the real core through it.
func (p *phone) signIn(t *testing.T, to route, relayTicket string) (*testLine, int) {
	t.Helper()
	l := to(t, p.ticket).(socketRig)
	raw, err := json.Marshal(tunnel.StreamOpen{Key: p.key.Public().(ed25519.PublicKey), Sign: l.ch.Sign(p.key, p.id), RelayTicket: relayTicket})
	require.NoError(t, err)
	status, _ := l.ask(t, http.MethodGet, tunnel.StreamPath, p.token, raw)
	if status != http.StatusOK {
		return nil, status
	}
	l.write(t, l.seal(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"client.sign-in","params":{"app":{"build":"test","protocol":%d,"caps":["nav"]}}}`+"\n", contract.ClientProtocol)))
	m, err := readMessage(t.Context(), l.conn, l.ch)
	if err != nil {
		return nil, 0
	}
	body, err := l.ch.OpenChunk(m, l.re, 1, tunnel.MaxUp)
	require.NoError(t, err)
	require.Contains(t, string(body), `"result"`)
	return l.testLine, status
}

func TestOneOfManyWins(t *testing.T) {
	proxy := withProxy(t)
	h := newLiveHost(t)
	h.start()
	tr := newTestRelay(t)
	tr.limits.TicketsRate, tr.limits.TicketsBurst = 1000, 1000
	tr.cur.Store(tr.newRelay(t))
	h.must("remote.set-push-relay", map[string]string{"url": tr.ts.URL, "token": testMacToken})
	h.must("remote.set-tunnel", map[string]bool{"on": true})
	h.must("remote.enable", map[string]bool{"enabled": true})
	testutil.Eventually(t, func() bool { return h.g.app().tun.status().Connected }, 5*time.Second)
	link := h.link("remote.invite")
	routes := []route{h.direct(), h.proxied(proxy), h.relayed(tr)}
	type entry struct {
		ch   channel
		body []byte
	}
	var entries []entry
	for i := range 24 {
		p := newPhone(fmt.Sprintf("phone-%d", i))
		ch := routes[i%3](t, link.Get("pt"))
		entries = append(entries, entry{ch, p.pairBody(ch, link.Get("c"), uuid.NewString())})
	}
	results := make(chan int, len(entries))
	for _, e := range entries {
		go func() {
			status, _ := e.ch.ask(t, http.MethodPost, tunnel.PairPath, "", e.body)
			results <- status
		}()
	}
	count := map[int]int{}
	for range entries {
		count[<-results]++
	}
	require.Equal(t, 1, count[200], count)
	require.Equal(t, 23, count[409]+count[0], count)
	require.Len(t, h.g.app().devices(), 1)
}

// A check of the connection says which plugins of this computer do not run, and never passes for a silent core.
func TestProbeReadsTheCore(t *testing.T) {
	ts := withProxy(t)
	h := newLiveHost(t)
	var reads atomic.Int32
	hang := make(chan struct{})
	state := func(id, state, fault string) map[string]any {
		return map[string]any{"id": id, "state": state, "lastError": fault, "page": true, "manifest": map[string]any{"name": strings.ToUpper(id), "version": "1"}}
	}
	list := []any{state("agents", "failed", strings.Repeat("е", 400)), state("wiki", "running", ""), state("voice", "disabled", "")}
	h.core.Srv.SetPluginList(func() any {
		if reads.Add(1) > 1 {
			<-hang
		}
		return list
	})
	h.start()
	p := newPhone("phone")
	require.Equal(t, 200, p.pair(t, h.proxied(ts), h.link("remote.pair")))
	status, _ := newPhone("stranger").probe(t, h.proxied(ts), 2)
	require.Equal(t, 401, status)
	status, out := p.probe(t, h.proxied(ts), 0)
	require.Equal(t, 200, status)
	require.Equal(t, tunnel.ProbeResult{Path: out.Path, Step: "hello", Reason: "appTooOld"}, out)
	require.Zero(t, reads.Load())
	before := h.g.app().devices()
	_, out = p.probe(t, h.proxied(ts), 2)
	require.Equal(t, "events", out.Step)
	require.Empty(t, out.Reason)
	require.Len(t, out.Plugins, 1)
	require.Equal(t, "AGENTS", out.Plugins[0].Name)
	require.True(t, out.Plugins[0].Page)
	require.LessOrEqual(t, len(out.Plugins[0].LastError), maxProbeLastError+len("…"))
	_, out = p.probe(t, h.proxied(ts), 2)
	close(hang)
	require.Equal(t, "coreSilent", out.Reason)
	require.Nil(t, out.Plugins)
	require.Equal(t, before, h.g.app().devices())
}

func TestPairingFaults(t *testing.T) {
	h := newLiveHost(t)
	mode := ""
	var mu sync.Mutex
	set := func(m string) { mu.Lock(); mode = m; mu.Unlock() }
	h.fault = func(p contract.AdmissionParams, ask func() (contract.AdmissionResult, error)) (contract.AdmissionResult, error) {
		mu.Lock()
		m := mode
		mu.Unlock()
		if p.Device == nil || p.Action == contract.AdmissionBind && m == "" {
			return ask()
		}
		switch m {
		case "lost":
			_, _ = ask()
			return contract.AdmissionResult{}, context.DeadlineExceeded
		case "down":
			return contract.AdmissionResult{}, context.DeadlineExceeded
		}
		return ask()
	}
	h.start()
	direct := h.direct()
	p := newPhone("phone")
	set("lost")
	link := h.link("remote.pair")
	require.Equal(t, 503, p.pair(t, direct, link))
	require.Empty(t, h.g.app().devices())
	set("")
	testutil.Eventually(t, func() bool { return len(h.g.app().devices()) == 1 }, 5*time.Second)
	require.Equal(t, 409, p.pair(t, direct, link))
	p.replace = true
	require.Equal(t, 200, p.pair(t, direct, h.link("remote.pair")))
	line, _ := p.signIn(t, direct, "")
	require.NotNil(t, line)
	set("down")
	_, err := h.run("remote.revoke", map[string]string{"device": "phone"})
	require.Error(t, err)
	line.closed(t)
	status, _ := p.probe(t, direct, 1)
	require.Equal(t, 401, status, "a revoke that the core did not confirm still closes the device here")
	q := newPhone("phone")
	link = h.link("remote.pair")
	require.Equal(t, 503, q.pair(t, direct, link), "the old revoke is still open")
	set("")
	testutil.Eventually(t, func() bool { return q.pair(t, direct, link) == 200 }, 5*time.Second)
	set("lost")
	q.replace = true
	require.Equal(t, 503, q.pair(t, direct, h.link("remote.pair")))
	_, err = h.run("remote.revoke", map[string]string{"device": "phone"})
	require.Error(t, err)
	require.Empty(t, h.g.app().devices())
	set("")
	link = h.link("remote.pair")
	testutil.Eventually(t, func() bool { return q.pair(t, direct, link) == 200 }, 5*time.Second)
	testutil.Never(t, func() bool { return len(h.g.app().devices()) != 1 }, 2*settleWait)
	status, _ = q.probe(t, direct, 1)
	require.Equal(t, 200, status)

	link = h.link("remote.invite")
	h.must("remote.cancel-invite", nil)
	require.Equal(t, 410, newPhone("late").pair(t, direct, link))
	link = h.link("remote.invite")
	h.g.pairing.now = func() time.Time { return time.Now().Add(tunnel.InvitationLifetime) }
	require.Equal(t, 410, newPhone("late").pair(t, direct, link))
	h.g.pairing.now = time.Now
	older := link
	h.link("remote.invite")
	require.Equal(t, 403, newPhone("late").pair(t, direct, older))

	h.stop()
	h.start()
	status, _ = q.probe(t, h.direct(), 1)
	require.Equal(t, 200, status, "a restart keeps the pairing")
	require.Equal(t, 403, newPhone("late").pair(t, h.direct(), link))
	line, _ = q.signIn(t, h.direct(), "")
	require.NotNil(t, line)
	h.fp = "machine-B"
	h.g.app().tun.loseProof(t.Context())
	line.closed(t)
	testutil.Eventually(t, func() bool { return h.g.app() == nil && h.g.status().Access.State == accessDenied }, 5*time.Second)
	for _, id := range []string{"remote.pair", "remote.enable", "remote.devices", "remote.set-tunnel"} {
		_, err := h.run(id, map[string]any{"device": "phone", "enabled": true, "url": "https://relay.invalid", "token": "t"})
		require.Error(t, err, id)
	}
	require.Equal(t, []string{}, h.g.status().Listening)
	h.fp = "machine-A"
	h.must("remote.verify", nil)
	status, _ = q.probe(t, h.direct(), 1)
	require.Equal(t, 200, status, "the pairing is back with the proof")
	text := h.logs.text()
	for _, secret := range []string{tokenPrefix, ticketPrefix, link.Get("c")} {
		require.NotContains(t, text, secret)
	}
}

func (h *liveHost) legacy(pin []byte, enabled bool, key *tunnel.Static) {
	t := h.t
	for _, ns := range []string{"core", "remote"} {
		keys, err := h.core.KV.List(t.Context(), ns, "")
		require.NoError(t, err)
		for _, k := range keys {
			require.NoError(t, h.core.KV.Delete(t.Context(), ns, k))
		}
	}
	set := func(ns, k string, v any) { require.NoError(t, h.core.KV.Set(t.Context(), ns, k, mustJSON(t, v))) }
	set("core", "computer", contract.Computer{ID: "A"})
	set("remote", "computer", contract.Computer{ID: "A"})
	set("remote", "enabled", enabled)
	set("remote", "device/phone", map[string]string{"id": "phone", "name": "Phone", "tokenHash": hashToken("secret"), "ticketHash": hashToken("original")})
	set("core", "device.phone", people.Device{ID: "phone", Person: contract.PersonOwner, PublicKey: pin})
	v, err := testAccount{dir: h.keys, state: filepath.Dir(h.core.KVPath), id: "A"}.open()
	require.NoError(t, err)
	require.NoError(t, saveStatic(t.Context(), v.primary, key))
	c, err := core.OpenComputer(t.Context(), h.core.KV)
	require.NoError(t, err)
	rpc.WithComputer(c)(h.core.Srv)
}

// A pairing of main: a token without the prefix of today, a relay ticket, and a key that the core pinned or not.
func TestPairingOfMain(t *testing.T) {
	for _, pinned := range []bool{true, false} {
		pub, key, err := ed25519.GenerateKey(nil)
		require.NoError(t, err)
		mac := staticFor(t)
		h := newLiveHost(t)
		if pinned {
			h.legacy(pub, true, mac)
		} else {
			h.legacy(nil, true, mac)
		}
		h.start()
		require.Equal(t, accessPhone, h.g.status().Access.State)
		require.NoError(t, witnessServer().serveWitness(t.Context(), h.g.verifier(hostBackend{host: h.g.host}), testCode, phoneFor(t, mac.Public(), key)))
		h.must("remote.verify", nil)
		p := &phone{id: "phone", key: key, token: "secret"}
		wrong := &phone{id: "phone", key: newPhone("x").key, token: "secret"}
		_, status := wrong.signIn(t, h.direct(), "original")
		require.Equal(t, 403, status)
		require.Equal(t, "Phone", h.g.app().devices()[0].Name)
		line, status := p.signIn(t, h.direct(), "original")
		require.Equal(t, 200, status)
		require.NotNil(t, line)
		h.stop()
		h.start()
		line, status = p.signIn(t, h.direct(), "")
		require.Equal(t, 200, status, "after a restart")
		h.must("remote.revoke", map[string]string{"device": "phone"})
		line.closed(t)
		_, status = p.signIn(t, h.direct(), "original")
		require.Equal(t, 401, status)
		h.stop()
	}
}

// A computer and a phone that knew only the relay: an update must not cost them the pairing.
func TestConfirmThroughTheRelay(t *testing.T) {
	t.Setenv(testModeEnv, "1")
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	mac, tr := staticFor(t), newTestRelay(t)
	tr.writeTickets(t, "original")
	tr.cur.Store(tr.newRelay(t))
	h := newLiveHost(t)
	h.legacy(pub, true, mac)
	for k, v := range map[string]any{pushRelayModeKey: relayManual, pushRelayURLKey: tr.ts.URL, pushRelayTokenKey: testMacToken, tunnelOnKey: true} {
		require.NoError(t, h.core.KV.Set(t.Context(), "remote", k, mustJSON(t, v)))
	}
	h.start()
	link, err := url.Parse(h.must("remote.recover", nil).(recoverResult).Link)
	require.NoError(t, err)
	code := link.Query().Get("c")

	p := &fakePhone{base: tr.ts.URL, ticket: "original"}
	open := func() {
		testutil.Eventually(t, func() bool { return p.open(t.Context(), t, mac.Public()) == http.StatusOK }, 10*time.Second)
	}
	open()
	head, _ := p.call(t, "/v1/rpc", "secret", nil)
	require.Equal(t, http.StatusServiceUnavailable, head.Status, "nothing else is open, and the phone does not forget its pairing")
	head, body := p.call(t, tunnel.WitnessPath, "", nil)
	require.Equal(t, http.StatusPreconditionRequired, head.Status)
	proof := witnessProof{Device: "phone", PublicKey: pub, Ticket: "original"}
	require.NoError(t, json.Unmarshal(body, &proof))
	require.Equal(t, p.ch.CodeProof(code, codeOfComputer), proof.Code)
	send := func(code string) int {
		proof.Signature, proof.Code = p.ch.Sign(key, "phone"), p.ch.CodeProof(code, codeOfPhone)
		head, _ := p.call(t, tunnel.WitnessPath, "secret", mustJSON(t, proof))
		return head.Status
	}
	require.Equal(t, http.StatusForbidden, send("another code"))
	require.Zero(t, tr.puts.Load(), "the relay keeps the tickets of all phones until the computer is accepted")
	require.Equal(t, http.StatusNoContent, send(code))
	testutil.Eventually(t, func() bool { return h.g.status().Access.State == accessReady }, 10*time.Second)
	require.Equal(t, "Phone", h.g.app().devices()[0].Name)
	h.stop()
}

// While the core is silent about one device, the others go on. A revoke that it never took is made after a restart,
// and the device does not get in before that.
func TestRevokeWithASilentCore(t *testing.T) {
	h := newLiveHost(t)
	var silent atomic.Bool
	asked := make(chan struct{}, 16)
	h.fault = func(p contract.AdmissionParams, ask func() (contract.AdmissionResult, error)) (contract.AdmissionResult, error) {
		if silent.Load() && p.Device != nil {
			asked <- struct{}{}
			time.Sleep(pairWait)
			return contract.AdmissionResult{}, context.DeadlineExceeded
		}
		return ask()
	}
	h.start()
	gone, other := newPhone("gone"), newPhone("other")
	for _, p := range []*phone{gone, other} {
		require.Equal(t, 200, p.pair(t, h.direct(), h.link("remote.invite")))
	}
	silent.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := h.run("remote.revoke", map[string]string{"device": "gone"})
		done <- err
	}()
	<-asked
	_, status := other.signIn(t, h.direct(), "")
	require.Equal(t, 200, status)
	select {
	case <-done:
		t.Fatal("the other device waited for the answer about the first one")
	default:
	}
	require.ErrorIs(t, <-done, errUnsettled)
	h.stop()
	h.start()
	_, status = gone.signIn(t, h.direct(), "")
	require.Equal(t, 401, status)
	_, err := h.run("remote.tunnel-rotate", nil)
	require.ErrorIs(t, err, errChanging)
	silent.Store(false)
	testutil.Eventually(t, func() bool { return !h.g.app().srv.changing() }, 3*pairWait)
	h.stop()
	h.start()
	require.Len(t, h.g.app().devices(), 1)
	_, status = other.signIn(t, h.direct(), "")
	require.Equal(t, 200, status)
}

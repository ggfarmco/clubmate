package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/contract"
	"clubmate/pkg/tunnel"
)

func edgeFixture(t *testing.T) (*server, []byte) {
	key, err := tunnel.NewStatic()
	require.NoError(t, err)
	p := newPairing(time.Now)
	return &server{access: func() bool { return true }, now: time.Now, pairing: p, attempts: newAttemptBudget(p), tun: verifiedTestTunnel(t, key, time.Now)}, key.Public()
}

// Stand-in for the proof receivers owned by host and pair. Check that the
// signature is bound to this handshake and that only the TCP source survives.
func proofReceiver() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l := linkFrom(r.Context())
		var proof tunnel.StreamOpen
		if l == nil || r.RemoteAddr != "127.0.0.1:0" || json.NewDecoder(r.Body).Decode(&proof) != nil || !l.ch.Signed(proof.Key, "phone", proof.Sign) {
			w.WriteHeader(403)
			return
		}
		w.WriteHeader(200)
	})
}

func dialEdge(t *testing.T, base string, client *http.Client, mac []byte, i int) *testLine {
	t.Helper()
	hdr := http.Header{}
	hdr.Set("X-Forwarded-For", fmt.Sprintf("192.0.2.%d", i))
	hdr.Add("X-Forwarded-For", "192.0.2.254")
	hdr.Set("Forwarded", "for=192.0.2.33")
	hdr.Set("X-Real-IP", "192.0.2.34")
	c, _, err := websocket.Dial(t.Context(), base+tunnel.StreamPath, &websocket.DialOptions{HTTPClient: client, HTTPHeader: hdr})
	require.NoError(t, err)
	t.Cleanup(func() { c.CloseNow() })
	l := &testLine{conn: c}
	hs, first, err := tunnel.Initiate(mac, nil, nil, "")
	require.NoError(t, err)
	l.write(t, first)
	reply, err := readFrame(t.Context(), c)
	require.NoError(t, err)
	l.ch, err = hs.Finish(tunnel.SocketChannel(first), reply)
	require.NoError(t, err)
	l.ch.Strict()
	return l
}

func edgeRequest(t *testing.T, l *testLine, path string, body []byte) int {
	t.Helper()
	return edgeRequestWithToken(t, l, path, body, "")
}

func edgeRequestWithToken(t *testing.T, l *testLine, path string, body []byte, token string) int {
	t.Helper()
	method := http.MethodPost
	if path == tunnel.StreamPath || path == tunnel.StreamPath+"?probe=1" {
		method = http.MethodGet
	}
	header := map[string]string{"X-Forwarded-For": "203.0.113.1"}
	if token != "" {
		header["Authorization"] = "Bearer " + token
	}
	plain, flags, err := tunnel.PackRequest(tunnel.RequestHead{Method: method, Path: path, Header: header}, body, l.ch.Dict)
	require.NoError(t, err)
	frame, re, err := l.ch.SealRequest(flags, plain)
	require.NoError(t, err)
	l.re = re
	l.write(t, frame)
	m, err := readMessage(t.Context(), l.conn, l.ch)
	require.NoError(t, err)
	require.NoError(t, m.Answers(re, 0))
	raw, _, err := tunnel.Unpack(m, l.ch.Dict, maxTunnelHead)
	require.NoError(t, err)
	var reply tunnel.ReplyHead
	require.NoError(t, json.Unmarshal(raw, &reply))
	return reply.Status
}

func exerciseSocket(t *testing.T, base string, client *http.Client, mac []byte) {
	t.Helper()
	other, err := tunnel.NewStatic()
	require.NoError(t, err)
	c, _, err := websocket.Dial(t.Context(), base+tunnel.StreamPath, &websocket.DialOptions{HTTPClient: client})
	require.NoError(t, err)
	defer c.CloseNow()
	_, first, err := tunnel.Initiate(other.Public(), nil, nil, "")
	require.NoError(t, err)
	require.NoError(t, c.Write(t.Context(), websocket.MessageBinary, first))
	_, _, err = c.Read(t.Context())
	require.Equal(t, websocket.StatusPolicyViolation, websocket.CloseStatus(err))
	res, err := client.Post(base+tunnel.PairPath, "application/json", nil)
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, 403, res.StatusCode)
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	l := dialEdge(t, base, client, mac, 1)
	body, err := json.Marshal(tunnel.StreamOpen{Key: pub, Sign: l.ch.Sign(key, "phone")})
	require.NoError(t, err)
	require.Equal(t, 200, edgeRequest(t, l, tunnel.PairPath, body))
	l.closed(t)
	for i, path := range []string{tunnel.WitnessPath, tunnel.StreamUpPath, "/v2/key"} {
		l = dialEdge(t, base, client, mac, i+2)
		require.Equal(t, 403, edgeRequest(t, l, path, body))
		l.closed(t)
	}
	for i := range 11 {
		l = dialEdge(t, base, client, mac, i+5)
		want := 403
		if i == 10 {
			want = 429
		}
		require.Equal(t, want, edgeRequest(t, l, []string{tunnel.ProbePath, tunnel.PairPath, tunnel.StreamPath}[i%3], body), i)
		l.closed(t)
	}
}

func TestProtectedRequests(t *testing.T) {
	s, key := edgeFixture(t)
	ts := httptest.NewServer(s.directHandler(proxyConfig{}, proofReceiver()))
	defer ts.Close()
	exerciseSocket(t, ts.URL, ts.Client(), key)
}

// Anybody can open the address from the internet, and a revoke waits for the lock of the key.
func TestStrangersNeverReadTheKey(t *testing.T) {
	s, _ := edgeFixture(t)
	var reads atomic.Int32
	fingerprint := s.tun.machine.verifier.fingerprint
	s.tun.machine.verifier.fingerprint = func(ctx context.Context) (string, error) {
		reads.Add(1)
		return fingerprint(ctx)
	}
	ts := httptest.NewServer(s.directHandler(proxyConfig{}, proofReceiver()))
	defer ts.Close()
	other, err := tunnel.NewStatic()
	require.NoError(t, err)
	_, first, err := tunnel.Initiate(other.Public(), nil, nil, "")
	require.NoError(t, err)
	dial := func() (*websocket.Conn, error) {
		c, _, err := websocket.Dial(t.Context(), ts.URL+tunnel.StreamPath, nil)
		return c, err
	}
	for _, frame := range [][]byte{{tunnel.Version}, first, make([]byte, helloLimit+1)} {
		c, err := dial()
		require.NoError(t, err)
		_ = c.Write(t.Context(), websocket.MessageBinary, frame)
		_, _, err = c.Read(t.Context())
		require.Error(t, err)
	}
	require.Zero(t, reads.Load())
	for range openingLimitPerAddress {
		c, err := dial()
		require.NoError(t, err)
		defer c.CloseNow()
	}
	_, err = dial()
	require.Error(t, err)
}

func TestRelayBudgetAndExpiry(t *testing.T) {
	require.Equal(t, int64(34<<20), tunnelrelay.DefaultLimits().MacBuffered)
	require.Equal(t, 55*time.Second, tunnelrelay.Liveness)
	q := pushQueue{busy: true, size: maxQueued - (maxServing+1)*pushItemHead - 1}
	require.NoError(t, q.add(t.Context(), macConn{}, false, tunnel.PushItem{Data: []byte{1}}))
	require.ErrorIs(t, q.add(t.Context(), macConn{}, false, tunnel.PushItem{Data: []byte{2}}), errQueueFull)
	end := tunnel.PushItem{Kind: tunnel.PushEnd}
	for range maxServing - 1 {
		require.NoError(t, q.add(t.Context(), macConn{}, true, end))
	}
	end.Data = []byte{3}
	require.NoError(t, q.add(t.Context(), macConn{}, true, end))
	require.Equal(t, 32<<20, q.size)
	require.Empty(t, q.items[len(q.items)-1].Data)
	require.ErrorIs(t, q.add(t.Context(), macConn{}, true, end), errQueueFull)
	_, _, taken := nextBatch(q.items, maxQueued)
	require.Equal(t, (maxServing+1)*pushItemHead+1, taken)
	now := time.Now()
	s := newSessions(nil, nil, func() time.Time { return now })
	s.add("a", &tunnel.Channel{}, false)
	_, active, done := s.begin(t.Context(), tunnel.ReqFrame{Ch: "a", ID: "one"})
	defer done()
	now = now.Add(24 * time.Hour)
	ch, _, _ := s.begin(t.Context(), tunnel.ReqFrame{Ch: "a", ID: "two"})
	require.Nil(t, ch)
	require.ErrorIs(t, active.Err(), context.Canceled)
}

// Use the same stream writer and upstream reader as line, with no RPC backend.
func exerciseInterrupts(t *testing.T, p proxyConfig, base string, client *http.Client) {
	t.Helper()
	s, mac := edgeFixture(t)
	exits := make(chan error, 4)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := linkFrom(r.Context()).up
		w.WriteHeader(200)
		rc := http.NewResponseController(w)
		if err := rc.Flush(); err != nil {
			exits <- err
			return
		}
		var mode [1]byte
		if _, err := io.ReadFull(up, mode[:]); err != nil {
			exits <- err
			return
		}
		if mode[0] == 's' {
			block := make([]byte, tunnel.StreamChunk)
			rand.Read(block)
			for range 512 {
				if _, err := w.Write(block); err != nil {
					exits <- err
					return
				}
				if err := rc.Flush(); err != nil {
					exits <- err
					return
				}
			}
			exits <- nil
			return
		}
		_, err := w.Write(mode[:])
		if err == nil {
			err = rc.Flush()
		}
		exits <- err
	})
	addr := "127.0.0.1:0"
	if p.Listen.IsValid() {
		addr = p.Listen.String()
	}
	ln := newListeners(t.Context(), s.directHandler(p, h), addr, nil)
	require.True(t, ln.start(0), ln.state().err)
	defer ln.stop()
	if base == "" {
		base = "http://" + ln.state().listening[0]
	}
	open := func() *testLine {
		l := dialEdge(t, base, client, mac, 1)
		require.Equal(t, 200, edgeRequest(t, l, tunnel.StreamPath, nil))
		return l
	}
	wait := func(d time.Duration) error {
		select {
		case err := <-exits:
			return err
		case <-time.After(d):
			t.Fatal("stream still open")
			return nil
		}
	}
	neighbor := open()
	broken := open()
	broken.conn.CloseNow()
	require.Error(t, wait(3*time.Second))
	slow := open()
	slow.write(t, slow.seal(t, "s"))
	neighbor.write(t, neighbor.seal(t, "n"))
	m, err := readMessage(t.Context(), neighbor.conn, neighbor.ch)
	require.NoError(t, err)
	b, err := neighbor.ch.OpenChunk(m, neighbor.re, 1, 1<<10)
	require.NoError(t, err)
	require.Equal(t, "n", string(b))
	require.NoError(t, wait(time.Second))
	require.ErrorIs(t, wait(20*time.Second), context.DeadlineExceeded)
	slow.conn.CloseNow()
	cut, _, err := websocket.Dial(t.Context(), base+tunnel.StreamPath, &websocket.DialOptions{HTTPClient: client})
	require.NoError(t, err)
	defer cut.CloseNow()
	pending := open()
	ln.stop()
	require.Error(t, wait(2*time.Second))
	pending.closed(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, _, err = cut.Read(ctx)
	require.Error(t, err)
	require.NoError(t, ctx.Err())
	require.Equal(t, websocket.StatusCode(-1), websocket.CloseStatus(err))
}

func TestInterruptedSockets(t *testing.T) {
	exerciseInterrupts(t, proxyConfig{}, "", http.DefaultClient)
}

func TestPinRecoveryAndMixedFailures(t *testing.T) {
	exercisePinRecovery(t, proxyConfig{}, "", http.DefaultClient)
}

func TestWitnessOnlyHistoricalKeyAndSharedBudget(t *testing.T) {
	s, normal := edgeFixture(t)
	historical, err := tunnel.NewStatic()
	require.NoError(t, err)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-For") != "" || r.RemoteAddr != "100.64.1.1:0" || linkFrom(r.Context()) == nil {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(401)
	})
	direct := s.directHandler(proxyConfig{}, inner)
	// Simulate the tailnet interface on a loopback-only test server.
	tail := func(h http.Handler) *httptest.Server {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.RemoteAddr = "100.64.1.1:1234"
			h.ServeHTTP(w, r)
		}))
		t.Cleanup(ts.Close)
		return ts
	}
	host := tail(direct)
	for i := range 9 {
		l := dialEdge(t, host.URL, host.Client(), normal, i)
		require.Equal(t, 401, edgeRequest(t, l, tunnel.PairPath, nil))
		l.closed(t)
	}
	s.pairing.issue(false)
	restricted := &server{attempts: s.attempts, now: s.now}
	witness := restricted.witnessHandler(historical, inner)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, tunnel.StreamPath, nil)
	r.RemoteAddr = "127.0.0.1:21"
	witness.ServeHTTP(w, r)
	require.Equal(t, 403, w.Code)
	verify := tail(witness)
	for _, path := range []string{tunnel.PairPath, tunnel.StreamPath, tunnel.ProbePath, tunnel.WitnessPath} {
		l := dialEdge(t, verify.URL, verify.Client(), historical.Public(), 1)
		want := 403
		if path == tunnel.WitnessPath {
			want = 401
		}
		require.Equal(t, want, edgeRequest(t, l, path, nil))
		l.closed(t)
	}
	l := dialEdge(t, host.URL, host.Client(), normal, 11)
	require.Equal(t, 429, edgeRequest(t, l, tunnel.StreamPath, nil))
	l.closed(t)
}

func TestSilentLineBeforeSignIn(t *testing.T) {
	f, _ := newTunnelFixture(t)
	tc := newTestTunnel(t, f, fileStore{path: filepath.Join(t.TempDir(), "key")})
	require.NoError(t, tc.configure(t.Context(), true))
	token := f.pair(t, "phone")
	line := openLine(t, f, macKey(t, tc), token)
	ctx, cancel := context.WithTimeout(t.Context(), lineSetup+3*time.Second)
	defer cancel()
	start := time.Now()
	for {
		_, _, err := line.conn.Read(ctx)
		if err != nil {
			break
		}
	}
	require.NoError(t, ctx.Err())
	require.GreaterOrEqual(t, time.Since(start), lineSetup-time.Second)
}

func TestSwiftPathProbeOnlyUsesReadOnlyReceiver(t *testing.T) {
	s, key := edgeFixture(t)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != tunnel.ProbePath || linkFrom(r.Context()).up != nil {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(200)
	})
	ts := httptest.NewServer(s.directHandler(proxyConfig{}, h))
	defer ts.Close()
	l := dialEdge(t, ts.URL, ts.Client(), key, 1)
	require.Equal(t, 200, edgeRequest(t, l, tunnel.StreamPath+"?probe=1", nil))
	l.closed(t)
}

type retryPinBackend struct {
	backend
	calls atomic.Int32
}

func (b *retryPinBackend) PinDevice(ctx context.Context, p contract.DevicePinParams) (contract.DevicePinResult, error) {
	n := b.calls.Add(1)
	if n <= 10 || n == 13 {
		return contract.DevicePinResult{}, context.DeadlineExceeded
	}
	if n == 12 {
		return contract.DevicePinResult{ProofRequired: true}, nil
	}
	return b.backend.PinDevice(ctx, p)
}

func exercisePinRecovery(t *testing.T, p proxyConfig, base string, client *http.Client) {
	t.Helper()
	f := newFixture(t)
	token := f.pair(t, "phone")
	host, err := tunnel.NewStatic()
	require.NoError(t, err)
	s := f.srv
	s.tun = verifiedTestTunnel(t, host, s.now)
	s.attempts = newAttemptBudget(s.pairing)
	b := &retryPinBackend{backend: s.backend}
	s.backend = b
	addr := "127.0.0.1:0"
	if p.Listen.IsValid() {
		addr = p.Listen.String()
	}
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tunnel.ProbePath {
			return
		} // Simulate cancellation before a verdict.
		s.handler().ServeHTTP(w, r)
	})
	ln := newListeners(t.Context(), s.directHandler(p, inner), addr, nil)
	require.True(t, ln.start(0), ln.state().err)
	defer ln.stop()
	if base == "" {
		base = "http://" + ln.state().listening[0]
	}
	pub, key := phoneKey.Public().(ed25519.PublicKey), phoneKey
	attempt := func(bearer, id string, want int) {
		t.Helper()
		l := dialEdge(t, base, client, host.Public(), 1)
		body, err := json.Marshal(tunnel.StreamOpen{Key: pub, Sign: l.ch.Sign(key, id)})
		require.NoError(t, err)
		require.Equal(t, want, edgeRequestWithToken(t, l, tunnel.StreamPath, body, bearer))
		if want == 200 {
			l.conn.CloseNow()
		} else {
			l.closed(t)
		}
		f.clock.add(15 * time.Second)
	}
	for range 10 {
		attempt(token, "phone", 503)
	}
	attempt(token, "phone", 200)
	require.Equal(t, int32(11), b.calls.Load())
	for range 4 {
		attempt("invalid", "phone", 401)
		attempt(token, "other", 403)
	}
	attempt("invalid", "phone", 401)
	// Nine actual denials must survive all three non-verdicts.
	attempt(token, "phone", 428)
	attempt(token, "phone", 503)
	probe := dialEdge(t, base, client, host.Public(), 2)
	require.Equal(t, 503, edgeRequest(t, probe, tunnel.ProbePath, nil))
	probe.closed(t)
	attempt(token, "phone", 200)
	attempt(token, "other", 403)
	attempt(token, "phone", 429)
	require.Equal(t, int32(14), b.calls.Load())
	f.clock.add(time.Hour)
	attempt(token, "phone", 200)
}

type unavailableHostKey struct{ keyStore }

func (unavailableHostKey) attach(context.Context, kvStore) (*machineCheck, error) {
	return nil, errAdmission
}

func TestHostKeyReadFailure(t *testing.T) {
	s, _ := edgeFixture(t)
	s.tun = &tunnelClient{keys: unavailableHostKey{}}
	ts := httptest.NewServer(s.directHandler(proxyConfig{}, proofReceiver()))
	defer ts.Close()
	c, _, err := websocket.Dial(t.Context(), ts.URL+tunnel.StreamPath, nil)
	require.NoError(t, err)
	defer c.CloseNow()
	require.NoError(t, c.Write(t.Context(), websocket.MessageBinary, []byte("a first message")))
	_, _, err = c.Read(t.Context())
	require.Equal(t, websocket.StatusInternalError, websocket.CloseStatus(err))
}

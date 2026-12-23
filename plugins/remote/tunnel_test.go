package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/tunnel"
)

const (
	testMacToken = "cmr_test"
	testTicket   = "cmk_test"
)

type testRelay struct {
	ts      *httptest.Server
	tickets string
	cur     atomic.Pointer[tunnelrelay.Relay]
	push    *fakeRelay
	limits  tunnelrelay.Limits
	puts    atomic.Int32
}

type fakePhone struct {
	base   string
	ticket string
	ch     *tunnel.Channel
}

func TestTunnelCarriesHelloAndCommands(t *testing.T) {
	f, tr := newTunnelFixture(t)
	tc := newTestTunnel(t, f, fileStore{path: filepath.Join(t.TempDir(), "key")})
	require.NoError(t, tc.configure(t.Context(), true))
	token := f.pair(t, "phone")
	phone := openPhone(t, tr, macKey(t, tc))
	big := make([]byte, 100<<10)
	_, err := rand.Read(big)
	require.NoError(t, err)

	hs, hello := phone.rpc(t, token, "hello", nil)
	cs, said := phone.rpc(t, token, "command", map[string]any{"id": "agents.sessions", "requestId": "r1"})
	bs, _ := phone.rpc(t, token, "command", map[string]any{"id": "agents.sessions", "args": map[string]string{"blob": hex.EncodeToString(big)}})

	assert.Equal(t, [3]int{200, 200, 200}, [3]int{hs.Status, cs.Status, bs.Status})
	assert.Contains(t, string(hello.Result), `"id":"cmp"`)
	assert.JSONEq(t, `{"ran":"agents.sessions"}`, string(said.Result))
	runs := f.backend.calls()
	require.Len(t, runs, 2)
	assert.Contains(t, runs[1].args, hex.EncodeToString(big))
	assert.Equal(t, tunnelStatus{On: true, URL: tr.ts.URL, Connected: true, Channels: 1, State: tunnelConnected, Detail: "Connected through " + relayHost(tr.ts.URL)}, tc.status())
}

func newTunnelFixture(t *testing.T) (*fixture, *testRelay) {
	t.Helper()
	t.Setenv(testModeEnv, "1")
	f := newFixture(t)
	tr := newTestRelay(t)
	require.NoError(t, f.srv.relay.configure(t.Context(), tr.ts.URL, testMacToken))
	return f, tr
}

func newTestTunnel(t *testing.T, f *fixture, keys keyStore) *tunnelClient {
	t.Helper()
	tc := newTunnelClient(context.Background(), f.srv.relay, f.kv, keys, f.srv.handler(), func() {})
	tc.backoffFirst, tc.backoffMax = 10*time.Millisecond, 50*time.Millisecond
	tc.allowed = true
	tc.tickets = func(keep ...string) []tunnelrelay.Ticket {
		return append(f.srv.ticketSet(keep...), tunnelrelay.Ticket{Hash: hashToken(testTicket)})
	}
	tc.sess.classify = func(hash string) ticketKind {
		if hash == hashToken(testTicket) {
			return ticketDevice
		}
		return f.srv.ticketKind(hash)
	}
	tc.now = f.clock.Now
	f.srv.tun = tc
	t.Cleanup(tc.stop)
	return tc
}

func macKey(t *testing.T, tc *tunnelClient) []byte {
	t.Helper()
	s, err := tc.key(t.Context())
	require.NoError(t, err)
	return s.Public()
}

func newTestRelay(t *testing.T) *testRelay {
	t.Helper()
	tr := &testRelay{tickets: filepath.Join(t.TempDir(), "tickets.json"), push: &fakeRelay{reply: `{"status":200,"reason":""}`}}
	tr.writeTickets(t, testTicket)
	tr.cur.Store(tr.newRelay(t))
	tr.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == macTicketsPath {
			tr.puts.Add(1)
		}
		if strings.HasPrefix(r.URL.Path, "/v1/mac/") || strings.HasPrefix(r.URL.Path, "/v1/d/") {
			tr.cur.Load().Handler().ServeHTTP(w, r)
			return
		}
		tr.push.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		tr.cur.Load().Shutdown()
		tr.ts.Close()
	})
	return tr
}

func (tr *testRelay) newRelay(t *testing.T) *tunnelrelay.Relay {
	t.Helper()
	r, err := tunnelrelay.New(tunnelrelay.Config{
		Auth:        func(b string) (string, bool) { return "studio", b == testMacToken },
		TicketsPath: tr.tickets,
		Limits:      tr.limits,
	})
	require.NoError(t, err)
	return r
}

func (tr *testRelay) writeTickets(t *testing.T, tickets ...string) {
	t.Helper()
	var set []tunnelrelay.Ticket
	for _, tk := range tickets {
		sum := sha256.Sum256([]byte(tk))
		set = append(set, tunnelrelay.Ticket{Hash: hex.EncodeToString(sum[:])})
	}
	raw, err := json.Marshal(map[string][]tunnelrelay.Ticket{"studio": set})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(tr.tickets, raw, 0o600))
}

func openPhone(t *testing.T, tr *testRelay, macPub []byte) *fakePhone {
	t.Helper()
	return openPhoneAt(t, tr.ts.URL, macPub)
}

func openPhoneAt(t *testing.T, base string, macPub []byte) *fakePhone {
	t.Helper()
	p := &fakePhone{base: base, ticket: testTicket}
	testutil.Eventually(t, func() bool { return p.open(t.Context(), t, macPub) == http.StatusOK }, 10*time.Second)
	return p
}

func (p *fakePhone) open(ctx context.Context, t *testing.T, macPub []byte) int {
	status, err := p.tryOpen(ctx, macPub)
	require.NoError(t, err)
	return status
}

func (p *fakePhone) tryOpen(ctx context.Context, macPub []byte) (int, error) {
	ini, msg1, err := tunnel.Initiate(macPub, nil, []int{tunnel.DictV1}, hashToken(p.ticket))
	if err != nil {
		return 0, err
	}
	res, err := p.do(ctx, "/v1/d/open", "", msg1)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, nil
	}
	msg2, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, err
	}
	p.ch, err = ini.Finish(res.Header.Get(tunnelrelay.HeaderChannel), msg2)
	return res.StatusCode, err
}

func (p *fakePhone) rpc(t *testing.T, token, method string, params any) (tunnel.ReplyHead, reply) {
	t.Helper()
	raw, err := json.Marshal(params)
	require.NoError(t, err)
	body, err := json.Marshal(rpcRequest{Method: method, Params: raw})
	require.NoError(t, err)
	head, rawBody := p.call(t, "/v1/rpc", token, body)
	var out reply
	require.NoError(t, json.Unmarshal(rawBody, &out))
	return head, out
}

func (p *fakePhone) call(t *testing.T, path, token string, body []byte) (tunnel.ReplyHead, []byte) {
	t.Helper()
	sealed, re := p.seal(t, path, token, body)
	res, err := p.do(t.Context(), "/v1/d/call", p.ch.ID, sealed)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	m, err := p.ch.ReadMessage(res.Body)
	require.NoError(t, err)
	require.NoError(t, m.Answers(re, 0))
	rawHead, rawBody, err := tunnel.Unpack(m, p.ch.Dict, tunnel.MaxMessage)
	require.NoError(t, err)
	var rh tunnel.ReplyHead
	require.NoError(t, json.Unmarshal(rawHead, &rh))
	return rh, rawBody
}

func (p *fakePhone) seal(t *testing.T, path, token string, body []byte) ([]byte, uint32) {
	t.Helper()
	header := map[string]string{"Content-Type": "application/json"}
	if token != "" {
		header["Authorization"] = "Bearer " + token
	}
	head := tunnel.RequestHead{Method: http.MethodPost, Path: path, Header: header}
	plain, flags, err := tunnel.PackRequest(head, body, p.ch.Dict)
	require.NoError(t, err)
	sealed, re, err := p.ch.SealRequest(flags, plain)
	require.NoError(t, err)
	return sealed, re
}

func (p *fakePhone) do(ctx context.Context, path, ch string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set(tunnelrelay.HeaderTicket, p.ticket)
	if ch != "" {
		req.Header.Set(tunnelrelay.HeaderChannel, ch)
	}
	return http.DefaultClient.Do(req)
}

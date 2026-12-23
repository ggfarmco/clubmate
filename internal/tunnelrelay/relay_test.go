package tunnelrelay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/tunnel"
)

const (
	macToken   = "cmr_studio"
	otherToken = "cmr_other"
	selfToken  = "cmr_self"
	ipHeader   = "X-Test-IP"
	ticketA    = "cmk_phone_a"
	ticketB    = "cmk_phone_b"
	wait       = 5 * time.Second
)

type fixture struct {
	url     string
	relay   *Relay
	logs    *syncBuffer
	tickets string
	clock   *clock

	mu      sync.Mutex
	streams map[string]string
}

type setup struct {
	limits   Limits
	server   func(*http.Server)
	liveness time.Duration
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

type fakeMac struct {
	events chan sseEvent
	limits chan string
	pings  atomic.Int32
	cancel context.CancelFunc
}

type sseEvent struct {
	name string
	data string
}

type result struct {
	res  *http.Response
	body []byte
	err  error
}

func TestOpenRoundTrip(t *testing.T) {
	f := newFixture(t, "")
	mac := f.connect(t)
	f.putTickets(t, ticketA)

	done := f.device(t, "/v1/d/open", ticketA, "", []byte("msg1"))
	ev := mac.next(t, "open")
	var frame tunnel.OpenFrame
	require.NoError(t, json.Unmarshal([]byte(ev.data), &frame))
	assert.Equal(t, []byte("msg1"), frame.D)
	res := f.mac(t, http.MethodPost, "/v1/mac/open/"+frame.Ch, []byte("msg2"))
	got := <-done

	require.NoError(t, got.err)
	assert.Equal(t, http.StatusNoContent, res.StatusCode)
	assert.Equal(t, "1", res.Header.Get(HeaderRelay))
	assert.Equal(t, http.StatusOK, got.res.StatusCode)
	assert.Equal(t, "1", got.res.Header.Get(HeaderRelay))
	assert.Equal(t, frame.Ch, got.res.Header.Get(HeaderChannel))
	assert.Equal(t, []byte("msg2"), got.body)
	assert.Contains(t, f.logs.String(), "open studio ch="+short(frame.Ch))
	assert.NotContains(t, f.logs.String(), ticketA)
}

func newFixture(t *testing.T, tickets string, opts ...setup) *fixture {
	t.Helper()
	logs := &syncBuffer{}
	c := &clock{t: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)}
	var o setup
	if len(opts) > 0 {
		o = opts[0]
	}
	r, err := New(Config{
		AuthSelf: func(b string) (string, bool, bool) {
			switch b {
			case macToken:
				return "studio", false, true
			case otherToken:
				return "other", false, true
			case selfToken:
				return "self", true, true
			}
			return "", false, false
		},
		ClientIP:    func(req *http.Request) string { return req.Header.Get(ipHeader) },
		TicketsPath: tickets,
		Log:         log.New(logs, "", 0),
		Now:         c.now,
		Limits:      o.limits,
	})
	require.NoError(t, err)
	r.headWait = 50 * time.Millisecond
	if o.liveness > 0 {
		r.liveness = o.liveness
	}
	ts := httptest.NewUnstartedServer(r.Handler())
	if o.server != nil {
		o.server(ts.Config)
	}
	ts.Start()
	t.Cleanup(ts.Close)
	return &fixture{url: ts.URL, relay: r, logs: logs, tickets: tickets, clock: c, streams: map[string]string{}}
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (f *fixture) connect(t *testing.T) *fakeMac {
	t.Helper()
	return f.connectAs(t, macToken, "studio")
}

func (f *fixture) connectAs(t *testing.T, token, name string) *fakeMac {
	t.Helper()
	return f.connectFrom(t, token, name, "")
}

func (f *fixture) connectFrom(t *testing.T, token, name, ip string) *fakeMac {
	t.Helper()
	before := f.relay.route.mac(name)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	res := f.macStream(t, ctx, token, ip)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.NotEmpty(t, res.Header.Get(HeaderStream))
	f.mu.Lock()
	f.streams[token] = res.Header.Get(HeaderStream)
	f.mu.Unlock()
	m := &fakeMac{events: make(chan sseEvent, 64), limits: make(chan string, 1), cancel: cancel}
	go m.read(res.Body)
	testutil.Eventually(t, func() bool {
		now := f.relay.route.mac(name)
		return now != nil && now != before
	}, wait)
	return m
}

func (f *fixture) macStream(t *testing.T, ctx context.Context, token, ip string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url+"/v1/mac/stream", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if ip != "" {
		req.Header.Set(ipHeader, ip)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return res
}

func (f *fixture) streamID(token string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.streams[token]
}

func (m *fakeMac) read(body io.ReadCloser) {
	defer close(m.events)
	defer body.Close()
	br := bufio.NewReader(body)
	var ev sseEvent
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "":
			switch ev.name {
			case "":
			case "limits":
				m.limits <- ev.data
			default:
				m.events <- ev
			}
			ev = sseEvent{}
		case strings.HasPrefix(line, "event: "):
			ev.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			ev.data = strings.TrimPrefix(line, "data: ")
		case line == ": ping":
			m.pings.Add(1)
		}
	}
}

func (m *fakeMac) next(t *testing.T, name string) sseEvent {
	t.Helper()
	select {
	case ev, ok := <-m.events:
		require.True(t, ok, "Mac stream ended before %s", name)
		require.Equal(t, name, ev.name, "data: %s", ev.data)
		return ev
	case <-time.After(testutil.Timeout(wait)):
		require.FailNow(t, "no "+name+" frame on the Mac stream")
		return sseEvent{}
	}
}

func (f *fixture) putTickets(t *testing.T, list ...string) {
	t.Helper()
	var tickets []Ticket
	for _, tk := range list {
		tickets = append(tickets, Ticket{Hash: hashTicket(tk)})
	}
	require.Equal(t, http.StatusNoContent, f.setTickets(t, macToken, tickets...).StatusCode)
}

func (f *fixture) setTickets(t *testing.T, token string, list ...Ticket) *http.Response {
	t.Helper()
	raw, err := json.Marshal(ticketsRequest{Tickets: list})
	require.NoError(t, err)
	return f.do(t, http.MethodPut, "/v1/mac/tickets", token, raw)
}

func (f *fixture) mac(t *testing.T, method, path string, body []byte) *http.Response {
	t.Helper()
	return f.do(t, method, path, macToken, body)
}

func (f *fixture) do(t *testing.T, method, path, token string, body []byte) *http.Response {
	t.Helper()
	return f.send(t, method, path, token, f.streamID(token), body)
}

func (f *fixture) send(t *testing.T, method, path, token, stream string, body []byte) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, f.url+path, bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if stream != "" {
		req.Header.Set(HeaderStream, stream)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	if method != http.MethodGet {
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		res.Body = io.NopCloser(bytes.NewReader(raw))
	}
	return res
}

func (f *fixture) device(t *testing.T, path, ticket, ch string, body []byte) <-chan result {
	t.Helper()
	return f.deviceFrom(t, path, ticket, ch, bytes.NewReader(body))
}

func (f *fixture) deviceFrom(t *testing.T, path, ticket, ch string, body io.Reader) <-chan result {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.url+path, body)
	require.NoError(t, err)
	req.Header.Set(HeaderTicket, ticket)
	if ch != "" {
		req.Header.Set(HeaderChannel, ch)
	}
	done := make(chan result, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- result{err: err}
			return
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		done <- result{res: res, body: raw, err: err}
	}()
	return done
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

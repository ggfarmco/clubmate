package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/coder/websocket"

	"clubmate/pkg/tunnel"
)

type socketSink struct {
	ctx  context.Context
	conn *websocket.Conn
}

type socketUp struct {
	ctx  context.Context
	conn *websocket.Conn
	ch   *tunnel.Channel
	re   uint32
	seq  uint32
	rest []byte
}

type socketRoute struct {
	proxy      proxyConfig
	inner      http.Handler
	witness    bool
	historical *tunnel.Static
}

// socketCall is what one request on an open socket needs.
type socketCall struct {
	conn   *websocket.Conn
	ch     *tunnel.Channel
	born   time.Time
	route  socketRoute
	ip     netip.Addr
	from   string
	proven func()
}

func (s *server) directHandler(p proxyConfig, inner http.Handler) http.Handler {
	return s.socketHandler(socketRoute{proxy: p, inner: inner})
}

// Mount only for the lifetime of the local verification action. The caller
// supplies the historical key and a handler with no general RPC routes.
func (s *server) witnessHandler(historical *tunnel.Static, inner http.Handler) http.Handler {
	return s.socketHandler(socketRoute{inner: inner, witness: true, historical: historical})
}

func (s *server) canOpen(route socketRoute, ip netip.Addr) bool {
	if route.witness {
		return route.historical != nil && isTailnet(ip)
	}
	return s.admitted()
}

func (s *server) socketHandler(route socketRoute) http.Handler {
	// Each listener has its own count: a full HTTPS address leaves the Tailscale address free.
	doors := &openings{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, err := route.proxy.source(r)
		if err != nil || route.inner == nil || s.attempts == nil || !s.canOpen(route, ip) {
			writeError(w, http.StatusForbidden, codeNotAllowed, errAdmission.Error())
			return
		}
		r.RemoteAddr = netip.AddrPortFrom(ip, 0).String()
		if !route.witness && (r.URL.Path == "/v1" || strings.HasPrefix(r.URL.Path, "/v1/")) {
			route.inner.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet || r.URL.RequestURI() != tunnel.StreamPath || (!route.witness && s.tun == nil) {
			writeError(w, http.StatusForbidden, codeNotAllowed, "a protected socket is required")
			return
		}
		leave, ok := doors.enter(ip)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, codeFailed, "too many connections wait to sign in")
			return
		}
		defer leave()
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		if err := s.socket(r, conn, route, ip, leave); err != nil {
			// Peer close reasons and malformed frames can contain private data.
			if errors.Is(err, errHostKey) {
				_ = conn.Close(websocket.StatusInternalError, "key")
			} else if errors.Is(err, tunnel.ErrHandshake) {
				_ = conn.Close(websocket.StatusPolicyViolation, "handshake")
			}
			return
		}
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})
}

func (s *server) socket(r *http.Request, conn *websocket.Conn, route socketRoute, ip netip.Addr, proven func()) error {
	conn.SetReadLimit(helloLimit)
	ctx := r.Context()
	setup, cancel := context.WithTimeout(ctx, lineSetup)
	defer cancel()
	// A socket that says nothing, or nothing for this computer, costs no read of the key.
	msg1, err := readFrame(setup, conn)
	if err != nil {
		return err
	}
	conn.SetReadLimit(tunnel.MaxFrame)
	keys := []*tunnel.Static{route.historical}
	if !route.witness {
		if known := s.tun.knownKeys(); known != nil {
			if _, _, err := tunnel.Respond(tunnel.SocketChannel(msg1), msg1, known, nil); err != nil {
				return err
			}
		}
		keys, err = s.tun.hostKeys(setup)
		if err != nil {
			return fmt.Errorf("%w: %w", errHostKey, err)
		}
	}
	ch, msg2, err := tunnel.Respond(tunnel.SocketChannel(msg1), msg1, keys, nil)
	if err != nil {
		return err
	}
	ch.Strict()
	born := s.now()
	if err := conn.Write(setup, websocket.MessageBinary, msg2); err != nil {
		return err
	}
	call := socketCall{conn: conn, ch: ch, born: born, route: route, ip: ip, from: r.RemoteAddr, proven: proven}
	if !route.witness {
		_, err = s.socketCall(ctx, setup, call)
		return err
	}
	// The place among the waiting connections stays taken until the proof came too.
	call.proven = func() {}
	status, err := s.socketCall(ctx, setup, call)
	if err != nil || status != http.StatusPreconditionRequired {
		return err
	}
	proof, stop := context.WithTimeout(ctx, lineSetup)
	defer stop()
	_, err = s.socketCall(ctx, proof, call)
	return err
}

// socketCall answers one request. It must come and be proven before setup ends.
func (s *server) socketCall(ctx, setup context.Context, c socketCall) (int, error) {
	conn, ch, route, ip := c.conn, c.ch, c.route, c.ip
	m, err := readMessage(setup, conn, ch)
	if err != nil {
		return 0, err
	}
	req, err := innerRequest(ctx, ch, m, c.from)
	if err != nil {
		return 0, err
	}
	w := newStreamWriter(ctx, socketSink{ctx: ctx, conn: conn}, ch, m.Msg)
	hooks := &afterReply{}
	defer hooks.run()
	defer w.finish()
	if !route.allows(req) || !s.canOpen(route, ip) || setup.Err() != nil {
		writeError(w, http.StatusForbidden, codeNotAllowed, "not allowed on this socket")
		return w.code(), nil
	}
	// Do not pass client-supplied forwarding information into a proof receiver.
	req.Header.Del("X-Forwarded-For")
	req.Header.Del("X-Real-IP")
	req.Header.Del("Forwarded")
	if req.URL.Path == tunnel.StreamPath {
		up := &socketUp{ctx: ctx, conn: conn, ch: ch, re: m.Msg}
		ctx = withLink(ctx, &link{ch: ch, born: c.born, up: up})
	} else {
		ctx = withLink(setup, &link{ch: ch, born: c.born})
	}
	ctx = context.WithValue(ctx, afterReplyKey{}, hooks)
	s.serveProof(w, req.WithContext(ctx), ip, route.inner, c.proven)
	return w.code(), nil
}

func (route socketRoute) allows(r *http.Request) bool {
	if r.URL.RawPath != "" || r.URL.Fragment != "" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		return false
	}
	if route.witness {
		return r.Method == http.MethodPost && r.URL.Path == tunnel.WitnessPath
	}
	return takesProof(r)
}

func takesProof(r *http.Request) bool {
	if r.Method == http.MethodGet {
		return r.URL.Path == tunnel.StreamPath
	}
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case tunnel.PairPath, tunnel.ProbePath, tunnel.InviteLookPath, tunnel.InviteJoinPath, tunnel.RequestStatusPath:
		return true
	}
	return false
}

// proofWriter is a reply that ends a counted attempt with its status.
type proofWriter interface {
	http.ResponseWriter
	count(finish func(release bool))
	counting() bool
}

func (s *server) serveProof(w proofWriter, r *http.Request, ip netip.Addr, inner http.Handler, answered func()) {
	finish, err := s.attempts.reserve(ip, s.now())
	if err != nil || finish == nil {
		writeError(w, http.StatusTooManyRequests, codeRefused, "too many attempts")
		return
	}
	defer func() {
		if w.counting() {
			// A missing verdict must neither consume a failure nor become
			// an implicit successful reply when the writer finishes.
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}()
	w.count(func(release bool) {
		finish(release)
		answered()
	})
	inner.ServeHTTP(w, r)
}

// relayHandler counts the openings that come through the relay. The relay hides the address
// of the phone, so its ticket stands for it. The records of an open line are not counted.
func (s *server) relayHandler() http.Handler {
	inner := s.handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counted, ok := w.(proofWriter)
		l := linkFrom(r.Context())
		if !ok || l == nil || s.attempts == nil || !s.admitted() || !takesProof(r) {
			inner.ServeHTTP(w, r)
			return
		}
		s.serveProof(counted, r, relaySource(l.ch.TicketHash), inner, func() {})
	})
}

// witnessRelayHandler takes only the confirmation of this computer. Any other call of a phone gets a
// passing failure: a refusal would tell the phone that its pairing is over.
func (s *server) witnessRelayHandler(inner http.Handler) http.Handler {
	route := socketRoute{witness: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counted, ok := w.(proofWriter)
		if !ok || linkFrom(r.Context()) == nil || s.attempts == nil || !route.allows(r) {
			writeError(w, http.StatusServiceUnavailable, codeFailed, errAdmission.Error())
			return
		}
		// No list of tickets is open yet, so all phones share one count.
		s.serveProof(counted, r, relaySource(tunnel.WitnessPath), inner, func() {})
	})
}

func readFrame(ctx context.Context, conn *websocket.Conn) ([]byte, error) {
	kind, frame, err := conn.Read(ctx)
	if err == nil && kind != websocket.MessageBinary {
		err = errFrame
	}
	return frame, err
}

func readMessage(ctx context.Context, conn *websocket.Conn, ch *tunnel.Channel) (tunnel.Message, error) {
	frame, err := readFrame(ctx, conn)
	if err != nil {
		return tunnel.Message{}, err
	}
	r := bytes.NewReader(frame)
	m, err := ch.ReadMessage(r)
	if err == nil && r.Len() > 0 {
		err = errFrame
	}
	return m, err
}

func (k socketSink) put(msgs ...[]byte) error {
	ctx, cancel := context.WithTimeout(k.ctx, 10*time.Second)
	defer cancel()
	for _, msg := range msgs {
		if err := k.conn.Write(ctx, websocket.MessageBinary, msg); err != nil {
			return err
		}
	}
	return nil
}

func (k socketSink) end(msgs ...[]byte) { _ = k.put(msgs...) }

func (u *socketUp) Read(p []byte) (int, error) {
	for len(u.rest) == 0 {
		if u.ch.Spent() {
			return 0, errLineRekey
		}
		m, err := readMessage(u.ctx, u.conn, u.ch)
		if err != nil {
			return 0, err
		}
		u.seq++
		if u.rest, err = u.ch.OpenChunk(m, u.re, u.seq, tunnel.MaxUp); err != nil {
			return 0, err
		}
		if m.Type == tunnel.TypeEnd {
			return 0, io.EOF
		}
	}
	n := copy(p, u.rest)
	u.rest = u.rest[n:]
	return n, nil
}

package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"clubmate/internal/paths"
	"clubmate/pkg/contract"
	"clubmate/pkg/tunnel"
)

const (
	lineSetup    = 10 * time.Second
	lineIdle     = 45 * time.Second
	lineWrite    = 15 * time.Second
	relayGather  = 10 * time.Millisecond
	maxFirstCall = 64 << 10

	codeRekey      = "rekey"
	codeLineClosed = "line_closed"
	codeOutOfOrder = "out_of_order"
	codeOtherKey   = "other_key"
)

var (
	errLineSilent = errors.New("silent")
	errLineRekey  = errors.New(codeRekey)
	errLineStop   = errors.New("stopped")
	errFrame      = errors.New("not one message in a frame")
	errFirstCall  = errors.New("the first request of a line is " + contract.MethodSignIn)
	errHostKey    = errors.New("key")
	errOutOfOrder = errors.New("not the next message of the line")
)

type linkKey struct{}

type link struct {
	ch   *tunnel.Channel
	born time.Time
	up   io.Reader
}

type relayUp struct {
	ch *tunnel.Channel
	r  *io.PipeReader
	w  *io.PipeWriter

	mu   sync.Mutex
	last uint64
}

type relayUps struct {
	mu   sync.Mutex
	byID map[string]*relayUp
}

func withLink(ctx context.Context, l *link) context.Context {
	return context.WithValue(ctx, linkKey{}, l)
}

func linkFrom(ctx context.Context) *link {
	l, _ := ctx.Value(linkKey{}).(*link)
	return l
}

func (u *relayUps) open(id string, ch *tunnel.Channel) *relayUp {
	r, w := io.Pipe()
	up := &relayUp{ch: ch, r: r, w: w}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.byID == nil {
		u.byID = map[string]*relayUp{}
	}
	u.byID[id] = up
	return up
}

func (u *relayUps) drop(id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if up := u.byID[id]; up != nil {
		_ = up.r.CloseWithError(errLineStop)
		delete(u.byID, id)
	}
}

func (u *relayUps) get(id string, ch *tunnel.Channel) *relayUp {
	u.mu.Lock()
	defer u.mu.Unlock()
	if up := u.byID[id]; up != nil && up.ch == ch {
		return up
	}
	return nil
}

func (u *relayUp) take(seq uint64, body []byte) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch seq {
	case u.last:
		return nil
	case u.last + 1:
	default:
		return errOutOfOrder
	}
	if _, err := u.w.Write(body); err != nil {
		return err
	}
	u.last = seq
	return nil
}

func (s *server) lineUp(w http.ResponseWriter, r *http.Request) {
	l := linkFrom(r.Context())
	if l == nil {
		writeError(w, http.StatusNotFound, codeNotAllowed, "only inside a channel of the relay")
		return
	}
	up := s.ups.get(r.Header.Get(tunnel.HeaderLine), l.ch)
	if up == nil {
		writeError(w, http.StatusGone, codeLineClosed, "this line is closed")
		return
	}
	seq, err := strconv.ParseUint(r.Header.Get(tunnel.HeaderSeq), 10, 64)
	if err != nil || seq == 0 {
		writeError(w, http.StatusBadRequest, codeInvalidParams, tunnel.HeaderSeq+" counts from 1")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, tunnel.MaxUp))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, codeTooLarge, err.Error())
		return
	}
	switch err := up.take(seq, body); {
	case errors.Is(err, errOutOfOrder):
		writeError(w, http.StatusConflict, codeOutOfOrder, err.Error())
	case err != nil:
		writeError(w, http.StatusGone, codeLineClosed, "this line is closed")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *server) line(w http.ResponseWriter, r *http.Request) {
	token, _ := presentedToken(r)
	d, ok := s.devices.byToken(token)
	if !ok {
		logEvent("auth", "device", "-", "err", "unknown")
		refuseToken(w)
		return
	}
	r = r.WithContext(withDevice(r.Context(), d))
	l := linkFrom(r.Context())
	left := tunnel.StreamLife - s.now().Sub(l.born)
	if left <= 0 || l.ch.Spent() {
		writeError(w, http.StatusConflict, codeRekey, "this channel is too old: make a new handshake")
		return
	}
	var open tunnel.StreamOpen
	if err := json.NewDecoder(r.Body).Decode(&open); err != nil {
		writeError(w, http.StatusBadRequest, codeInvalidParams, "invalid request body")
		return
	}
	if !l.ch.Signed(open.Key, d.ID, open.Sign) {
		logEvent("line", "device", logID(d.ID), "err", "signature")
		refuseProof(w, proofWrong)
		return
	}
	proof, err := s.prove(r.Context(), d, token, open)
	switch {
	case err != nil:
		logEvent("line", "device", logID(d.ID), "err", err.Error())
		writeError(w, http.StatusServiceUnavailable, codeFailed, "the core did not confirm this device")
		return
	case proof == proofNeeded:
		refuseProof(w, proof)
		return
	case proof != proofOK:
		logEvent("line", "device", logID(d.ID), "err", proof)
		refuseProof(w, proof)
		return
	}
	path := streamPath(r)
	st, ok := s.hub.openLine(d, path, func() bool { return s.admitted() && s.devices.valid(d) })
	if !ok {
		// The machine key can change between prove and here. The pairing then goes on, so the device only tries again.
		if cur, known := s.devices.byToken(token); !s.admitted() || known && cur.same(d) {
			logEvent("line", "device", logID(d.ID), "err", codeRekey)
			writeError(w, http.StatusServiceUnavailable, codeFailed, "the key of this computer changed: try again")
			return
		}
		logEvent("line", "device", logID(d.ID), "err", closeRevoked)
		refuseToken(w)
		return
	}
	defer s.hub.close(st)
	s.devices.seen(r.Context(), d)
	logEvent("line open", "device", logID(d.ID), "path", path)
	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)
	go func() {
		select {
		case <-st.done:
			cancel(errors.New(st.reason))
		case <-ctx.Done():
		}
	}()
	old := time.AfterFunc(left, func() { cancel(errLineRekey) })
	defer old.Stop()
	up, gather := l.up, time.Duration(0)
	if up == nil {
		up, gather = s.ups.open(st.id, l.ch).r, relayGather
		defer s.ups.drop(st.id)
	}
	if static, err := s.tun.key(ctx); err == nil {
		w.Header().Set(tunnel.HeaderHostKey, tunnel.EncodeKey(static.Public()))
	}
	w.Header().Set(tunnel.HeaderLine, st.id)
	w.WriteHeader(http.StatusOK)
	err = http.NewResponseController(w).Flush()
	if err == nil {
		err = s.join(ctx, cancel, d, open.Key, st, l.ch, up, w, gather)
	}
	select {
	case <-st.done:
		err = errors.New(st.reason)
	default:
		err = cmp.Or(context.Cause(ctx), err)
	}
	logEvent("line close", "device", logID(d.ID), "path", path, "lived", strconv.Itoa(int(s.hub.now().Sub(st.opened).Seconds()))+"s", "reason", lineEnd(err))
}

func lineEnd(err error) string {
	switch {
	case err == nil, errors.Is(err, context.Canceled), websocket.CloseStatus(err) != -1:
		return closeClient
	case errors.Is(err, io.EOF):
		return "core"
	}
	return err.Error()
}

// refuseToken is the only 401: the device ends its waiting work on it.
func refuseToken(w http.ResponseWriter) {
	writeError(w, http.StatusUnauthorized, codeUnauthorized, "unknown or revoked device token")
}

// refuseProof answers a device whose token is good and whose proof is not.
func refuseProof(w http.ResponseWriter, proof string) {
	if proof == proofNeeded {
		writeError(w, tunnel.StreamProofRequired, "proof_required", "original device proof required")
		return
	}
	writeError(w, http.StatusForbidden, codeOtherKey, "this device is not the one that was paired: pair it again")
}

// prove compares what the device showed with its pairing, and lets the core decide on a match.
// An older pairing gets its key here, once, from the device that still holds its first ticket.
func (s *server) prove(ctx context.Context, d device, token string, open tunnel.StreamOpen) (string, error) {
	p := contract.DevicePinParams{
		DeviceKey: contract.DeviceKey{Device: d.ID, PublicKey: open.Key, Admission: d.Admission},
		Computer:  s.identity.get().ID, TokenHash: hashToken(token), Mode: contract.PinCheck,
	}
	if open.RelayTicket != "" {
		p.Mode, p.TicketHash = contract.PinLegacyProof, hashToken(open.RelayTicket)
	}
	if proof := d.presented(open.Key, p.TicketHash); proof != proofOK {
		return proof, nil
	}
	ctx, cancel := context.WithTimeout(ctx, pairWait)
	defer cancel()
	pin, err := s.backend.PinDevice(ctx, p)
	if err != nil {
		return "", err
	}
	if pin.ProofRequired {
		return proofNeeded, nil
	}
	if subtle.ConstantTimeCompare(pin.PublicKey, open.Key) != 1 {
		return proofWrong, nil
	}
	s.devices.pinned(d, open.Key)
	return proofOK, nil
}

func (s *server) join(ctx context.Context, cancel context.CancelCauseFunc, d device, key []byte, st *stream, ch *tunnel.Channel, up io.Reader, down http.ResponseWriter, gather time.Duration) error {
	live := time.AfterFunc(lineSetup, func() { cancel(errLineSilent) })
	defer live.Stop()
	if pipe, ok := up.(*io.PipeReader); ok {
		defer context.AfterFunc(ctx, func() { _ = pipe.CloseWithError(errLineStop) })()
	}
	if socket, ok := up.(*socketUp); ok {
		socket.ctx = ctx
	}
	up = &liveReader{r: up, live: live, d: lineIdle, heard: func() { s.hub.heard(st) }}
	dec := json.NewDecoder(io.LimitReader(up, maxFirstCall))
	var first map[string]json.RawMessage
	if err := dec.Decode(&first); err != nil {
		return fmt.Errorf("%w: %w", errFirstCall, err)
	}
	ticket, err := s.backend.Grant(ctx, d, key, st.id)
	if err != nil {
		return err
	}
	if err := s.devices.setCaps(ctx, d, capsOf(first)); err != nil {
		logEvent("save device", "device", logID(d.ID), "err", err.Error())
	}
	signIn, err := withTicket(first, ticket)
	if err != nil {
		return err
	}
	core, err := s.dial(ctx)
	if err != nil {
		return err
	}
	defer core.Close()
	defer context.AfterFunc(ctx, func() { core.Close() })()
	if sized, ok := core.(interface{ SetReadBuffer(int) error }); ok {
		_ = sized.SetReadBuffer(tunnel.StreamChunk)
	}
	var both sync.WaitGroup
	both.Go(func() {
		_, err := io.Copy(timedWriter{core}, io.MultiReader(bytes.NewReader(signIn), dec.Buffered(), up))
		cancel(cmp.Or(err, errors.New(closeClient)))
	})
	err = pump(core, down, ch, gather)
	cancel(cmp.Or(err, errLineStop))
	both.Wait()
	return err
}

func capsOf(call map[string]json.RawMessage) []string {
	var params contract.SignInParams
	if json.Unmarshal(call["params"], &params) != nil || !validApp(&phoneApp{Features: params.App.Caps}) {
		return nil
	}
	return params.App.Caps
}

func withTicket(call map[string]json.RawMessage, ticket string) ([]byte, error) {
	var method string
	params := map[string]json.RawMessage{}
	if json.Unmarshal(call["method"], &method) != nil || method != contract.MethodSignIn || json.Unmarshal(call["params"], &params) != nil || params == nil {
		return nil, errFirstCall
	}
	raw, err := json.Marshal(ticket)
	if err != nil {
		return nil, err
	}
	params["ticket"] = raw
	if call["params"], err = json.Marshal(params); err != nil {
		return nil, err
	}
	return json.Marshal(call)
}

type timedWriter struct {
	net.Conn
}

func (w timedWriter) Write(p []byte) (int, error) {
	_ = w.SetWriteDeadline(time.Now().Add(lineWrite))
	return w.Conn.Write(p)
}

func pump(core net.Conn, down http.ResponseWriter, ch *tunnel.Channel, gather time.Duration) error {
	flush := http.NewResponseController(down)
	buf := make([]byte, tunnel.StreamChunk)
	for {
		n, err := core.Read(buf)
		if err == nil && gather > 0 {
			n, err = fill(core, buf, n, gather)
		}
		if n > 0 {
			if _, werr := down.Write(buf[:n]); werr != nil {
				return werr
			}
			if werr := flush.Flush(); werr != nil {
				return werr
			}
		}
		if err != nil {
			return err
		}
		if ch.Spent() {
			return errLineRekey
		}
	}
}

func fill(core net.Conn, buf []byte, n int, gather time.Duration) (int, error) {
	if err := core.SetReadDeadline(time.Now().Add(gather)); err != nil {
		return n, err
	}
	for n < len(buf) {
		more, err := core.Read(buf[n:])
		n += more
		if errors.Is(err, os.ErrDeadlineExceeded) {
			break
		}
		if err != nil {
			return n, err
		}
	}
	return n, core.SetReadDeadline(time.Time{})
}

func dialCore(ctx context.Context) (net.Conn, error) {
	dirs, err := paths.Resolve()
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", dirs.CoreSocket())
	if err != nil {
		return nil, err
	}
	if err := paths.VerifyPeer(conn.(*net.UnixConn)); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

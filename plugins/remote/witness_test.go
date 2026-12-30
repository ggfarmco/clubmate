package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"clubmate/internal/people"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/tunnel"
)

const testCode = "CODE"

type testTransport func(context.Context, witnessDoors) error

func (f testTransport) serve(ctx context.Context, h witnessDoors) error { return f(ctx, h) }

type witnessPhone struct {
	t     *testing.T
	host  []byte
	key   ed25519.PrivateKey
	proof witnessProof
	ch    *tunnel.Channel
	edit  func(*witnessProof)
}

func phoneFor(t *testing.T, host []byte, key ed25519.PrivateKey) *witnessPhone {
	return &witnessPhone{t: t, host: host, key: key, proof: witnessProof{Device: "phone", Token: "secret", Ticket: "original"}}
}

func witnessServer() *server {
	return &server{now: time.Now, attempts: newAttemptBudget(newPairing(time.Now))}
}

// Double only the source address. Use edge's real WebSocket, tunnel
// transport and shared budget for both challenge and proof, which share one socket.
func (p *witnessPhone) serve(ctx context.Context, h witnessDoors) error {
	t := p.t
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "100.64.1.2:4567"
		h.direct.ServeHTTP(w, r)
	}))
	defer ts.Close()
	conn, _, err := websocket.Dial(ctx, ts.URL+tunnel.StreamPath, nil)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	hs, first, err := tunnel.Initiate(p.host, nil, nil, "")
	require.NoError(t, err)
	require.NoError(t, conn.Write(ctx, websocket.MessageBinary, first))
	second, err := readFrame(ctx, conn)
	if err != nil {
		return err
	}
	ch, err := hs.Finish(tunnel.SocketChannel(first), second)
	if err != nil {
		return err
	}
	ch.Strict()
	plain, flags, err := tunnel.PackRequest(tunnel.RequestHead{Method: http.MethodPost, Path: tunnel.WitnessPath}, nil, ch.Dict)
	require.NoError(t, err)
	frame, re, err := ch.SealRequest(flags, plain)
	require.NoError(t, err)
	require.NoError(t, conn.Write(ctx, websocket.MessageBinary, frame))
	reply, err := readMessage(ctx, conn, ch)
	require.NoError(t, err)
	require.NoError(t, reply.Answers(re, 0))
	raw, body, err := tunnel.Unpack(reply, ch.Dict, maxTunnelHead)
	require.NoError(t, err)
	var head tunnel.ReplyHead
	require.NoError(t, json.Unmarshal(raw, &head))
	if head.Status != http.StatusPreconditionRequired {
		return errAdmission
	}
	require.NoError(t, json.Unmarshal(body, &p.proof))
	require.Equal(t, ch.CodeProof(testCode, codeOfComputer), p.proof.Code)
	end, err := readMessage(ctx, conn, ch)
	require.NoError(t, err)
	require.Equal(t, tunnel.TypeEnd, end.Type)
	line := &testLine{conn: conn, ch: ch}
	p.ch = ch
	p.proof.PublicKey = p.key.Public().(ed25519.PublicKey)
	p.proof.Signature = p.ch.Sign(p.key, p.proof.Device)
	p.proof.Code = p.ch.CodeProof(testCode, codeOfPhone)
	if p.edit != nil {
		p.edit(&p.proof)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if edgeRequestWithToken(t, line, tunnel.WitnessPath, mustJSON(t, p.proof), p.proof.Token) != http.StatusNoContent {
		return errAdmission
	}
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(testutil.Timeout(time.Second)):
		return errors.New("witness listener remained open")
	}
}

func legacyHost(t *testing.T, pin []byte, enabled bool, primary *tunnel.Static) *hostTest {
	h := newHost(t)
	for _, ns := range []string{"core", "remote"} {
		h.set(ns, "computer", contract.Computer{ID: "A"})
	}
	h.set("remote", "enabled", enabled)
	h.set("remote", "device/phone", map[string]string{"id": "phone", "tokenHash": hashToken("secret"), "ticketHash": hashToken("original")})
	h.set("core", "device.phone", people.Device{ID: "phone", Person: contract.PersonOwner, PublicKey: pin})
	if primary != nil {
		require.NoError(t, saveStatic(t.Context(), h.store("A").primary, primary))
	}
	return h
}
func staticFor(t *testing.T) *tunnel.Static {
	key, err := tunnel.NewStatic()
	require.NoError(t, err)
	return key
}
func TestWitnessBothSnapshots(t *testing.T) {
	ctx := t.Context()
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	for _, enabled := range []bool{false, true} {
		for _, copyFirst := range []bool{false, true} {
			a, b := staticFor(t), staticFor(t)
			original := legacyHost(t, pub, enabled, a)
			copyHost := legacyHost(t, pub, enabled, b)
			copyHost.v.fingerprint = func(context.Context) (string, error) { return "machine-B", nil }
			require.NoError(t, saveStatic(ctx, copyHost.store("A").old, a))
			order := []*hostTest{original, copyHost}
			if copyFirst {
				order[0], order[1] = order[1], order[0]
			}
			for _, h := range order {
				c := h.start()
				_, err = h.v.begin(ctx)
				require.ErrorIs(t, err, errWitnessRequired)
				s := witnessServer()
				p := phoneFor(t, a.Public(), key)
				p.proof.Ticket = ""
				err = s.serveWitness(ctx, h.v, testCode, p)
				if h == copyHost {
					require.Error(t, err)
					require.Nil(t, p.ch)
					require.NotEqual(t, "A", c.Get().ID)
					_, err = h.store("A").binding(ctx)
					require.ErrorIs(t, err, errNoKey)
					continue
				}
				require.NoError(t, err)
				require.Equal(t, "A", c.Get().ID)
				value, ok, err := h.db.Get(ctx, "remote", "enabled.v3")
				require.NoError(t, err)
				require.True(t, ok)
				require.JSONEq(t, string(mustJSON(t, enabled)), string(value))
				h.start()
				m, err := h.v.begin(ctx)
				require.NoError(t, err)
				require.Equal(t, a.Public(), m.primary.Public())
				// A second snapshot contains the marker but cannot carry the
				// independent primary, fingerprint or binding with it.
				originalDir := h.dir
				h.dir = copyHost.dir
				h.start()
				_, err = h.v.begin(ctx)
				require.Error(t, err)
				h.dir = originalDir
				h.start()
				_, err = h.v.begin(ctx)
				require.NoError(t, err)
			}
		}
	}
}
func mustJSON(t *testing.T, v any) []byte {
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func TestWitnessRejectAndRetry(t *testing.T) {
	ctx := t.Context()
	_, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	host := staticFor(t)
	h := legacyHost(t, nil, false, host)
	c := h.start()
	s := witnessServer()
	// No stored hosts are needed. The transport supplies only the route.
	down := errors.New("tailnet offline")
	require.ErrorIs(t, s.serveWitness(ctx, h.v, testCode, testTransport(func(context.Context, witnessDoors) error { return down })), down)
	_, err = h.store("A").binding(ctx)
	require.ErrorIs(t, err, errNoKey)
	for _, edit := range []func(*witnessProof){
		func(p *witnessProof) { p.Computer = "B" }, func(p *witnessProof) { p.Check = "stale" },
		func(p *witnessProof) { p.Signature[0] ^= 1 }, func(p *witnessProof) { p.Token = "wrong" },
		func(p *witnessProof) { p.Code = p.Code[1:] }, func(p *witnessProof) { p.Ticket = "" }, func(p *witnessProof) { p.Ticket = hashToken(p.Ticket) },
	} {
		p := phoneFor(t, host.Public(), key)
		p.edit = edit
		require.Error(t, s.serveWitness(ctx, h.v, testCode, p))
		require.NotEqual(t, "A", c.Get().ID)
	}
	require.NoError(t, s.serveWitness(ctx, h.v, testCode, testTransport(func(ctx context.Context, handler witnessDoors) error {

		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.InDelta(t, 300, time.Until(deadline).Seconds(), 3)

		wrong := phoneFor(t, host.Public(), key)
		wrong.proof.Token = "wrong"
		require.Error(t, wrong.serve(ctx, handler))
		good := phoneFor(t, host.Public(), key)
		require.NoError(t, good.serve(ctx, handler))
		require.NotEqual(t, wrong.proof.Check, good.proof.Check)
		require.ErrorIs(t, ctx.Err(), context.Canceled)
		require.Error(t, phoneFor(t, host.Public(), key).serve(ctx, handler))
		return nil
	})))
	require.Equal(t, "A", c.Get().ID)
}

func TestWitnessStoppedOrDeleted(t *testing.T) {
	for _, tc := range []string{"stop", "deleted", "cancel", "budget", "wrong pin", "missing primary"} {
		t.Run(tc, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			pub, priv, err := ed25519.GenerateKey(nil)
			require.NoError(t, err)
			host := staticFor(t)
			h := legacyHost(t, pub, true, host)
			if tc == "deleted" {
				h.set("remote", "forget/phone", true)
			}
			if tc == "missing primary" {
				require.NoError(t, saveStatic(ctx, h.store("A").old, host))
				require.NoError(t, h.store("A").primary.Remove(ctx))
			}
			c := h.start()
			s := witnessServer()
			if tc == "budget" {
				s.attempts = spentBudget{}
			}
			if tc == "wrong pin" {
				_, priv, err = ed25519.GenerateKey(nil)
				require.NoError(t, err)
			}
			p := phoneFor(t, host.Public(), priv)
			p.edit = func(*witnessProof) {
				if tc == "stop" {
					_, err := c.Admit(contract.AdmissionParams{Action: contract.AdmissionDisable})
					require.NoError(t, err)
				}
				if tc == "cancel" {
					cancel()
				}
			}
			require.Error(t, s.serveWitness(ctx, h.v, testCode, p))
			require.NotEqual(t, "A", c.Get().ID)
			if tc == "missing primary" || tc == "budget" {
				require.Nil(t, p.ch)
			}
		})
	}
}

func TestWitnessCannotCompleteOrdinaryAdmission(t *testing.T) {
	h := newHost(t)
	c := h.start()
	pending := c.Get()
	s := witnessServer()
	require.Error(t, s.serveWitness(t.Context(), h.v, testCode, testTransport(func(context.Context, witnessDoors) error {
		t.Fatal("listener opened for fresh computer")
		return nil
	})))
	require.Equal(t, pending, c.Get())
	require.NoDirExists(t, h.dir)
}

func TestWitnessLostImportReplyAndRollback(t *testing.T) {
	ctx := t.Context()
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	host := staticFor(t)
	h := legacyHost(t, pub, true, host)
	h.start()
	call := h.v.call
	h.v.call = func(ctx context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
		r, err := call(ctx, p)
		if p.Action == contract.AdmissionBind && err == nil {
			return contract.AdmissionResult{}, context.Canceled
		}
		return r, err
	}
	s := witnessServer()
	require.Error(t, s.serveWitness(ctx, h.v, testCode, phoneFor(t, host.Public(), key)))
	rec, err := h.store("A").binding(ctx)
	require.NoError(t, err)
	require.True(t, rec.WitnessPending)
	h.start()
	m, err := h.v.begin(ctx)
	require.NoError(t, err)
	require.False(t, m.record.WitnessPending)
	// Even a frozen snapshot with this generation must not restart import.
	_, err = h.v.resolve(ctx, contract.AdmissionResult{Computer: "A", Generation: m.record.Generation, State: "witness", Check: "stale"})
	require.ErrorIs(t, err, errAdmission)
}

func TestWitnessSharesAttemptBudgetAcrossRetries(t *testing.T) {
	ctx := t.Context()
	_, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	host := staticFor(t)
	h := legacyHost(t, nil, false, host)
	h.start()
	s := witnessServer()
	now := time.Now()
	s.now = func() time.Time { return now }
	addr := netip.MustParseAddr("100.64.1.2")
	for range 9 {
		finish, err := s.attempts.reserve(addr, now)
		require.NoError(t, err)
		finish(false)
	}
	bad := phoneFor(t, host.Public(), key)
	bad.proof.Token = "bad"
	require.Error(t, s.serveWitness(ctx, h.v, testCode, bad))
	require.NotNil(t, bad.ch)
	denied := phoneFor(t, host.Public(), key)
	require.Error(t, s.serveWitness(ctx, h.v, testCode, denied))
	require.Nil(t, denied.ch)
	now = now.Add(time.Hour)
	require.NoError(t, s.serveWitness(ctx, h.v, testCode, phoneFor(t, host.Public(), key)))
}

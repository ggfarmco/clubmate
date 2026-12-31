package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"clubmate/pkg/contract"
	"clubmate/pkg/tunnel"
)

var errWitnessRequired = errors.New("confirm this computer with a previously paired phone")

type witnessProof struct {
	Computer  string `json:"computer"`
	Check     string `json:"check"`
	Device    string `json:"device"`
	PublicKey []byte `json:"publicKey"`
	Signature []byte `json:"signature"`
	Token     string `json:"-"`
	Ticket    string `json:"ticket,omitempty"`
	Code      []byte `json:"code"`
}

type witnessChallenge struct {
	Computer string `json:"computer"`
	Check    string `json:"check"`
	Code     []byte `json:"code"`
}

const (
	codeOfComputer = "computer"
	codeOfPhone    = "phone"
)

// witnessDoors are the two ways to one proof receiver: a socket on a listener, and calls through the relay.
type witnessDoors struct {
	direct, relay http.Handler
	key           *tunnel.Static
}

// The local recovery action supplies a Tailscale listener, a relay stream or both. It must
// close them and the active connections when ctx ends.
type witnessTransport interface {
	serve(context.Context, witnessDoors) error
}

func (v machineVerifier) witnessCandidate(ctx context.Context) (*machineCheck, error) {
	r, err := v.call(ctx, contract.AdmissionParams{Action: contract.AdmissionBegin})
	if err != nil {
		return nil, err
	}
	if r.State != contract.AdmissionWitness {
		return nil, errAdmission
	}
	m, err := v.resolve(ctx, r)
	if errors.Is(err, errWitnessRequired) {
		return m, nil
	}
	return nil, err
}

// Only invoked by explicit local recovery. Do not mount on server.handler.
func (s *server) serveWitness(parent context.Context, v machineVerifier, code string, transport witnessTransport) error {
	if s == nil || code == "" || s.attempts == nil || s.now == nil || s.admitted() || transport == nil {
		return errAdmission
	}
	ctx, cancel := context.WithTimeout(parent, tunnel.InvitationLifetime)
	defer cancel()
	candidate, err := v.witnessCandidate(ctx)
	if err != nil {
		return err
	}
	// Edge authenticates the socket, enforces the single inner route and
	// charges the same address budget as pairing. No ordinary mux is mounted.
	key := candidate.primary
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.pairMu.Lock()
		defer s.pairMu.Unlock()
		if ctx.Err() != nil || candidate == nil || s.admitted() || r.Context().Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		link := linkFrom(r.Context())
		if link == nil || link.ch == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// An empty encrypted POST asks for the current challenge. The phone sends its proof
		// and token on the same channel, so only the computer that proved the code gets them.
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, tunnel.MaxPayload))
		if err != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		challenge := candidate.challenge
		if len(body) == 0 {
			writeJSON(w, http.StatusPreconditionRequired, witnessChallenge{Computer: challenge.Computer, Check: challenge.Check, Code: link.ch.CodeProof(code, codeOfComputer)})
			return
		}
		var p witnessProof
		token, ok := presentedToken(r)
		if !ok || json.Unmarshal(body, &p) != nil || p.Computer != challenge.Computer || p.Check != challenge.Check || p.Device == "" || !hmac.Equal(p.Code, link.ch.CodeProof(code, codeOfPhone)) || !link.ch.Signed(p.PublicKey, p.Device, p.Signature) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		p.Token = token
		current := *candidate
		if err = current.commitWitness(r.Context(), p); err != nil {
			// Bind consumes its nonce even on rejection. Do not extend the local
			// deadline or switch identities while issuing the next challenge.
			next, retryErr := v.witnessCandidate(ctx)
			if retryErr != nil || !next.matches(candidate.record) {
				candidate = nil
				onReplySent(r.Context(), cancel)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			candidate = next
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		candidate = nil
		onReplySent(r.Context(), cancel)
		w.WriteHeader(http.StatusNoContent)
	})
	return transport.serve(ctx, witnessDoors{
		direct: endsWith(ctx, s.witnessHandler(key, inner)),
		relay:  endsWith(ctx, s.witnessRelayHandler(inner)),
		key:    key,
	})
}

func endsWith(ctx context.Context, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctx.Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		request, stop := context.WithCancel(r.Context())
		defer stop()
		defer context.AfterFunc(ctx, stop)()
		h.ServeHTTP(w, r.WithContext(request))
	})
}

func (m *machineCheck) commitWitness(ctx context.Context, p witnessProof) error {
	if m.challenge.State != contract.AdmissionWitness || ctx.Err() != nil {
		return errAdmission
	}
	key, err := readStatic(ctx, m.vault.primary)
	if err != nil || !bytes.Equal(key.Public(), m.record.PublicKey) {
		return errAdmission
	}
	fp, err := m.verifier.fingerprint(ctx)
	if err != nil || fp != m.record.Fingerprint {
		return errAdmission
	}
	rec, err := m.vault.binding(ctx)
	switch {
	case errors.Is(err, errNoKey):
		m.record.WitnessPending = true
		if err = m.vault.save(ctx, m.record); err != nil {
			return err
		}
	case err != nil:
		return err
	case !rec.WitnessPending || !m.matches(rec):
		return errAdmission
	}
	d := &contract.DeviceBinding{Device: p.Device, PublicKey: p.PublicKey, TokenHash: hashToken(p.Token)}
	if p.Ticket != "" {
		d.TicketHash = hashToken(p.Ticket)
	}
	// Only the core sees the frozen rows. Import checks the token, deletion
	// mark and pin or original ticket in the same transaction as the binding.
	return m.complete(ctx, d)
}

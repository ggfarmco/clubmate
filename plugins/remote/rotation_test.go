package main

import (
	"context"
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/people"
	"clubmate/pkg/contract"
	"clubmate/pkg/tunnel"
)

func TestRotationRecoveryAndExpiry(t *testing.T) {
	for _, fail := range []string{"", contract.AdmissionReplace, contract.AdmissionBind, contract.AdmissionVerify} {
		t.Run("lost-"+fail, func(t *testing.T) {
			ctx := t.Context()
			h := newHost(t)
			h.start()
			m, err := h.v.begin(ctx)
			require.NoError(t, err)
			old := m.primary
			now := time.Now().UTC()
			call := m.verifier.call
			m.verifier.call = func(ctx context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
				r, err := call(ctx, p)
				if p.Action == fail {
					return contract.AdmissionResult{}, context.Canceled
				}
				return r, err
			}
			err = m.rotate(ctx, now)
			if fail != "" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			h.start()
			m, err = h.v.begin(ctx)
			require.NoError(t, err)
			require.NotEqual(t, old.Public(), m.primary.Public())
			require.Equal(t, old.Public(), m.previous(ctx, now.Add(7*24*time.Hour-time.Nanosecond)).Public())
			require.Nil(t, m.previous(ctx, now.Add(7*24*time.Hour)))
			stale, err := tunnel.NewStatic()
			require.NoError(t, err)
			require.NoError(t, saveStatic(ctx, m.vault.old, stale))
			require.Nil(t, m.previous(ctx, now))
		})
	}
}

func TestOldKeyDeletedOnFirstDirectUseAfterExpiry(t *testing.T) {
	ctx := t.Context()
	h := newHost(t)
	h.start()
	m, err := h.v.begin(ctx)
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, m.rotate(ctx, now))
	tc := &tunnelClient{ctx: ctx, keys: newKeyStore(m.record.Computer), machine: m, now: func() time.Time { return now }}
	keys, err := tc.hostKeys(ctx)
	require.NoError(t, err)
	require.Len(t, keys, 2)
	now = now.Add(oldKeyTTL)
	keys, err = tc.hostKeys(ctx)
	require.NoError(t, err)
	require.Len(t, keys, 1)
	_, err = m.vault.old.Load(ctx)
	require.ErrorIs(t, err, errNoKey)
}

func TestMainRotationSurvivesPrimaryWitness(t *testing.T) {
	ctx := t.Context()
	pub, phone, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	for _, tc := range []string{"valid", "expired", "too long", "missing deadline", "missing key", "same key", "damaged", "lost import reply"} {
		t.Run(tc, func(t *testing.T) {
			primary, tablet := staticFor(t), staticFor(t)
			h := legacyHost(t, pub, true, primary)
			tabletPub, tabletKey, err := ed25519.GenerateKey(nil)
			require.NoError(t, err)
			h.set("remote", "device/tablet", map[string]string{"id": "tablet", "tokenHash": hashToken("tablet-secret"), "ticketHash": hashToken("tablet-ticket")})
			h.set("core", "device.tablet", people.Device{ID: "tablet", Person: contract.PersonOwner, PublicKey: tabletPub})
			now := time.Now().UTC()
			until := now.Add(6 * 24 * time.Hour)
			old := h.store("A").old
			switch tc {
			case "expired":
				until = now.Add(-time.Hour)
			case "too long":
				until = now.Add(8 * 24 * time.Hour)
			}
			if tc != "missing deadline" {
				h.set("remote", "tunnelOldUntil", until)
			}
			switch tc {
			case "missing key":
			case "same key":
				require.NoError(t, saveStatic(ctx, old, primary))
			case "damaged":
				require.NoError(t, old.Save(ctx, "broken"))
			default:
				require.NoError(t, saveStatic(ctx, old, tablet))
			}
			h.start()
			s := witnessServer()
			offline := phoneFor(t, tablet.Public(), tabletKey)
			offline.proof.Device, offline.proof.Token, offline.proof.Ticket = "tablet", "tablet-secret", ""
			require.Error(t, s.serveWitness(ctx, h.v, testCode, offline))
			require.Nil(t, offline.ch)
			if tc == "lost import reply" {
				call := h.v.call
				h.v.call = func(ctx context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
					r, err := call(ctx, p)
					if p.Action == contract.AdmissionBind && err == nil {
						return contract.AdmissionResult{}, context.Canceled
					}
					return r, err
				}
				require.Error(t, s.serveWitness(ctx, h.v, testCode, phoneFor(t, primary.Public(), phone)))
			} else {
				require.NoError(t, s.serveWitness(ctx, h.v, testCode, phoneFor(t, primary.Public(), phone)))
			}
			h.start()
			m, err := h.v.begin(ctx)
			require.NoError(t, err)
			devices, err := people.New(h.db).Index(ctx, "A", m.record.Generation)
			require.NoError(t, err)
			require.Len(t, devices, 2)
			var imported []byte
			for _, d := range devices {
				if d.Device == "tablet" {
					imported = d.PublicKey
				}
			}
			require.Equal(t, []byte(tabletPub), imported)
			client := &tunnelClient{ctx: ctx, keys: newKeyStore("A"), machine: m, now: func() time.Time { return now }}
			check := func(want bool) {
				keys, err := client.hostKeys(ctx)
				require.NoError(t, err)
				require.Equal(t, primary.Public(), keys[0].Public())
				hs, first, err := tunnel.Initiate(tablet.Public(), nil, nil, "")
				require.NoError(t, err)
				id := tunnel.SocketChannel(first)
				serverChannel, second, err := tunnel.Respond(id, first, keys, nil)
				if !want {
					require.Error(t, err)
					require.Len(t, keys, 1)
					return
				}
				require.NoError(t, err)
				tabletChannel, err := hs.Finish(id, second)
				require.NoError(t, err)
				require.True(t, serverChannel.Signed(imported, "tablet", tabletChannel.Sign(tabletKey, "tablet")))
				require.True(t, m.record.Until.Equal(until))
			}
			valid := tc == "valid" || tc == "lost import reply"
			check(valid)
			h.set("remote", "tunnelOldUntil", now.Add(7*24*time.Hour))
			if valid {
				require.NoError(t, saveStatic(ctx, old, staticFor(t)))
				check(false)
				require.NoError(t, saveStatic(ctx, old, tablet))
				now = until
				check(false)
			}
			require.NoError(t, saveStatic(ctx, old, tablet))
			h.start()
			client.machine, err = h.v.begin(ctx)
			require.NoError(t, err)
			check(false)
		})
	}
}

func TestCancelledRotationReadKeepsAccess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := newHost(t)
	h.start()
	m, err := h.v.begin(ctx)
	require.NoError(t, err)
	client := newTunnelClient(t.Context(), nil, nil, newKeyStore(m.record.Computer), nil, func() {})
	client.machine = m
	client.on = true
	check := m.challenge
	reads := 0
	m.verifier.fingerprint = func(read context.Context) (string, error) {
		reads++
		if reads == 2 {
			cancel()
			return "", read.Err()
		}
		return "machine-A", nil
	}
	require.ErrorIs(t, client.rotate(ctx), context.Canceled)
	require.NoError(t, client.ctx.Err())
	require.Equal(t, check, m.challenge)
	record, err := m.vault.binding(t.Context())
	require.NoError(t, err)
	require.Nil(t, record.Pending)
	require.NoError(t, client.rotate(t.Context()))
	require.NotEqual(t, check.Generation, m.challenge.Generation)
}

func TestCancelledRotationAfterReplaceClosesAccess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := newHost(t)
	h.start()
	m, err := h.v.begin(ctx)
	require.NoError(t, err)
	client := newTunnelClient(t.Context(), nil, nil, newKeyStore(m.record.Computer), nil, func() {})
	client.machine = m
	client.on = true
	check := m.challenge
	m.verifier.call = func(ctx context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
		result, err := h.v.call(ctx, p)
		if p.Action == contract.AdmissionReplace && err == nil {
			cancel()
			return contract.AdmissionResult{}, ctx.Err()
		}
		return result, err
	}
	require.ErrorIs(t, client.rotate(ctx), context.Canceled)
	require.ErrorIs(t, context.Cause(client.ctx), errAdmission)
	h.start()
	next, err := h.v.begin(t.Context())
	require.NoError(t, err)
	require.NotEqual(t, check.Generation, next.challenge.Generation)
}

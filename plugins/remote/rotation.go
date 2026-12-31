package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/tunnel"
)

// Only in external storage. Stage the new secret before asking the core to
// reserve a generation, so even a lost replace response can be recovered.
type rotationIntent struct {
	Next  []byte
	Until time.Time
}

func (m *machineCheck) rotate(ctx context.Context, now time.Time) error {
	if m.challenge.State != contract.AdmissionReady {
		return errAdmission
	}
	if err := m.reread(ctx); err != nil {
		return err
	}
	next, err := tunnel.NewStatic()
	if err != nil {
		return err
	}
	rec := m.record
	rec.Pending = &rotationIntent{Next: next.Bytes(), Until: now.Add(oldKeyTTL)}
	if err = m.vault.save(ctx, rec); err != nil {
		return err
	}
	target := rec.MachineBinding
	target.PublicKey = next.Public()
	// From this point even a cancelled call may have consumed the nonce.
	// Stay closed until the core and the external record agree again.
	m.challenge.State = contract.AdmissionPending
	r, err := m.verifier.call(ctx, contract.AdmissionParams{Action: contract.AdmissionReplace, Check: m.challenge.Check, Machine: target, Expected: &contract.LineAdmission{MachineGeneration: rec.Generation}})
	if err != nil {
		return err
	}
	if r.State != contract.AdmissionRotate || r.Generation == "" || r.Generation == rec.Generation || r.Computer != rec.Computer || r.Check == "" {
		return errAdmission
	}
	m.challenge = r
	if err = m.finishRotation(ctx, rec); err != nil {
		return err
	}
	return m.complete(ctx, nil)
}

func (m *machineCheck) finishRotation(ctx context.Context, rec machineRecord) error {
	p := rec.Pending
	if p == nil || len(p.Next) != tunnel.KeySize || p.Until.IsZero() || rec.Generation == m.challenge.Generation {
		return errAdmission
	}
	next, err := tunnel.LoadStatic(p.Next)
	if err != nil || bytes.Equal(next.Public(), rec.PublicKey) {
		return errAdmission
	}
	switch {
	case bytes.Equal(m.primary.Public(), rec.PublicKey):
		if err = saveStatic(ctx, m.vault.old, m.primary); err != nil {
			return err
		}
		if err = saveStatic(ctx, m.vault.primary, next); err != nil {
			return err
		}
	case bytes.Equal(m.primary.Public(), next.Public()):
		// The primary write survived but the binding write did not.
	default:
		return errAdmission
	}
	rec.Previous, rec.Until = rec.PublicKey, p.Until
	rec.Generation, rec.PublicKey, rec.Pending = m.challenge.Generation, next.Public(), nil
	if err = m.vault.save(ctx, rec); err != nil {
		return err
	}
	m.record, m.primary = rec, next
	return nil
}

func (m *machineCheck) previous(ctx context.Context, now time.Time) *tunnel.Static {
	if len(m.record.Previous) != tunnel.KeySize || !now.Before(m.record.Until) || m.record.Until.Sub(now) > oldKeyTTL {
		return nil
	}
	old, err := readStatic(ctx, m.vault.old)
	if err != nil || !bytes.Equal(old.Public(), m.record.Previous) {
		return nil
	}
	return old
}

// Called under keyMu, after rereading the current generation. A locked
// item stays untouched and is still ineligible to answer a handshake.
func (m *machineCheck) expirePrevious(ctx context.Context, now time.Time) {
	r := m.record
	if r.Pending != nil || len(r.Previous) == 0 || now.Before(r.Until) {
		return
	}
	old, err := readStatic(ctx, m.vault.old)
	if err == nil {
		if !bytes.Equal(old.Public(), r.Previous) || m.vault.old.Remove(ctx) != nil {
			return
		}
	} else if !errors.Is(err, errNoKey) {
		return
	}
	r.Previous, r.Until = nil, time.Time{}
	if m.vault.save(ctx, r) == nil {
		m.record = r
	}
}

// main stored only a deadline in remote KV and the previous secret in
// the exact .old account. Snapshot both once, after the core commits the
// primary witness. Subsequent reads trust only the external binding.
func (m *machineCheck) importPrevious(ctx context.Context, now time.Time) error {
	var raw json.RawMessage
	found, err := m.verifier.legacyGet(ctx, "tunnelOldUntil", &raw)
	if err != nil || !found {
		return err
	}
	var until time.Time
	if json.Unmarshal(raw, &until) != nil || !now.Before(until) || until.Sub(now) > oldKeyTTL {
		return nil
	}
	old, err := readStatic(ctx, m.vault.old)
	if errors.Is(err, errNoKey) || errors.Is(err, errAdmission) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(old.Public(), m.record.PublicKey) {
		m.record.Previous, m.record.Until = old.Public(), until
	}
	return nil
}

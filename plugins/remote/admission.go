package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
)

var errAdmission = errors.New("remote access requires computer verification")

func (b hostBackend) admission(ctx context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
	var out struct {
		contract.AdmissionResult
		Devices []contract.DeviceBinding `json:"devices"`
	}
	if err := b.host.Call(ctx, contract.MethodAdmission, p, &out); err != nil {
		return contract.AdmissionResult{}, err
	}
	// Changes of one device also end in ready, and return no list.
	if out.State == contract.AdmissionReady && p.Device == nil && b.paired != nil {
		b.paired(out.Generation, out.Devices)
	}
	return out.AdmissionResult, nil
}

func (s *server) admitted() bool {
	return s != nil && s.access != nil && s.access() && (s.tun == nil || s.tun.ctx == nil || s.tun.ctx.Err() == nil)
}

type admitFunc func(context.Context, contract.AdmissionParams) (contract.AdmissionResult, error)
type machineVerifier struct {
	call        admitFunc
	fingerprint func(context.Context) (string, error)
	store       func(string) keyStore
	legacyGet   func(context.Context, string, any) (bool, error)
}

func (b hostBackend) verifier() machineVerifier {
	return machineVerifier{b.admission, machineFingerprint, newKeyStore, b.host.StorageGet}
}

type machineCheck struct {
	verifier  machineVerifier
	challenge contract.AdmissionResult
	vault     vault
	record    machineRecord
	primary   *tunnel.Static
}

func (v machineVerifier) begin(ctx context.Context) (*machineCheck, error) {
	r, err := v.call(ctx, contract.AdmissionParams{Action: contract.AdmissionBegin})
	if err != nil {
		return nil, err
	}
	return v.resolve(ctx, r)
}

// Only the local recovery action may call this, after the owner confirms
// loss of old grants. The core isolates those grants before returning new.
func (v machineVerifier) reset(ctx context.Context) (*machineCheck, error) {
	r, err := v.call(ctx, contract.AdmissionParams{Action: contract.AdmissionBegin})
	if err != nil {
		return nil, err
	}
	if r.Check == "" {
		return nil, errAdmission
	}
	r, err = v.call(ctx, contract.AdmissionParams{Action: contract.AdmissionReset, Check: r.Check})
	if err != nil {
		return nil, err
	}
	if r.State != contract.AdmissionNew {
		return nil, errAdmission
	}
	return v.resolve(ctx, r)
}

func (v machineVerifier) resolve(ctx context.Context, r contract.AdmissionResult) (*machineCheck, error) {
	if r.Check == "" || r.Computer == "" || r.Generation == "" {
		return nil, errAdmission
	}
	switch r.State {
	case contract.AdmissionNew, contract.AdmissionResume, contract.AdmissionRotate, contract.AdmissionWitness, contract.AdmissionVerify:
	default:
		return nil, errAdmission
	}
	store, err := v.store(r.Computer).open()
	if err != nil {
		return nil, err
	}
	m := &machineCheck{verifier: v, challenge: r, vault: store}
	fp, err := v.fingerprint(ctx)
	if err != nil {
		return nil, err
	}
	if fp == "" {
		return nil, errAdmission
	}
	// Always read the primary first, even on a fresh intent. Never consult
	// .old to establish the identity of a machine.
	key, kerr := readStatic(ctx, store.primary)
	if kerr != nil && !errors.Is(kerr, errNoKey) {
		return nil, kerr
	}
	rec, rerr := store.binding(ctx)
	if rerr != nil && !errors.Is(rerr, errNoKey) {
		return nil, rerr
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if r.State == contract.AdmissionResume && errors.Is(rerr, errNoKey) {
		next, err := v.call(ctx, contract.AdmissionParams{Action: contract.AdmissionBind, Check: r.Check, Result: contract.AdmissionMissing, Machine: contract.MachineBinding{Computer: r.Computer, Generation: r.Generation}})
		if err != nil {
			return nil, err
		}
		if next.State != contract.AdmissionNew || next.Computer == r.Computer || next.Generation == r.Generation {
			return nil, errAdmission
		}
		return v.resolve(ctx, next)
	}
	if r.State == contract.AdmissionNew {
		if kerr == nil || rerr == nil {
			return nil, errAdmission
		}
		key, err = tunnel.NewStatic()
		if err != nil {
			return nil, err
		}
		if err = saveStatic(ctx, store.primary, key); err != nil {
			return nil, err
		}
	} else if kerr != nil {
		return nil, kerr
	}
	m.primary = key
	m.record = machineRecord{MachineBinding: contract.MachineBinding{Computer: r.Computer, Generation: r.Generation, PublicKey: key.Public(), Fingerprint: fp}}
	if r.State == contract.AdmissionWitness {
		if rerr == nil && (!rec.WitnessPending || !m.matches(rec)) {
			return nil, errAdmission
		}
		return m, errWitnessRequired
	}
	if r.State == contract.AdmissionNew {
		if err = store.save(ctx, m.record); err != nil {
			return nil, err
		}
	} else {
		if rerr != nil {
			return nil, rerr
		}
		if rec.Computer != r.Computer || rec.Fingerprint != fp || rec.WitnessPending && r.State != contract.AdmissionVerify {
			return nil, errAdmission
		}
		if r.State == contract.AdmissionRotate && rec.Pending != nil {
			if err = m.finishRotation(ctx, rec); err != nil {
				return nil, err
			}
		} else if !m.matches(rec) {
			return nil, errAdmission
		}
	}
	if err = m.complete(ctx, nil); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *machineCheck) matches(rec machineRecord) bool {
	return rec.Computer == m.record.Computer && rec.Generation == m.record.Generation && rec.Fingerprint == m.record.Fingerprint && bytes.Equal(rec.PublicKey, m.record.PublicKey)
}
func (m *machineCheck) reread(ctx context.Context) error {
	key, err := readStatic(ctx, m.vault.primary)
	if err != nil {
		return err
	}
	rec, err := m.vault.binding(ctx)
	if err != nil {
		return err
	}
	fp, err := m.verifier.fingerprint(ctx)
	if err != nil {
		return err
	}
	if !m.matches(rec) || fp != rec.Fingerprint || !bytes.Equal(key.Public(), rec.PublicKey) {
		return errAdmission
	}
	m.primary, m.record = key, rec
	return ctx.Err()
}
func (m *machineCheck) complete(ctx context.Context, device *contract.DeviceBinding) error {
	for _, action := range []string{contract.AdmissionBind, contract.AdmissionVerify} {
		if action == contract.AdmissionBind && m.challenge.State == contract.AdmissionVerify {
			continue
		}
		if err := m.reread(ctx); err != nil {
			return err
		}
		// A provisional witness must never authorize a legacy snapshot.
		// Only the core's committed import can advance it to verify.
		if m.record.WitnessPending && action == contract.AdmissionVerify {
			if err := m.importPrevious(ctx, time.Now()); err != nil {
				return err
			}
			m.record.WitnessPending = false
			if err := m.vault.save(ctx, m.record); err != nil {
				return err
			}
			if err := m.reread(ctx); err != nil {
				return err
			}
			if m.record.WitnessPending {
				return errAdmission
			}
		}
		r, err := m.verifier.call(ctx, contract.AdmissionParams{Action: action, Check: m.challenge.Check, Machine: m.record.MachineBinding, Device: device, Result: contract.AdmissionReady})
		if err != nil {
			return err
		}
		want := contract.AdmissionVerify
		if action == contract.AdmissionVerify {
			want = contract.AdmissionReady
		}
		if r.State != want || r.Check == "" || r.Check == m.challenge.Check || r.Generation != m.record.Generation || r.Computer != m.record.Computer {
			return errAdmission
		}
		m.challenge = r
		device = nil
	}
	return ctx.Err()
}

// change asks the core for one change of a device. It holds no lock while the core answers, and server.changes keeps the key as it is.
func (c *tunnelClient) change(ctx context.Context, action string, expected contract.LineAdmission, d contract.DeviceBinding) (contract.LineAdmission, error) {
	m, check, machine, err := c.proof(ctx)
	if err != nil {
		return contract.LineAdmission{}, err
	}
	expected.MachineGeneration = machine.Generation
	r, err := m.verifier.call(ctx, contract.AdmissionParams{Action: action, Check: check, Machine: machine, Expected: &expected, Device: &d})
	c.keyMu.Lock()
	same := c.machine == m
	c.keyMu.Unlock()
	if !same {
		return contract.LineAdmission{}, fmt.Errorf("the check of this computer ended: %w", context.Canceled)
	}
	if err != nil {
		return contract.LineAdmission{}, err
	}
	return contract.LineAdmission{MachineGeneration: machine.Generation, DeviceGeneration: r.Generation, Operation: d.Operation}, nil
}

// proof reads the key again and copies what the core checks in a change.
func (c *tunnelClient) proof(ctx context.Context) (*machineCheck, string, contract.MachineBinding, error) {
	c.keyMu.Lock()
	defer c.keyMu.Unlock()
	if err := c.refreshKeys(ctx); err != nil {
		return nil, "", contract.MachineBinding{}, err
	}
	m := c.machine
	if m.challenge.State != contract.AdmissionReady {
		return nil, "", contract.MachineBinding{}, errAdmission
	}
	return m, m.challenge.Check, m.record.MachineBinding, nil
}

// lineOf names a pairing that the core made without this plugin, with the machine key of now.
func (c *tunnelClient) lineOf(ctx context.Context, d contract.DeviceBinding) (contract.LineAdmission, error) {
	c.keyMu.Lock()
	defer c.keyMu.Unlock()
	if err := c.refreshKeys(ctx); err != nil {
		return contract.LineAdmission{}, err
	}
	return contract.LineAdmission{MachineGeneration: c.machine.record.Generation, DeviceGeneration: d.Generation, Operation: d.Operation}, nil
}

// A tunnel may only attach to a verified installation. In particular it
// cannot turn a missing primary into a new key, or start a migration.
func (a machineAccount) attach(ctx context.Context, kv kvStore) (*machineCheck, error) {
	h, ok := kv.(*pluginsdk.Host)
	if !ok || h == nil {
		return nil, errAdmission
	}
	return hostBackend{host: h}.verifier().attach(ctx, string(a))
}

func (v machineVerifier) attach(ctx context.Context, id string) (*machineCheck, error) {
	r, err := v.call(ctx, contract.AdmissionParams{Action: contract.AdmissionBegin})
	if err != nil {
		return nil, err
	}
	if r.State != contract.AdmissionVerify || r.Computer != id {
		return nil, errAdmission
	}
	return v.resolve(ctx, r)
}

// Disable is sent over the supervisor pipe even if the request that found
// the lost proof has gone away. The next admission needs a fresh challenge.
func (c *tunnelClient) disableAdmission(ctx context.Context) {
	var call admitFunc
	if c.machine != nil {
		call = c.machine.verifier.call
	} else if host, ok := c.kv.(*pluginsdk.Host); ok && host != nil {
		call = hostBackend{host: host}.admission
	}
	if call == nil {
		return
	}
	disable, cancel := context.WithTimeout(context.WithoutCancel(ctx), lineSetup)
	defer cancel()
	if _, err := call(disable, contract.AdmissionParams{Action: contract.AdmissionDisable}); err != nil {
		logEvent("tunnel", "err", "could not confirm admission shutdown")
	}
}

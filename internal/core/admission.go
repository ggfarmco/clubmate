package core

import (
	"context"
	"crypto/rand"
	"errors"

	"clubmate/internal/kv"
	"clubmate/internal/people"
	"clubmate/pkg/contract"
)

var ErrAdmissionPending = errors.New("computer verification is pending")

// Admit never calls the vault. The private pipe returns between each step.
// The supervisor must Disable on loss of its current remote instance.
func (c *Computer) Admit(p contract.AdmissionParams) (contract.AdmissionResult, error) {
	return c.AdmitContext(context.Background(), p)
}

func (c *Computer) AdmitContext(ctx context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
	denied := contract.AdmissionResult{State: contract.AdmissionDenied}
	if c == nil || c.store == nil {
		return denied, ErrAdmissionPending
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p.Action == contract.AdmissionDisable {
		c.check, c.ready = "", false
		return denied, nil
	}
	if p.Action != contract.AdmissionBegin && (c.check == "" || p.Check != c.check) {
		return denied, ErrAdmissionPending
	}
	if c.ready && p.ChangesDevice() {
		return c.changeDevice(ctx, p)
	}
	wasReady := c.ready
	c.ready, c.check = false, ""
	if p.Result == contract.AdmissionRetry {
		return contract.AdmissionResult{State: contract.AdmissionRetry}, nil
	}
	local, key := c.now, c.key
	var result contract.AdmissionResult
	err := c.store.Update(ctx, func(tx *kv.Tx) error {
		s, err := readSnapshot(tx)
		if err != nil {
			return err
		}
		i := s.intent
		if p.Action == contract.AdmissionReset {
			if key != pendingComputerKey {
				if err := pending(tx, s, local.Name, &local); err != nil {
					return err
				}
				key = pendingComputerKey
			}
			i, err = reset(tx, local)
			if err != nil {
				return err
			}
		} else if s.CanImport() != nil {
			if p.Action != contract.AdmissionBegin {
				return ErrAdmissionPending
			}
			result = contract.AdmissionResult{State: contract.AdmissionDenied, Check: rand.Text()}
			return nil
		}
		switch p.Action {
		case contract.AdmissionReset:
		// The old authority was isolated above, even for an invalid snapshot.
		case contract.AdmissionBegin:
			if i.Mode == contract.AdmissionNew {
				i, err = startSetup(tx, local, false)
				if err != nil {
					return err
				}
			}
		case contract.AdmissionReplace:
			if !s.mayRotate(wasReady, p) {
				return ErrAdmissionPending
			}
			i.Mode, i.Generation = contract.AdmissionRotate, rand.Text()
			p.Machine.Generation = i.Generation
			i.Next = &p.Machine
			if err := tx.Put(computerNamespace, intentKey, i); err != nil {
				return err
			}
		case contract.AdmissionBind:
			// A missing record on an interrupted new install is distinct
			// from a locked vault. Only the former permits another fresh id.
			if i.missingExternalRecord(p) {
				i, err = startSetup(tx, local, s.CoreID != "")
				if err != nil {
					return err
				}
				break
			}
			if i.Mode == contract.AdmissionVerify || !s.accepts(p) {
				return ErrAdmissionPending
			}
			if err := install(tx, s, p.Machine, p.Device, local); err != nil {
				return err
			}
			i.Mode = contract.AdmissionVerify
		case contract.AdmissionVerify:
			if i.Mode != contract.AdmissionVerify || !s.accepts(p) {
				return ErrAdmissionPending
			}
			if key == pendingComputerKey {
				if err := retire(tx, local); err != nil {
					return err
				}
			}
			key, local.ID = computerKey, i.Computer
			if err := tx.Put(computerNamespace, computerKey, local); err != nil {
				return err
			}
			i.Mode = contract.AdmissionReady
		default:
			return ErrAdmissionPending
		}
		result = contract.AdmissionResult{State: i.Mode, Computer: i.Computer, Generation: i.Generation, Check: rand.Text()}
		return nil
	})
	if err != nil {
		return denied, err
	}
	c.now, c.key = local, key
	c.ready, c.check = result.State == contract.AdmissionReady, result.Check
	return result, nil
}

func (c *Computer) changeDevice(ctx context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
	var generation string
	err := c.store.Update(ctx, func(tx *kv.Tx) error {
		s, err := readSnapshot(tx)
		if err != nil {
			return err
		}
		if s.CanImport() != nil || s.intent.Mode != contract.AdmissionVerify || s.CoreID != c.now.ID || p.Machine.Computer != s.CoreID {
			return ErrAdmissionPending
		}
		generation, err = people.Change(tx, p)
		return err
	})
	if err != nil {
		return contract.AdmissionResult{State: contract.AdmissionDenied}, err
	}
	return contract.AdmissionResult{State: contract.AdmissionReady, Computer: c.now.ID, Generation: generation}, nil
}

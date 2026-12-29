package people

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"reflect"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

const (
	active  = "@people"
	machine = "computer.binding"
)

// Binding is the sole source of live credentials. Old core/device.* rows
// are legacy input only and never participate in a grant.
func Binding(tx *kv.Tx, id string) (contract.DeviceBinding, bool, error) {
	var d contract.DeviceBinding
	if !validID(id) {
		return d, false, ErrInvalidDevice
	}
	found, err := tx.Read(active, devicePrefix+id, &d)
	if err != nil {
		return contract.DeviceBinding{}, false, err
	}
	if found && (d.Device != id || !validPair(d) || d.Operation == "" || d.Generation == "") {
		return contract.DeviceBinding{}, false, ErrBinding
	}
	return d, found, nil
}

func machineMatches(tx *kv.Tx, id, generation string) error {
	imported, err := Imported(tx)
	if err != nil {
		return err
	}
	if imported != id {
		return ErrBinding
	}
	var m contract.MachineBinding
	ok, err := tx.Read(namespace, machine, &m)
	if err != nil {
		return err
	}
	if !ok || id == "" || generation == "" || m.Computer != id || m.Generation != generation {
		return ErrBinding
	}
	return nil
}

// Active rechecks the exact pinned pairing on grant and ticket consumption.
func Active(tx *kv.Tx, computer, id string, line *contract.LineAdmission) (contract.DeviceBinding, error) {
	d, err := currentPair(tx, computer, id, line)
	if err == nil && d.Legacy {
		return contract.DeviceBinding{}, ErrBinding
	}
	return d, err
}

func currentPair(tx *kv.Tx, computer, id string, line *contract.LineAdmission) (contract.DeviceBinding, error) {
	if line == nil {
		return contract.DeviceBinding{}, ErrBinding
	}
	if err := machineMatches(tx, computer, line.MachineGeneration); err != nil {
		return contract.DeviceBinding{}, err
	}
	d, ok, err := Binding(tx, id)
	if err != nil {
		return contract.DeviceBinding{}, err
	}
	if !ok || !matches(d, line) {
		return contract.DeviceBinding{}, ErrBinding
	}
	return d, nil
}

func (p *People) Pin(ctx context.Context, in contract.DevicePinParams) (contract.DevicePinResult, error) {
	var out contract.DevicePinResult
	err := p.store.Update(ctx, func(tx *kv.Tx) error {
		d, err := currentPair(tx, in.Computer, in.Device, in.Admission)
		if err != nil {
			return err
		}
		out, err = proof(d, in.PublicKey, in.TokenHash, in.TicketHash, in.Mode)
		if err != nil || out.ProofRequired || !d.Legacy {
			return err
		}
		d.PublicKey, d.Legacy = out.PublicKey, false
		return tx.Put(active, devicePrefix+d.Device, d)
	})
	if err != nil {
		return contract.DevicePinResult{}, err
	}
	return out, nil
}

// Index is for the private remote pipe, after machine verification.
func (p *People) Index(ctx context.Context, id, generation string) ([]contract.DeviceBinding, error) {
	var out []contract.DeviceBinding
	err := p.store.Update(ctx, func(tx *kv.Tx) error {
		if err := machineMatches(tx, id, generation); err != nil {
			return err
		}
		return tx.Each(active, devicePrefix+"*", func(k string, raw json.RawMessage) error {
			var d contract.DeviceBinding
			if json.Unmarshal(raw, &d) != nil || k != devicePrefix+d.Device || !validPair(d) || d.Generation == "" || d.Operation == "" {
				return ErrBinding
			}
			out = append(out, d)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type receipt struct {
	Action     string
	Request    contract.DeviceBinding
	Expected   contract.LineAdmission
	Generation string
}

// Change commits a receipt even for a revoke. A retry resolves the original
// outcome and never reinstates a superseded binding.
func Change(tx *kv.Tx, p contract.AdmissionParams) (string, error) {
	if p.Device == nil || p.Expected == nil {
		return "", ErrBinding
	}
	d := *p.Device
	if !validID(d.Operation) || !validID(d.Device) || d.Device == p.Machine.Computer {
		return "", ErrBinding
	}
	if err := machineMatches(tx, p.Machine.Computer, p.Expected.MachineGeneration); err != nil {
		return "", err
	}
	r := receipt{Action: p.Action, Request: d, Expected: *p.Expected}
	var old receipt
	ok, err := tx.Read(active, "operation."+d.Operation, &old)
	if err != nil {
		return "", err
	}
	if ok {
		r.Generation = old.Generation
		if !reflect.DeepEqual(old, r) {
			return "", ErrBinding
		}
		return old.Generation, nil
	}
	current, found, err := Binding(tx, d.Device)
	if err != nil {
		return "", err
	}
	switch p.Action {
	case contract.AdmissionBind:
		if found || p.Expected.DeviceGeneration != "" || p.Expected.Operation != "" {
			return "", ErrBinding
		}
	case contract.AdmissionReplace, contract.AdmissionRevoke:
		if !found || !matches(current, p.Expected) {
			return "", ErrBinding
		}
	default:
		return "", ErrBinding
	}
	if p.Action == contract.AdmissionRevoke {
		r.Generation = current.Generation
		_, err = tx.Exec("DELETE FROM kv WHERE plugin=? AND key=?", active, devicePrefix+d.Device)
	} else {
		if !validPair(d) || d.Legacy || !validID(d.Invitation) || d.TicketHash == "" || d.Generation != "" {
			return "", ErrBinding
		}
		var spent string
		if used, e := tx.Read(active, "spent."+d.Invitation, &spent); e != nil {
			return "", e
		} else if used {
			return "", ErrBinding
		}
		if err := tx.Put(active, "spent."+d.Invitation, d.Operation); err != nil {
			return "", err
		}
		d.Generation = rand.Text()
		r.Generation = d.Generation
		err = tx.Put(active, devicePrefix+d.Device, d)
	}
	if err != nil {
		return "", err
	}
	return r.Generation, tx.Put(active, "operation."+d.Operation, r)
}

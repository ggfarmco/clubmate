package core

import (
	"bytes"

	"clubmate/pkg/contract"
)

func complete(b contract.MachineBinding) bool {
	return b.Computer != "" && b.Generation != "" && b.Fingerprint != "" && len(b.PublicKey) == 32 && !bytes.Equal(b.PublicKey, make([]byte, 32))
}

func sameMachine(a, b contract.MachineBinding) bool {
	return complete(a) && a.Computer == b.Computer && a.Generation == b.Generation && a.Fingerprint == b.Fingerprint && bytes.Equal(a.PublicKey, b.PublicKey)
}

func (s MigrationSnapshot) initialMode() string {
	switch {
	case s.invalid || s.Binding != nil || s.imported || s.CoreID != "" && s.RemoteID != "" && s.CoreID != s.RemoteID:
		return contract.AdmissionDenied
	case s.CoreID != "" || s.RemoteID != "":
		return contract.AdmissionWitness
	case !s.PriorState:
		return contract.AdmissionNew
	default:
		return contract.AdmissionDenied
	}
}

func (s MigrationSnapshot) CanImport() error {
	i := s.intent
	if s.invalid || i.Computer == "" || i.Generation == "" || s.CoreID != "" && s.CoreID != i.Computer || s.RemoteID != "" && s.RemoteID != i.Computer {
		return ErrAdmissionPending
	}
	switch i.Mode {
	case contract.AdmissionWitness:
		if s.initialMode() == contract.AdmissionWitness && i.OriginalCore == s.CoreID && i.OriginalRemote == s.RemoteID {
			return nil
		}
	case contract.AdmissionNew, contract.AdmissionResume:
		if s.Binding == nil && !s.imported && s.CoreID == s.RemoteID {
			return nil
		}
	case contract.AdmissionVerify, contract.AdmissionRotate:
		if !s.imported || s.CoreID == "" || s.RemoteID == "" || s.Binding == nil || s.Binding.Computer != i.Computer {
			return ErrAdmissionPending
		}
		if i.Mode == contract.AdmissionVerify && i.Generation == s.Binding.Generation {
			return nil
		}
		if i.Mode == contract.AdmissionRotate && i.Next != nil && complete(*i.Next) && i.Generation == i.Next.Generation && i.Computer == i.Next.Computer && s.Binding.Fingerprint == i.Next.Fingerprint {
			return nil
		}
	}
	return ErrAdmissionPending
}

func (s MigrationSnapshot) accepts(p contract.AdmissionParams) bool {
	i, m := s.intent, p.Machine
	if s.CanImport() != nil || !complete(m) || m.Computer != i.Computer || m.Generation != i.Generation || p.Result != contract.AdmissionReady {
		return false
	}
	switch i.Mode {
	case contract.AdmissionWitness:
		return p.Device != nil
	case contract.AdmissionResume:
		return p.Device == nil
	case contract.AdmissionRotate:
		return p.Device == nil && sameMachine(*i.Next, m)
	case contract.AdmissionVerify:
		return p.Device == nil && sameMachine(*s.Binding, m)
	}
	return false
}

func (s MigrationSnapshot) mayRotate(ready bool, p contract.AdmissionParams) bool {
	return ready && s.intent.Mode == contract.AdmissionVerify && p.Device == nil &&
		p.Expected != nil && p.Expected.MachineGeneration == s.intent.Generation &&
		complete(p.Machine) && p.Machine.Computer == s.intent.Computer &&
		p.Machine.Fingerprint == s.Binding.Fingerprint && !bytes.Equal(p.Machine.PublicKey, s.Binding.PublicKey)
}

func (i machineIntent) missingExternalRecord(p contract.AdmissionParams) bool {
	return i.Mode == contract.AdmissionResume && p.Result == contract.AdmissionMissing && p.Machine.Computer == i.Computer && p.Machine.Generation == i.Generation && p.Device == nil
}

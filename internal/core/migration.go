package core

import (
	"cmp"
	"crypto/rand"

	"clubmate/internal/kv"
	"clubmate/internal/people"
	"clubmate/pkg/contract"
)

type MigrationSnapshot struct {
	CoreID, RemoteID  string
	name              string
	PriorState        bool
	Binding           *contract.MachineBinding
	intent            machineIntent
	invalid, imported bool
}

type machineIntent struct {
	Mode                         string
	Computer, Generation         string
	Next                         *contract.MachineBinding
	OriginalCore, OriginalRemote string
}

func readSnapshot(tx *kv.Tx) (MigrationSnapshot, error) {
	var s MigrationSnapshot
	for ns, id := range map[string]*string{computerNamespace: &s.CoreID, "remote": &s.RemoteID} {
		var d contract.Computer
		ok, err := tx.Read(ns, computerKey, &d)
		if !ok && err != nil {
			return s, err
		}
		if ok && (err != nil || d.ID == "") {
			s.invalid = true
		}
		*id = d.ID
		if ns == computerNamespace && err == nil {
			s.name = d.Name
		}
	}
	var b contract.MachineBinding
	if ok, err := tx.Read(computerNamespace, bindingKey, &b); ok {
		s.Binding = &b
		if err != nil || !complete(b) {
			s.invalid = true
		}
	} else if err != nil {
		return s, err
	}
	if ok, err := tx.Read(computerNamespace, intentKey, &s.intent); ok {
		if err != nil || s.intent.Mode == "" {
			s.invalid = true
		}
	} else if err != nil {
		return s, err
	}
	importID, err := people.Imported(tx)
	if err == people.ErrBinding || importID != "" && importID != s.CoreID {
		s.invalid = true
	} else if err != nil {
		return s, err
	}
	s.imported = importID != ""
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM kv WHERE NOT (plugin='@core' AND key='migration/client-screens') AND NOT (plugin='core' AND key='computer.pending'))`).Scan(&s.PriorState)
	return s, err
}

func preflight(tx *kv.Tx) (MigrationSnapshot, error) {
	s, err := readSnapshot(tx)
	if err != nil {
		return s, err
	}
	initial := s.intent.Mode == "" && s.Binding == nil && !s.imported
	moved, err := people.Freeze(tx, initial)
	if err != nil {
		return s, err
	}
	if moved && !initial {
		s.invalid = true
	}
	if s.intent.Mode == "" || s.invalid {
		mode := s.initialMode()
		s.intent = machineIntent{Mode: mode, Computer: cmp.Or(s.CoreID, s.RemoteID), Generation: rand.Text()}
		if mode == contract.AdmissionWitness {
			s.intent.OriginalCore, s.intent.OriginalRemote = s.CoreID, s.RemoteID
		}
		if mode == contract.AdmissionNew {
			s.intent.Computer = rand.Text()
		}
		if err := tx.Put(computerNamespace, intentKey, s.intent); err != nil {
			return s, err
		}
	}

	return s, nil
}

func install(tx *kv.Tx, s MigrationSnapshot, m contract.MachineBinding, witness *contract.DeviceBinding, local contract.Computer) error {
	if !s.imported {
		if err := people.Import(tx, m.Computer, witness); err != nil {
			return err
		}
	}
	local.ID = m.Computer
	if err := tx.Put(computerNamespace, computerKey, local); err != nil {
		return err
	}
	if s.RemoteID == "" {
		if err := tx.Put("remote", computerKey, local); err != nil {
			return err
		}
	}
	if err := tx.Put(computerNamespace, bindingKey, m); err != nil {
		return err
	}
	return tx.Put(computerNamespace, intentKey, machineIntent{Mode: contract.AdmissionVerify, Computer: m.Computer, Generation: m.Generation})
}

func retire(tx *kv.Tx, local contract.Computer) error {
	var ids []string
	if _, err := tx.Read(computerNamespace, retiredKey, &ids); err != nil {
		return err
	}
	if err := tx.Put(computerNamespace, retiredKey, append(ids, local.ID)); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM kv WHERE plugin=? AND key=?", computerNamespace, pendingComputerKey)
	return err
}

// startSetup reserves an id before the host may create its key. A restart
// can only read that external record or reserve a different id.
func startSetup(tx *kv.Tx, next contract.Computer, replaceIDs bool) (machineIntent, error) {
	i := machineIntent{Mode: contract.AdmissionNew, Computer: rand.Text(), Generation: rand.Text()}
	if replaceIDs {
		next.ID = i.Computer
		for _, ns := range []string{computerNamespace, "remote"} {
			if err := tx.Put(ns, computerKey, next); err != nil {
				return i, err
			}
		}
	}
	durable := i
	durable.Mode = contract.AdmissionResume
	return i, tx.Put(computerNamespace, intentKey, durable)
}

func reset(tx *kv.Tx, next contract.Computer) (machineIntent, error) {
	if err := people.Reset(tx); err != nil {
		return machineIntent{}, err
	}
	if _, err := tx.Exec("DELETE FROM kv WHERE plugin=? AND key=?", computerNamespace, bindingKey); err != nil {
		return machineIntent{}, err
	}
	return startSetup(tx, next, true)
}

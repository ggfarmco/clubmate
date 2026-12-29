package core

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"clubmate/internal/kv"
	"clubmate/internal/people"
	"clubmate/pkg/contract"
)

func TestRemoteBaseAdmission(t *testing.T) {
	for _, action := range []string{"", contract.AdmissionBegin, contract.AdmissionBind, contract.AdmissionRevoke, contract.AdmissionReplace, contract.AdmissionVerify, contract.AdmissionReset, contract.AdmissionDisable} {
		got, err := new(Computer).Admit(contract.AdmissionParams{Action: action, Result: contract.AdmissionReady, Check: "client"})
		require.ErrorIs(t, err, ErrAdmissionPending)
		require.Equal(t, contract.AdmissionDenied, got.State)
	}
}

func openAdmission(t *testing.T, path string) (*kv.Store, *Computer) {
	t.Helper()
	db, err := kv.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	c, err := OpenComputer(t.Context(), db)
	require.NoError(t, err)
	return db, c
}

func step(t *testing.T, c *Computer, p contract.AdmissionParams, state string) contract.AdmissionResult {
	t.Helper()
	r, err := c.Admit(p)
	require.NoError(t, err)
	require.Equal(t, state, r.State)
	return r
}

func begin(t *testing.T, c *Computer, state string) contract.AdmissionResult {
	t.Helper()
	return step(t, c, contract.AdmissionParams{Action: contract.AdmissionBegin}, state)
}

func hostRecord(r contract.AdmissionResult) contract.MachineBinding {
	return contract.MachineBinding{Computer: r.Computer, Generation: r.Generation, Fingerprint: "A", PublicKey: bytes.Repeat([]byte{7}, 32)}
}

func answer(r contract.AdmissionResult, m contract.MachineBinding) contract.AdmissionParams {
	action := contract.AdmissionBind
	if r.State == contract.AdmissionVerify {
		action = contract.AdmissionVerify
	}
	return contract.AdmissionParams{Action: action, Check: r.Check, Machine: m, Result: contract.AdmissionReady}
}

func TestAdmissionCrashAndLockedVault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	db, c := openAdmission(t, path)
	pending := c.Get()
	r := begin(t, c, contract.AdmissionNew)
	require.NotEqual(t, pending.ID, r.Computer)
	record := hostRecord(r)
	require.NoError(t, db.Close())
	db, c = openAdmission(t, path)
	require.Equal(t, pending, c.Get())
	_, err := c.Admit(answer(r, record))
	require.ErrorIs(t, err, ErrAdmissionPending)
	r = begin(t, c, contract.AdmissionResume)
	// The remote process is suspended at its vault read. Neither the local
	// click nor a rename needs that read, even while a challenge is open.
	synctest.Test(t, func(t *testing.T) {
		got := make(chan contract.Computer, 1)
		go func() { got <- c.Get() }()
		synctest.Wait()
		select {
		case v := <-got:
			require.Equal(t, pending, v)
		default:
			t.Fatal("local identity waited for external verification")
		}
	})
	_, err = c.Rename(t.Context(), "renamed")
	require.NoError(t, err)
	locked := answer(r, record)
	locked.Result = contract.AdmissionRetry
	step(t, c, locked, contract.AdmissionRetry)
	_, err = c.Admit(answer(r, record))
	require.Error(t, err)
	r = begin(t, c, contract.AdmissionResume)
	step(t, c, answer(r, record), contract.AdmissionVerify)
	require.Equal(t, pending.ID, c.Get().ID)
	require.NoError(t, db.Close())
	db, c = openAdmission(t, path)
	r = begin(t, c, contract.AdmissionVerify)
	bad := record
	bad.Fingerprint = "B"
	_, err = c.Admit(answer(r, bad))
	require.Error(t, err)
	require.Equal(t, pending.ID, c.Get().ID)
	r = begin(t, c, contract.AdmissionVerify)
	ready := step(t, c, answer(r, record), contract.AdmissionReady)
	require.Equal(t, contract.Computer{ID: record.Computer, Name: "renamed"}, c.Get())
	checkRetired(t, db, pending.ID)
	before, _, err := db.Get(t.Context(), "core", bindingKey)
	require.NoError(t, err)
	_, err = c.Rename(t.Context(), "second")
	require.NoError(t, err)
	after, _, err := db.Get(t.Context(), "core", bindingKey)
	require.NoError(t, err)
	require.Equal(t, before, after)
	next := record
	next.PublicKey = bytes.Repeat([]byte{8}, 32)
	rotate := contract.AdmissionParams{Action: contract.AdmissionReplace, Machine: next, Check: ready.Check, Expected: &contract.LineAdmission{MachineGeneration: record.Generation}}
	r = step(t, c, rotate, contract.AdmissionRotate)
	next.Generation = r.Generation
	require.NotEqual(t, record.Generation, next.Generation)
	require.NoError(t, db.Close())
	db, c = openAdmission(t, path)
	r = begin(t, c, contract.AdmissionRotate)
	_, err = c.Admit(answer(r, record))
	require.Error(t, err)
	r = begin(t, c, contract.AdmissionRotate)
	r = step(t, c, answer(r, next), contract.AdmissionVerify)
	step(t, c, answer(r, next), contract.AdmissionReady)
	require.NoError(t, db.Close())
	_, c = openAdmission(t, path)
	r = begin(t, c, contract.AdmissionVerify)
	rotate.Check = r.Check
	rotate.Machine = record
	rotate.Expected.MachineGeneration = next.Generation
	_, err = c.Admit(rotate)
	require.Error(t, err, "a begin challenge is not authority to replace the host key")
}

func checkRetired(t *testing.T, db *kv.Store, id string) {
	t.Helper()
	_, ok, err := db.Get(t.Context(), "core", pendingComputerKey)
	require.NoError(t, err)
	require.False(t, ok)
	raw, _, err := db.Get(t.Context(), "core", retiredKey)
	require.NoError(t, err)
	require.Contains(t, string(raw), id)
}

func TestDeviceTransitions(t *testing.T) {
	db, c := openAdmission(t, filepath.Join(t.TempDir(), "plugins.db"))
	r := begin(t, c, contract.AdmissionNew)
	m := hostRecord(r)
	r = step(t, c, answer(r, m), contract.AdmissionVerify)
	r = step(t, c, answer(r, m), contract.AdmissionReady)
	p := contract.AdmissionParams{Action: contract.AdmissionBind, Check: r.Check, Machine: m, Expected: &contract.LineAdmission{MachineGeneration: m.Generation}}
	race := func(base contract.AdmissionParams) contract.AdmissionParams {
		var wg sync.WaitGroup
		wins := make(chan contract.AdmissionParams, 24)
		for i := range 24 {
			wg.Go(func() {
				q := base
				d := pair("phone")
				d.Invitation = "same"
				d.Operation = fmt.Sprint(base.Action, i)
				if q.Action == contract.AdmissionBind {
					d.Device += fmt.Sprint(i)
				} else {
					d.Device = base.Device.Device
				}
				q.Device = &d
				if _, err := c.Admit(q); err == nil {
					wins <- q
				}
			})
		}
		wg.Wait()
		close(wins)
		require.Len(t, wins, 1)
		return <-wins
	}
	first := race(p)
	old := step(t, c, first, contract.AdmissionReady)
	p.Action = contract.AdmissionReplace
	p.Expected = &contract.LineAdmission{MachineGeneration: m.Generation}
	p.Device = first.Device
	p.Expected.DeviceGeneration = old.Generation
	p.Expected.Operation = first.Device.Operation
	// A spent invitation cannot be used even with a correct generation.
	_, err := c.Admit(p)
	require.Error(t, err)
	replacement := *first.Device
	replacement.Operation = "replacement"
	replacement.Invitation = "second"
	p.Device = &replacement
	newResult := step(t, c, p, contract.AdmissionReady)
	require.NotEqual(t, old.Generation, newResult.Generation)
	p.Action = contract.AdmissionRevoke
	replacement.Operation = "stale"
	_, err = c.Admit(p)
	require.Error(t, err)
	p.Expected.DeviceGeneration = newResult.Generation
	p.Expected.Operation = "replacement"
	revoke := race(p)
	step(t, c, revoke, contract.AdmissionReady)
	step(t, c, first, contract.AdmissionReady)
	list, err := people.New(db).Index(t.Context(), m.Computer, m.Generation)
	require.NoError(t, err)
	require.Empty(t, list)
}

func pair(id string) contract.DeviceBinding {
	return contract.DeviceBinding{Device: id, Person: contract.PersonOwner, PublicKey: bytes.Repeat([]byte{1}, 32), TokenHash: strings.Repeat("a", 64), TicketHash: strings.Repeat("b", 64)}
}

func TestInterruptedSetupMissingRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	db, c := openAdmission(t, path)
	local := c.Get()
	first := begin(t, c, contract.AdmissionNew)
	require.NoError(t, db.Close())
	db, c = openAdmission(t, path)
	resumed := begin(t, c, contract.AdmissionResume)
	require.Equal(t, first.Computer, resumed.Computer)
	p := answer(resumed, hostRecord(resumed))
	p.Result = "missing"
	fresh := step(t, c, p, contract.AdmissionNew)
	require.NotEqual(t, first.Computer, fresh.Computer)
	require.NotEqual(t, first.Generation, fresh.Generation)
	require.Equal(t, local, c.Get())
	m := hostRecord(fresh)
	r := step(t, c, answer(fresh, m), contract.AdmissionVerify)
	step(t, c, answer(r, m), contract.AdmissionReady)
	checkRetired(t, db, local.ID)
}

func TestIssueReceiptFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	db, c := openAdmission(t, path)
	r := begin(t, c, contract.AdmissionNew)
	m := hostRecord(r)
	r = step(t, c, answer(r, m), contract.AdmissionVerify)
	r = step(t, c, answer(r, m), contract.AdmissionReady)
	d := pair("phone")
	d.Invitation, d.Operation = "inv", "issue"
	p := contract.AdmissionParams{Action: contract.AdmissionBind, Machine: m, Check: r.Check, Device: &d, Expected: &contract.LineAdmission{MachineGeneration: m.Generation}}
	allow := failWrite(t, db, "operation.issue")
	_, err := c.Admit(p)
	require.Error(t, err)
	allow()
	original := step(t, c, p, contract.AdmissionReady)
	require.NoError(t, db.Close())
	db, c = openAdmission(t, path)
	r = begin(t, c, contract.AdmissionVerify)
	_, err = c.Admit(p)
	require.Error(t, err)
	r = begin(t, c, contract.AdmissionVerify)
	r = step(t, c, answer(r, m), contract.AdmissionReady)
	p.Check = r.Check
	require.Equal(t, original, step(t, c, p, contract.AdmissionReady))
	p.Action = contract.AdmissionRevoke
	p.Expected.DeviceGeneration = original.Generation
	p.Expected.Operation = d.Operation
	d.Operation = "revoke"
	allow = failWrite(t, db, "operation.revoke")
	_, err = c.Admit(p)
	require.Error(t, err)
	allow()
	require.NoError(t, db.Update(t.Context(), func(tx *kv.Tx) error { _, err := people.Active(tx, m.Computer, d.Device, p.Expected); return err }))
	step(t, c, p, contract.AdmissionReady)
	require.Error(t, db.Update(t.Context(), func(tx *kv.Tx) error { _, err := people.Active(tx, m.Computer, d.Device, p.Expected); return err }))
}

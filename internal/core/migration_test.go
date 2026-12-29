package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/kv"
	"clubmate/internal/people"
	"clubmate/pkg/contract"
)

func TestRemoteBaseImport(t *testing.T) {
	for _, s := range []MigrationSnapshot{{}, {CoreID: "a", RemoteID: "b"}, {CoreID: "a", RemoteID: "a", PriorState: true}} {
		require.ErrorIs(t, s.CanImport(), ErrAdmissionPending)
	}
}

func TestRemoteBaseNoImplicitImport(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "plugins.db")
	store, err := kv.Open(path)
	require.NoError(t, err)
	raw := []byte(`{"id":"legacy","name":"Earlier"}`)
	require.NoError(t, store.Set(ctx, "remote", computerKey, raw))
	c, err := OpenComputer(ctx, store)
	require.NoError(t, err)
	id := c.Get().ID
	require.NotEmpty(t, id)
	require.NotEqual(t, "legacy", id)
	require.NoError(t, store.Close())
	store, err = kv.Open(path)
	require.NoError(t, err)
	defer store.Close()
	c, err = OpenComputer(ctx, store)
	require.NoError(t, err)
	require.Equal(t, id, c.Get().ID)
	_, found, err := store.Get(ctx, computerNamespace, computerKey)
	require.NoError(t, err)
	require.False(t, found)
	got, found, err := store.Get(ctx, "remote", computerKey)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, raw, []byte(got))
}

func legacyDB(t *testing.T, path string, enabled bool) {
	db, err := kv.Open(path)
	require.NoError(t, err)
	set := func(ns, key string, value any) {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		require.NoError(t, db.Set(t.Context(), ns, key, raw))
	}
	for _, ns := range []string{"remote", "core"} {
		set(ns, "computer", contract.Computer{ID: "A", Name: "Mac"})
	}
	set("remote", "enabled", enabled)
	set("remote", "push", "private")
	set("workspaces", "keep", true)
	d := pair("phone")
	row := func(id string) map[string]string {
		return map[string]string{"id": id, "tokenHash": d.TokenHash, "ticketHash": d.TicketHash, "name": "old phone", "pushToken": "push"}
	}
	set("remote", "devices", []any{row("phone"), row("gone"), row("other")})
	set("remote", "device/phone", row("phone"))
	set("remote", "device/gone", row("gone"))
	set("remote", "forget/gone", true)
	for _, id := range []string{"phone", "gone", "alone"} {
		set("core", "device."+id, people.Device{ID: id, Person: d.Person, PublicKey: d.PublicKey})
	}
	require.NoError(t, db.Close())
}

func TestMigrationCopies(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, copyFirst := range []bool{false, true} {
			dir := t.TempDir()
			original, copyPath := filepath.Join(dir, "a.db"), filepath.Join(dir, "b.db")
			legacyDB(t, original, enabled)
			clone := func() {
				data, err := os.ReadFile(original)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(copyPath, data, 0600))
			}
			clone()
			start := func(path string) {
				db, c := openAdmission(t, path)
				local := c.Get()
				require.NotEqual(t, "A", local.ID)
				r := begin(t, c, contract.AdmissionWitness)
				require.Equal(t, "A", r.Computer)
				m := hostRecord(r)
				witness := pair("phone")
				p := answer(r, m)
				p.Device = &witness
				if path == copyPath {
					p.Machine.Fingerprint = "B"
					p.Machine.PublicKey = bytes.Repeat([]byte{9}, 32)
					// B has a different primary key. No historical phone channel.
					p.Device = nil
					_, err := c.Admit(p)
					require.Error(t, err)
					require.Equal(t, local, c.Get())
					require.NoError(t, db.Close())
					return
				}
				witness.PublicKey = bytes.Repeat([]byte{2}, 32)
				_, err := c.Admit(p)
				require.Error(t, err)
				witness = pair("phone")
				witness.TicketHash = ""
				p.Check = begin(t, c, contract.AdmissionWitness).Check
				r = step(t, c, p, contract.AdmissionVerify)
				r = step(t, c, answer(r, m), contract.AdmissionReady)
				checkRetired(t, db, local.ID)
				require.Equal(t, "A", c.Get().ID)
				raw, ok, err := db.Get(t.Context(), "remote", "enabled.v3")
				require.NoError(t, err)
				require.True(t, ok)
				require.Equal(t, fmt.Sprint(enabled), string(raw))
				list, err := people.New(db).Index(t.Context(), "A", m.Generation)
				require.NoError(t, err)
				require.Len(t, list, 2)
				for _, d := range list {
					require.Contains(t, []string{"other", "phone"}, d.Device)
					require.Equal(t, d.Device == "other", d.Legacy)
					if d.Legacy {
						racePins(t, db, d, m)
					}
				}
				require.Error(t, db.Update(t.Context(), func(tx *kv.Tx) error { return people.Import(tx, "A", &witness) }))
				require.NoError(t, db.Close())
			}
			if copyFirst {
				start(copyPath)
			}
			start(original)
			if !copyFirst {
				start(copyPath)
			}
			clone()
			db, b := openAdmission(t, copyPath)
			pending := b.Get()
			r := begin(t, b, contract.AdmissionVerify)
			m := hostRecord(r)
			m.Fingerprint = "B"
			_, err := b.Admit(answer(r, m))
			require.Error(t, err)
			require.NoError(t, db.Close())
			db, b = openAdmission(t, copyPath)
			require.Equal(t, pending, b.Get())
			require.NoError(t, db.Set(t.Context(), "remote", "pushRelayMode", []byte(`"off"`)))
			r = begin(t, b, contract.AdmissionVerify)
			r = step(t, b, contract.AdmissionParams{Action: contract.AdmissionReset, Check: r.Check}, contract.AdmissionNew)
			require.NotEqual(t, "A", r.Computer)
			require.NotEqual(t, pending.ID, r.Computer)
			m = hostRecord(r)
			m.Fingerprint = "B"
			r = step(t, b, answer(r, m), contract.AdmissionVerify)
			step(t, b, answer(r, m), contract.AdmissionReady)
			checkRetired(t, db, pending.ID)
			list, err := people.New(db).Index(t.Context(), m.Computer, m.Generation)
			require.NoError(t, err)
			require.Empty(t, list)
			keys, err := db.List(t.Context(), "remote", "")
			require.NoError(t, err)
			require.Equal(t, []string{"computer", "pushRelayMode"}, keys)
			_, ok, err := db.Get(t.Context(), "workspaces", "keep")
			require.NoError(t, err)
			require.True(t, ok)
		}
	}
}

func racePins(t *testing.T, db *kv.Store, d contract.DeviceBinding, m contract.MachineBinding) {
	p := contract.DevicePinParams{DeviceKey: contract.DeviceKey{Device: d.Device, Admission: &contract.LineAdmission{Operation: d.Operation, DeviceGeneration: d.Generation, MachineGeneration: m.Generation}, PublicKey: pair("test").PublicKey}, Computer: m.Computer, Mode: contract.PinCheck, TokenHash: d.TokenHash}
	result, err := people.New(db).Pin(t.Context(), p)
	require.NoError(t, err)
	require.True(t, result.ProofRequired)
	p.Mode = contract.PinLegacyProof
	for _, ticket := range []string{"", strings.Repeat("c", 64)} {
		p.TicketHash = ticket
		_, err = people.New(db).Pin(t.Context(), p)
		require.Error(t, err)
	}
	p.TicketHash = d.TicketHash
	wins := make(chan contract.DevicePinParams, 24)
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			q := p
			q.PublicKey = bytes.Repeat([]byte{byte(i + 1)}, 32)
			if _, err := people.New(db).Pin(t.Context(), q); err == nil {
				wins <- q
			}
		})
	}
	wg.Wait()
	require.Len(t, wins, 1)
	winner := <-wins
	winner.Mode, winner.TicketHash = contract.PinCheck, ""
	_, err = people.New(db).Pin(t.Context(), winner)
	require.NoError(t, err)
	winner.TokenHash = ""
	_, err = people.New(db).Pin(t.Context(), winner)
	require.Error(t, err)
}

func failWrite(t *testing.T, db *kv.Store, key string) func() {
	t.Helper()
	_, err := db.DB().Exec(fmt.Sprintf("CREATE TRIGGER fail_write BEFORE INSERT ON kv WHEN NEW.key='%s' BEGIN SELECT RAISE(ABORT,'write interrupted'); END", key))
	require.NoError(t, err)
	return func() { _, err := db.DB().Exec("DROP TRIGGER fail_write"); require.NoError(t, err) }
}

func TestMigrationAtomicFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	legacyDB(t, path, true)
	db, err := kv.Open(path)
	require.NoError(t, err)
	allow := failWrite(t, db, pendingComputerKey)
	c, err := OpenComputer(t.Context(), db)
	require.Error(t, err)
	require.Nil(t, c)
	allow()
	_, ok, err := db.Get(t.Context(), "remote", "device/phone")
	require.NoError(t, err)
	require.True(t, ok)
	c, err = OpenComputer(t.Context(), db)
	require.NoError(t, err)
	local := c.Get()
	for _, key := range []string{"device.phone", "imported", bindingKey, intentKey} {
		r := begin(t, c, contract.AdmissionWitness)
		p := answer(r, hostRecord(r))
		d := pair("phone")
		p.Device = &d
		allow = failWrite(t, db, key)
		_, err = c.Admit(p)
		require.Error(t, err)
		allow()
		require.Equal(t, local, c.Get())
		keys, err := db.List(t.Context(), "@people", "")
		require.NoError(t, err)
		require.Empty(t, keys)
		require.NoError(t, db.Close())
		db, c = openAdmission(t, path)
		require.Equal(t, local, c.Get())
	}
	r := begin(t, c, contract.AdmissionWitness)
	p := answer(r, hostRecord(r))
	d := pair("phone")
	p.Device = &d
	r = step(t, c, p, contract.AdmissionVerify)
	raw, ok, err := db.Get(t.Context(), "remote", "display/phone")
	require.NoError(t, err)
	require.True(t, ok)
	require.Contains(t, string(raw), "old phone")
	require.Contains(t, string(raw), "pushToken")
	require.NotContains(t, string(raw), "tokenHash")
	require.NotContains(t, string(raw), "ticketHash")
	allow = failWrite(t, db, retiredKey)
	_, err = c.Admit(answer(r, p.Machine))
	require.Error(t, err)
	allow()
	require.NoError(t, db.Close())
	db, c = openAdmission(t, path)
	require.Equal(t, local, c.Get())
	r = begin(t, c, contract.AdmissionVerify)
	allow = failWrite(t, db, computerKey)
	_, err = c.Admit(contract.AdmissionParams{Action: contract.AdmissionReset, Check: r.Check})
	require.Error(t, err)
	allow()
	require.Equal(t, local, c.Get())
	r = begin(t, c, contract.AdmissionVerify)
	step(t, c, answer(r, p.Machine), contract.AdmissionReady)
	checkRetired(t, db, local.ID)
}

func TestPreflightDamage(t *testing.T) {
	for _, row := range [][3]string{
		{"core", "computer", `{"id":"other"}`},
		{"core", bindingKey, `{}`},
		{"core", pendingComputerKey, `[]`},
		{"@people", "imported", `false`},
		{"core", intentKey, `[]`},
	} {
		path := filepath.Join(t.TempDir(), "plugins.db")
		legacyDB(t, path, false)
		db, err := kv.Open(path)
		require.NoError(t, err)
		require.NoError(t, db.Set(t.Context(), row[0], row[1], []byte(row[2])))
		c, err := OpenComputer(t.Context(), db)
		require.NoError(t, err)
		require.NotEmpty(t, c.Get().ID)
		require.NotEqual(t, "A", c.Get().ID)
		r := begin(t, c, contract.AdmissionDenied)
		step(t, c, contract.AdmissionParams{Action: contract.AdmissionReset, Check: r.Check}, contract.AdmissionNew)
		require.NoError(t, db.Close())
	}
}

func TestLegacyProofAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	legacyDB(t, path, true)
	db, c := openAdmission(t, path)
	pending := c.Get()
	for _, id := range []string{"gone", "alone", "other"} {
		r := begin(t, c, contract.AdmissionWitness)
		d := pair(id)
		if id == "other" {
			d.TicketHash = strings.Repeat("c", 64)
		}
		p := answer(r, hostRecord(r))
		p.Device = &d
		_, err := c.Admit(p)
		require.Error(t, err)
		require.Equal(t, pending, c.Get())
	}
	r := begin(t, c, contract.AdmissionWitness)
	d := pair("other")
	p := answer(r, hostRecord(r))
	p.Device = &d
	r = step(t, c, p, contract.AdmissionVerify)
	step(t, c, answer(r, p.Machine), contract.AdmissionReady)
	list, err := people.New(db).Index(t.Context(), "A", r.Generation)
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, item := range list {
		require.False(t, item.Legacy)
		require.Equal(t, d.PublicKey, item.PublicKey)
	}
	// Main has written old-format data again. Do not mix the histories.
	require.NoError(t, db.Set(t.Context(), "remote", "forget/phone", []byte("true")))
	require.NoError(t, db.Close())
	db, c = openAdmission(t, path)
	begin(t, c, contract.AdmissionDenied)
	require.NoError(t, db.Close())
	_, c = openAdmission(t, path)
	begin(t, c, contract.AdmissionDenied)
}

func TestOrphanedStateNeverBecomesFresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	db, err := kv.Open(path)
	require.NoError(t, err)
	require.NoError(t, db.Set(t.Context(), "remote", "device/phone", []byte(`{"id":"phone"}`)))
	c, err := OpenComputer(t.Context(), db)
	require.NoError(t, err)
	begin(t, c, contract.AdmissionDenied)
	require.NoError(t, db.Close())

	path = filepath.Join(t.TempDir(), "plugins.db")
	legacyDB(t, path, false)
	db, c = openAdmission(t, path)
	require.NoError(t, db.Set(t.Context(), "@people", "device.stale", []byte(`{}`)))
	r := begin(t, c, contract.AdmissionWitness)
	p := answer(r, hostRecord(r))
	d := pair("phone")
	p.Device = &d
	_, err = c.Admit(p)
	require.ErrorIs(t, err, people.ErrBinding)
	_, found, err := db.Get(t.Context(), "core", bindingKey)
	require.NoError(t, err)
	require.False(t, found)
}

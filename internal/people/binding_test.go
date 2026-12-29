package people

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

func TestOneReplacementAcrossStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	var stores []*kv.Store
	for range 2 {
		s, err := kv.Open(path)
		require.NoError(t, err)
		defer s.Close()
		stores = append(stores, s)
	}
	m := contract.MachineBinding{Computer: "computer", Generation: "machine", Fingerprint: "host", PublicKey: bytes.Repeat([]byte{7}, 32)}
	d := contract.DeviceBinding{Device: "phone", Person: contract.PersonOwner, TokenHash: strings.Repeat("a", 64), TicketHash: strings.Repeat("b", 64), PublicKey: bytes.Repeat([]byte{1}, 32), Operation: "issue", Invitation: "initial"}
	line := contract.LineAdmission{MachineGeneration: m.Generation}
	ctx := t.Context()
	require.NoError(t, stores[0].Update(ctx, func(tx *kv.Tx) error {
		if err := tx.Put(namespace, machine, m); err != nil {
			return err
		}
		if err := Import(tx, m.Computer, nil); err != nil {
			return err
		}
		g, err := Change(tx, contract.AdmissionParams{Action: contract.AdmissionBind, Machine: m, Device: &d, Expected: &line})
		line.DeviceGeneration, line.Operation = g, d.Operation
		return err
	}))
	var wg sync.WaitGroup
	wins := make(chan string, 24)
	for i := range 24 {
		wg.Go(func() {
			next := d
			next.Operation = fmt.Sprint("replace", i)
			next.Invitation = fmt.Sprint("invitation", i)
			next.PublicKey = bytes.Repeat([]byte{byte(i + 2)}, 32)
			var g string
			err := stores[i%2].Update(ctx, func(tx *kv.Tx) error {
				var err error
				g, err = Change(tx, contract.AdmissionParams{Action: contract.AdmissionReplace, Machine: m, Device: &next, Expected: &line})
				return err
			})
			if err == nil {
				wins <- g
			} else if !errors.Is(err, ErrBinding) {
				t.Errorf("replacement failed: %v", err)
			}
		})
	}
	wg.Wait()
	require.Len(t, wins, 1)
	index, err := New(stores[0]).Index(ctx, m.Computer, m.Generation)
	require.NoError(t, err)
	require.Len(t, index, 1)
	require.Equal(t, <-wins, index[0].Generation)
	require.ErrorIs(t, New(stores[1]).Remove(ctx, d.Device), ErrBinding)
	_, err = New(stores[1]).Pin(ctx, contract.DevicePinParams{DeviceKey: contract.DeviceKey{Device: d.Device, Admission: &line, PublicKey: d.PublicKey}, Computer: m.Computer, TokenHash: d.TokenHash, Mode: contract.PinCheck})
	require.ErrorIs(t, err, ErrBinding)
}

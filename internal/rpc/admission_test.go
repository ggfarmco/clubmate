package rpc_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/people"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

func TestRemoteBasePrivatePipe(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	for _, id := range []string{"", "remote", "agents"} {
		pipe := connectAs(t, h.Srv, rpc.Caller{PluginID: id, PID: 1})
		require.Error(t, pipe.Call(t.Context(), contract.MethodComputer, contract.ComputerParams{Name: "renamed"}, nil))
		for _, method := range []string{contract.MethodAdmission, contract.MethodGrant, contract.MethodDevicePin, contract.MethodDeviceDrop} {
			require.Error(t, pipe.Call(t.Context(), method, map[string]any{"device": "phone", "action": "verify", "result": "ready"}, nil), id, method)
		}
	}
	var answer contract.AdmissionResult
	require.Error(t, h.AdmittedRemoteCall(t, contract.MethodAdmission, contract.AdmissionParams{Action: contract.AdmissionVerify}, &answer))
	require.Empty(t, answer.Check)
}

func TestRemoteBaseConditionalPinDenied(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	store := people.New(h.KV)
	before := people.Device{ID: "phone", Person: store.Owner()}
	require.NoError(t, store.SetDevice(t.Context(), before))
	const wire = `{"device":"phone","publicKey":"AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=","computer":"A","mode":"legacyProof","tokenHash":"hash1","ticketHash":"hash2","admission":{"machineGeneration":"m","deviceGeneration":"d","operation":"o"}}`
	var p contract.DevicePinParams
	require.NoError(t, json.Unmarshal([]byte(wire), &p))
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	require.JSONEq(t, wire, string(raw))
	legacy := contract.DeviceKey{Device: p.Device, PublicKey: p.PublicKey}
	for _, request := range []any{legacy, p, legacy} {
		var out contract.DevicePinResult
		require.Error(t, h.AdmittedRemoteCall(t, contract.MethodDevicePin, request, &out))
		require.Zero(t, out)
		after, found, err := store.Device(t.Context(), before.ID)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, before, after)
	}
}

func TestMissingDeviceCannotGetTicket(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	var out contract.GrantResult
	host := testutil.AdmitHost(t, h)
	b := host.Bind(t, "known", nil)
	require.Error(t, host.Pipe.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Device: "missing", Admission: b}), &out))
	require.Empty(t, out.Ticket)
}

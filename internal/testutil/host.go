package testutil

import (
	"bytes"
	"context"
	"crypto/rand"
	"net"
	"os"
	"strings"
	"testing"

	"clubmate/internal/rpc"
	"clubmate/pkg/contract"
	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/require"
)

// RemoteHost is a test remote on the real admission and ticket handlers.
type RemoteHost struct {
	Pipe    *jsonrpc2.Conn
	Machine contract.MachineBinding
	Check   string
}

func AdmitHost(t *testing.T, h *PluginHarness) RemoteHost {
	t.Helper()
	coreSide, peerSide := net.Pipe()
	ctx := rpc.WithRemoteInstance(t.Context(), AdmittedRemote{})
	srv := h.Srv.ServeConn(ctx, jsonrpc2.NewPlainObjectStream(coreSide), rpc.Caller{PluginID: "remote", PID: os.Getpid()})
	pipe := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(peerSide), jsonrpc2.HandlerWithError(func(context.Context, *jsonrpc2.Conn, *jsonrpc2.Request) (any, error) { return nil, nil }))
	t.Cleanup(func() { pipe.Close(); srv.Close() })
	host := RemoteHost{Pipe: pipe}
	first := host.Step(t, contract.AdmissionParams{Action: contract.AdmissionBegin})
	host.Machine = contract.MachineBinding{Computer: first.Computer, Generation: first.Generation, Fingerprint: "A", PublicKey: bytes.Repeat([]byte{7}, 32)}
	if first.State != contract.AdmissionVerify {
		first = host.Step(t, contract.AdmissionParams{Action: contract.AdmissionBind, Check: first.Check, Machine: host.Machine, Result: contract.AdmissionReady})
	}
	ready := host.Step(t, contract.AdmissionParams{Action: contract.AdmissionVerify, Check: first.Check, Machine: host.Machine, Result: contract.AdmissionReady})
	require.Equal(t, contract.AdmissionReady, ready.State)
	host.Check = ready.Check
	return host
}

func (h RemoteHost) Step(t *testing.T, p contract.AdmissionParams) contract.AdmissionResult {
	t.Helper()
	var r contract.AdmissionResult
	require.NoError(t, h.Pipe.Call(t.Context(), contract.MethodAdmission, p, &r))
	return r
}

func (h RemoteHost) Bind(t *testing.T, id string, old *contract.LineAdmission) *contract.LineAdmission {
	t.Helper()
	action := contract.AdmissionReplace
	if old == nil {
		action = contract.AdmissionBind
		old = &contract.LineAdmission{MachineGeneration: h.Machine.Generation}
	}
	d := contract.DeviceBinding{Device: id, Person: contract.PersonOwner, PublicKey: bytes.Repeat([]byte{1}, 32), TokenHash: strings.Repeat("a", 64), TicketHash: strings.Repeat("b", 64), Operation: rand.Text(), Invitation: rand.Text()}
	r := h.Step(t, contract.AdmissionParams{Action: action, Check: h.Check, Machine: h.Machine, Expected: old, Device: &d})
	return &contract.LineAdmission{MachineGeneration: h.Machine.Generation, DeviceGeneration: r.Generation, Operation: d.Operation}
}

func (h RemoteHost) Ticket(t *testing.T, id string, b *contract.LineAdmission) string {
	t.Helper()
	var out contract.GrantResult
	require.NoError(t, h.Pipe.Call(t.Context(), contract.MethodGrant, Grant(contract.GrantParams{Device: id, Admission: b}), &out))
	return out.Ticket
}

func Grant(p contract.GrantParams) any {
	return struct {
		contract.GrantParams
		PublicKey []byte `json:"publicKey"`
	}{p, bytes.Repeat([]byte{1}, 32)}
}

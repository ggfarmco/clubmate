package rpc_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"github.com/stretchr/testify/require"
)

func dialRemote(t *testing.T, h *testutil.PluginHarness, ticket string, caps ...string) *approver {
	t.Helper()
	c, err := net.Dial("unix", h.Dirs.CoreSocket())
	require.NoError(t, err)
	a := answerOn(t, c)
	var res contract.SignInResult
	require.NoError(t, a.conn.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol, Caps: caps}, Ticket: ticket}, &res))
	require.NotNil(t, res.Admission)
	require.False(t, res.Subject.Local)
	return a
}

func TestRemoteOwnerApproval(t *testing.T) {
	for _, id := range []string{"phone", "ipad", "mac"} {
		t.Run(id, func(t *testing.T) {
			h, w := startAlpha(t, `{"id":"alpha.say","title":"Delete","agent":true,"destructive":true}`)
			cli := h.Client(t)
			h.Child = func(int) bool { return true }
			host := testutil.AdmitHost(t, h)
			b := host.Bind(t, id, nil)
			run := func() <-chan error {
				done := make(chan error, 1)
				go func() {
					done <- cli.Call(t.Context(), "command.run", map[string]any{"id": "alpha.say", "workspaceId": w.ID, "agent": true}, nil)
				}()
				return done
			}
			ask := func(a *approver) <-chan error {
				done := run()
				select {
				case p := <-a.asked:
					require.Equal(t, "alpha.say", p.Command)
				case err := <-done:
					t.Fatalf("no question: %v", err)
				case <-time.After(testutil.Timeout(4 * time.Second)):
					t.Fatal("no question")
				}
				return done
			}
			plain := dialRemote(t, h, host.Ticket(t, id, b))
			require.ErrorContains(t, <-run(), "no app")
			require.Error(t, plain.conn.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol, Caps: []string{contract.CapUIConfirm}}}, nil))
			a := dialRemote(t, h, host.Ticket(t, id, b), contract.CapUIConfirm, "browser.call")
			for _, m := range []string{"client.register", "ui.blob.find", "report.submit", "report.send"} {
				require.Error(t, a.conn.Call(t.Context(), m, map[string]any{"handles": []string{"browser.call"}}, nil))
			}
			require.ErrorContains(t, cli.Call(t.Context(), "browser.dispatch", map[string]string{"action": "open"}, nil), "not running")
			require.ErrorContains(t, a.conn.Call(t.Context(), "ui.blob", contract.BlobParams{}, nil), "subscription")
			done := ask(a)
			require.ErrorContains(t, <-run(), "busy")
			second := host.Bind(t, "other", nil)
			other := dialRemote(t, h, host.Ticket(t, "other", second), contract.CapUIConfirm)
			next := ask(other)
			other.reply <- false
			require.ErrorContains(t, <-next, "denied by user")
			a.reply <- true
			require.NoError(t, <-done)
			done = ask(a)
			pending := host.Ticket(t, id, b)
			revoke := contract.AdmissionParams{Action: contract.AdmissionRevoke, Machine: host.Machine, Check: host.Check, Expected: b, Device: &contract.DeviceBinding{Device: id, Operation: rand.Text()}}
			host.Step(t, revoke)
			require.Error(t, <-done)
			a.reply <- true
			require.Error(t, plain.conn.Call(t.Context(), "core.ping", struct{}{}, nil))
			old, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
			require.NoError(t, err)
			defer old.Close()
			require.Error(t, old.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol}, Ticket: pending}, nil))
			fresh := host.Bind(t, id, nil)
			replacement := dialRemote(t, h, host.Ticket(t, id, fresh), contract.CapUIConfirm)
			host.Step(t, revoke)
			require.NoError(t, replacement.conn.Call(t.Context(), "core.ping", struct{}{}, nil))
			done = ask(other)
			other.reply <- true
			require.NoError(t, <-done)
			host.Pipe.Close()
			select {
			case <-replacement.conn.DisconnectNotify():
			case <-time.After(testutil.Timeout(3 * time.Second)):
				t.Fatal("line survived supervisor")
			}
			require.ErrorContains(t, <-run(), "no app")
		})
	}
}

func TestRemoteEpochs(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	h.Child = func(int) bool { return true }
	h.Client(t)
	host := testutil.AdmitHost(t, h)
	b := host.Bind(t, "phone", nil)
	denied := func(p contract.GrantParams) {
		t.Helper()
		var out contract.GrantResult
		require.Error(t, host.Pipe.Call(t.Context(), contract.MethodGrant, testutil.Grant(p), &out))
		require.Empty(t, out.Ticket)
	}
	denied(contract.GrantParams{Device: "missing", Admission: b})
	denied(contract.GrantParams{Device: "phone"})
	denied(contract.GrantParams{Device: "phone", Person: "foreign", Admission: b})
	for _, field := range []string{"machine", "device", "operation"} {
		stale := *b
		switch field {
		case "machine":
			stale.MachineGeneration = "old"
		case "device":
			stale.DeviceGeneration = "old"
		case "operation":
			stale.Operation = "old"
		}
		denied(contract.GrantParams{Device: "phone", Admission: &stale})
	}
	pin := contract.DevicePinParams{DeviceKey: contract.DeviceKey{Device: "phone", Admission: b, PublicKey: bytes.Repeat([]byte{1}, 32)}, Computer: host.Machine.Computer, Mode: contract.PinCheck, TokenHash: strings.Repeat("a", 64)}
	require.NoError(t, host.Pipe.Call(t.Context(), contract.MethodDevicePin, pin, nil))
	pin.PublicKey[0]++
	require.Error(t, host.Pipe.Call(t.Context(), contract.MethodGrant, pin.DeviceKey, nil))
	require.Error(t, host.Pipe.Call(t.Context(), contract.MethodGrant, contract.GrantParams{Device: "phone", Admission: b}, nil))
	require.Error(t, host.Pipe.Call(t.Context(), contract.MethodDevicePin, pin, nil))
	require.Error(t, host.Pipe.Call(t.Context(), contract.MethodDeviceDrop, contract.DeviceParams{Device: "phone"}, nil))
	require.ErrorContains(t, host.Pipe.Call(t.Context(), "report.submit", map[string]any{"deviceId": "phone", "admission": b}, nil), "text is required")
	a := dialRemote(t, h, host.Ticket(t, "phone", b))
	original := host
	host = testutil.AdmitHost(t, h)
	select {
	case <-a.conn.DisconnectNotify():
	case <-time.After(testutil.Timeout(2 * time.Second)):
		t.Fatal("old session")
	}
	require.Error(t, original.Pipe.Call(t.Context(), contract.MethodAdmission, contract.AdmissionParams{Action: contract.AdmissionDisable}, nil))
	require.Error(t, original.Pipe.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Device: "phone", Admission: b}), nil))
	for _, action := range []string{contract.AdmissionDisable, contract.AdmissionBegin} {
		a = dialRemote(t, h, host.Ticket(t, "phone", b))
		ticket := host.Ticket(t, "phone", b)
		out := host.Step(t, contract.AdmissionParams{Action: action})
		if action == contract.AdmissionBegin {
			host.Step(t, contract.AdmissionParams{Action: contract.AdmissionVerify, Check: out.Check, Result: contract.AdmissionRetry})
		}
		require.Error(t, a.conn.Call(t.Context(), "core.ping", struct{}{}, nil))
		denied(contract.GrantParams{Device: "phone", Admission: b})
		require.Error(t, host.Pipe.Call(t.Context(), "report.submit", map[string]any{"deviceId": "phone", "admission": b}, nil))
		host = testutil.AdmitHost(t, h)
		c, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
		require.NoError(t, err)
		require.Error(t, c.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol}, Ticket: ticket}, nil))
		c.Close()
	}
}

func TestRemoteHeldCalls(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	h.Child = func(int) bool { return true }
	h.Client(t)
	host := testutil.AdmitHost(t, h)
	b := host.Bind(t, "phone", nil)
	for cycle := 0; cycle < 2; cycle++ {
		const count = 24
		start := make(chan struct{})
		done := make(chan struct{}, count)
		var callers []*rpc.Client
		for i := 0; i < count; i++ {
			c, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
			require.NoError(t, err)
			callers = append(callers, c)
			binding := b
			p := contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol}, Ticket: host.Ticket(t, "phone", b)}
			if i%3 == 0 {
				require.NoError(t, c.Call(t.Context(), contract.MethodSignIn, p, nil))
			}
			go func() {
				defer func() { done <- struct{}{} }()
				<-start
				if i%3 == 2 {
					var ticket contract.GrantResult
					if host.Pipe.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Device: "phone", Admission: binding}), &ticket) != nil {
						return
					}
					p.Ticket = ticket.Ticket
				}
				if i%3 != 0 && c.Call(t.Context(), contract.MethodSignIn, p, nil) != nil {
					return
				}
				var sub contract.Subscription
				if c.Call(t.Context(), "bus.subscribe", contract.SubscribeParams{Pattern: "notify.posted"}, &sub) == nil {
					_ = c.Call(t.Context(), "client.state", contract.ClientStateParams{Front: true}, nil)
					_ = c.Call(t.Context(), "bus.unsubscribe", sub, nil)
				}
			}()
		}
		close(start)
		old := b
		b = host.Bind(t, "phone", old)
		for range count {
			<-done
		}
		for _, c := range callers {
			require.Error(t, c.Call(t.Context(), "workspace.list", struct{}{}, nil))
			c.Close()
		}
		require.Error(t, host.Pipe.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Device: "phone", Admission: old}), nil))
		newLine := dialRemote(t, h, host.Ticket(t, "phone", b))
		require.NoError(t, newLine.conn.Call(t.Context(), "workspace.list", struct{}{}, nil))
		require.Error(t, host.Pipe.Call(t.Context(), "report.submit", map[string]any{"deviceId": "phone", "admission": old}, nil))
	}
}

func TestGrantRechecksStorageAndRevokeCommit(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	h.Child = func(int) bool { return true }
	h.Client(t)
	host := testutil.AdmitHost(t, h)
	b := host.Bind(t, "phone", nil)
	live := dialRemote(t, h, host.Ticket(t, "phone", b), contract.CapUIConfirm)
	pending := host.Ticket(t, "phone", b)
	db := h.KV.DB()
	revoke := contract.AdmissionParams{Action: contract.AdmissionRevoke, Machine: host.Machine, Check: host.Check, Expected: b, Device: &contract.DeviceBinding{Device: "phone", Operation: "remove"}}
	_, err := db.Exec("CREATE TRIGGER stop_revoke BEFORE INSERT ON kv WHEN NEW.key='operation.remove' BEGIN SELECT RAISE(ABORT,'write interrupted'); END")
	require.NoError(t, err)
	require.Error(t, host.Pipe.Call(t.Context(), contract.MethodAdmission, revoke, nil))
	_, err = db.Exec("DROP TRIGGER stop_revoke")
	require.NoError(t, err)
	require.NoError(t, live.conn.Call(t.Context(), "workspace.list", struct{}{}, nil))
	// Simulate a changed pin with the same id and generations between grant and take.
	var saved string
	require.NoError(t, db.QueryRow("SELECT value FROM kv WHERE plugin='@people' AND key='device.phone'").Scan(&saved))
	var d contract.DeviceBinding
	require.NoError(t, json.Unmarshal([]byte(saved), &d))
	d.PublicKey[0]++
	changed, err := json.Marshal(d)
	require.NoError(t, err)
	update := func(value string) {
		_, err := db.Exec("UPDATE kv SET value=? WHERE plugin='@people' AND key='device.phone'", value)
		require.NoError(t, err)
	}
	update(string(changed))
	c, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
	require.NoError(t, err)
	defer c.Close()
	p := contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol}, Ticket: pending}
	require.Error(t, c.Call(t.Context(), contract.MethodSignIn, p, nil))
	update(saved)
	require.Error(t, c.Call(t.Context(), contract.MethodSignIn, p, nil))
	host.Step(t, revoke)
	require.Error(t, live.conn.Call(t.Context(), "workspace.list", struct{}{}, nil))
}

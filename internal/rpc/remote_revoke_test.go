package rpc_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

func delayedCommandHost(t *testing.T) (*testutil.PluginHarness, string) {
	t.Helper()
	h := testutil.NewHarness(t)
	w := h.CreateWorkspace(t, "demo")
	manifest := manifestJSON("alpha", `{"commands":[{"id":"alpha.change","title":"Change","agent":true,"destructive":true,"right":"work.see"}]}`)
	h.Start(t, testutil.EchoPluginDirAs(t, strings.Replace(manifest, "{", `{"echoDelays":{"alpha.change":250},"echoResults":{"alpha.change":{"ok":true}},`, 1)))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 4*time.Second)
	h.Client(t)
	h.Child = func(int) bool { return true }
	return h, w.ID
}

func TestRevokeDuringPluginRestart(t *testing.T) {
	for _, agent := range []bool{false, true} {
		label := "phone-command"
		if agent {
			label = "owner-approval"
		}
		t.Run(label, func(t *testing.T) {
			h, ws := delayedCommandHost(t)
			cli := h.Client(t)
			host := testutil.AdmitHost(t, h)
			b := host.Bind(t, "phone", nil)
			a := dialRemote(t, h, host.Ticket(t, "phone", b), contract.CapUIConfirm)
			t.Setenv("ECHO_START_DELAY", "1600ms")
			require.NoError(t, h.Sup.Restart("alpha"))
			testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "starting" }, time.Second)
			done := make(chan error, 1)
			arg := map[string]any{"id": "alpha.change", "workspaceId": ws, "agent": agent, "requestId": "req_123"}
			go func() {
				if agent {
					done <- cli.Call(t.Context(), "command.run", arg, nil)
				} else {
					done <- a.conn.Call(t.Context(), "command.run", arg, nil)
				}
			}()
			if agent {
				select {
				case <-a.asked:
					a.reply <- true
				case err := <-done:
					t.Fatalf("no question: %v", err)
				case <-time.After(testutil.Timeout(time.Second)):
					t.Fatal("no question")
				}
			}
			testutil.Eventually(t, func() bool {
				buf := make([]byte, 1<<20)
				n := runtime.Stack(buf, true)
				return strings.Contains(string(buf[:n]), "(*Supervisor).awaitConn(")
			}, time.Second)
			host.Step(t, contract.AdmissionParams{Action: contract.AdmissionRevoke, Machine: host.Machine, Check: host.Check, Expected: b, Device: &contract.DeviceBinding{Device: "phone", Operation: rand.Text()}})
			require.Error(t, a.conn.Call(t.Context(), "core.ping", struct{}{}, nil))
			require.Equal(t, "starting", h.Sup.Statuses()[0].State)
			require.Error(t, <-done)
			testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 4*time.Second)
			// A refusal before send clears the pending receipt. Wait for the
			// detached journal attempt even if the caller already disconnected.
			testutil.Eventually(t, func() bool {
				var n int
				return h.KV.DB().QueryRow("SELECT count(*) FROM requests WHERE id='req_123'").Scan(&n) == nil && n == 0
			}, 3*time.Second)
			events := testutil.WaitEvents(t, h.Bus, "echo.command", func(events []bus.Event) bool { return len(events) == 0 })
			require.Empty(t, events)
			// The next request can use the restarted plugin.
			arg["agent"] = false
			require.NoError(t, cli.Call(t.Context(), "command.run", arg, nil))
			events = testutil.WaitEvents(t, h.Bus, "echo.command", func(events []bus.Event) bool { return len(events) > 0 })
			require.Len(t, events, 1)
		})
	}
}

func TestSentCommandKeepsReceiptAfterDisconnect(t *testing.T) {
	h, ws := delayedCommandHost(t)
	host := testutil.AdmitHost(t, h)
	b := host.Bind(t, "phone", nil)
	dial := func() *approver { return dialRemote(t, h, host.Ticket(t, "phone", b)) }
	a := dial()
	arg := map[string]any{"id": "alpha.change", "workspaceId": ws, "requestId": "sent"}
	done := make(chan error, 1)
	go func() { done <- a.conn.Call(t.Context(), "command.run", arg, nil) }()
	testutil.WaitEvents(t, h.Bus, "echo.command", func(events []bus.Event) bool { return len(events) > 0 })
	require.NoError(t, a.conn.Close())
	require.Error(t, <-done)
	var got struct{ OK bool }
	require.NoError(t, dial().conn.Call(t.Context(), "command.run", arg, &got))
	require.True(t, got.OK)
	events := testutil.WaitEvents(t, h.Bus, "echo.command", func(events []bus.Event) bool { return len(events) > 0 })
	require.Len(t, events, 1)
}

func TestUploadsFollowBinding(t *testing.T) {
	h, ws := liveHarness(t)
	here := h.Client(t)
	h.Child = func(int) bool { return true }
	host := testutil.AdmitHost(t, h)
	// The app of this computer connects before admission gives the computer its id.
	var kept contract.BlobPutResult
	note := []byte("note of this computer")
	require.NoError(t, here.Call(t.Context(), "ui.blob.put", contract.BlobPutParams{ID: fmt.Sprintf("%x", sha256.Sum256(note)), Size: int64(len(note)), Data: note}, &kept))
	require.NoError(t, h.PluginCallResult(t, "live", "ui.blob.find", contract.BlobFindParams{Person: contract.PersonOwner, Device: host.Machine.Computer, Ref: kept.Ref}, &contract.BlobFound{}))
	b := host.Bind(t, "phone", nil)
	a := dialRemote(t, h, host.Ticket(t, "phone", b))
	data := []byte("private attachment")
	upload := func(c *approver, body []byte, start, end int) contract.BlobPutResult {
		t.Helper()
		var result contract.BlobPutResult
		require.NoError(t, c.conn.Call(t.Context(), "ui.blob.put", contract.BlobPutParams{ID: fmt.Sprintf("%x", sha256.Sum256(body)), Size: int64(len(body)), Offset: int64(start), Data: body[start:end]}, &result))
		return result
	}
	require.EqualValues(t, 3, upload(a, data, 0, 3).Next)
	require.NoError(t, a.conn.Close())
	a = dialRemote(t, h, host.Ticket(t, "phone", b))
	put := upload(a, data, 3, len(data))
	require.NotEmpty(t, put.Ref)
	find := func() (string, error) {
		var found contract.BlobFound
		err := h.PluginCallResult(t, "live", "ui.blob.find", contract.BlobFindParams{Person: contract.PersonOwner, Device: "phone", Ref: put.Ref}, &found)
		return found.Path, err
	}
	before, err := find()
	require.NoError(t, err)
	require.FileExists(t, before)
	partial := []byte("still in progress")
	require.EqualValues(t, 4, upload(a, partial, 0, 4).Next)
	read := func(c *approver) ([]byte, error) {
		var opened contract.ScreenOpened
		require.NoError(t, c.conn.Call(t.Context(), "ui.open", contract.ScreenOpen{Workspace: ws, Route: chatRoute, Env: testutil.PhoneEnv}, &opened))
		var got contract.BlobResult
		err := c.conn.Call(t.Context(), "ui.blob", contract.BlobParams{Sub: opened.Sub, Ref: put.Ref}, &got)
		return got.Data, err
	}
	own, err := read(a)
	require.NoError(t, err)
	require.Equal(t, data, own)
	other := dialRemote(t, h, host.Ticket(t, "pad", host.Bind(t, "pad", nil)))
	_, err = read(other)
	require.Error(t, err)
	d := contract.DeviceBinding{Device: "phone", Person: contract.PersonOwner, PublicKey: bytes.Repeat([]byte{9}, 32), TokenHash: strings.Repeat("c", 64), TicketHash: strings.Repeat("d", 64), Operation: rand.Text(), Invitation: rand.Text()}
	r := host.Step(t, contract.AdmissionParams{Action: contract.AdmissionReplace, Machine: host.Machine, Check: host.Check, Expected: b, Device: &d})
	c := &contract.LineAdmission{MachineGeneration: host.Machine.Generation, DeviceGeneration: r.Generation, Operation: d.Operation}
	var tkt contract.GrantResult
	require.Error(t, a.conn.Call(t.Context(), "core.ping", struct{}{}, nil))
	require.NoError(t, host.Pipe.Call(t.Context(), contract.MethodGrant, contract.DeviceKey{Device: d.Device, Admission: c, PublicKey: d.PublicKey}, &tkt))
	require.NotEqual(t, b.DeviceGeneration, c.DeviceGeneration)
	fresh := dialRemote(t, h, tkt.Ticket)
	got, err := read(fresh)
	require.Error(t, err)
	require.Empty(t, got)
	_, err = find()
	require.Error(t, err)
	require.Zero(t, upload(fresh, partial, 4, len(partial)).Next)
	require.Equal(t, put.Ref, upload(fresh, data, 0, len(data)).Ref)
	after, err := find()
	require.NoError(t, err)
	require.NotEqual(t, before, after)
	got, err = read(fresh)
	require.NoError(t, err)
	require.Equal(t, data, got)
}

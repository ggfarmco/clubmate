package rpc_test

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

func TestWhoIsOnTheLine(t *testing.T) {
	h := testutil.NewHarness(t)
	ws, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	manifest := manifestJSON("alpha", `{"commands":[{"id":"alpha.see","title":"See","agent":true,"right":"work.see"},{"id":"alpha.here","title":"Here","agent":true,"right":"owner","needs":["local"]},{"id":"alpha.bare","title":"Bare","agent":true}]}`)
	h.Start(t, testutil.EchoPluginDirAs(t, strings.Replace(manifest, "{", `{"echoAll":true,`, 1)))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
	var app, child atomic.Bool
	h.IsApp, h.Child = func(int) bool { return app.Load() }, func(int) bool { return child.Load() }
	h.Client(t)
	host := testutil.AdmitHost(t, h)
	remote := host.Pipe
	binding := host.Bind(t, "phone", nil)
	var computer contract.Computer
	require.NoError(t, remote.Call(t.Context(), contract.MethodComputer, contract.ComputerParams{}, &computer))

	ticket := func() string {
		var out contract.GrantResult
		require.NoError(t, remote.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Admission: binding, Device: "phone"}), &out))
		return out.Ticket
	}
	updated, foreign := "Clubmate was updated. Quit it and open it again.", "a socket needs a ticket"
	for _, tc := range []struct {
		name            string
		isApp, isChild  bool
		isAgent         bool
		ticket          bool
		kind            string
		local           bool
		device          string
		unsigned        string
		see, here, bare string
	}{
		{name: "the app", isApp: true, kind: contract.KindApp, local: true, device: computer.ID, unsigned: updated},
		{name: "cm of the user, of cron, or detached", kind: contract.KindCLI, local: true, device: computer.ID},
		{name: "a phone", isChild: true, ticket: true, kind: contract.KindApp, device: "phone", unsigned: foreign, here: "works only on " + computer.Name, bare: "not open to another device"},
		{name: "a plugin", isChild: true, kind: contract.KindPlugin, device: computer.ID, unsigned: foreign, see: foreign, here: foreign, bare: foreign},
		{name: "under an agent", isAgent: true, kind: contract.KindAgent, device: computer.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app.Store(tc.isApp)
			child.Store(tc.isChild)
			if tc.isAgent {
				agents := connectAs(t, h.Srv, rpc.Caller{PluginID: "agents", PID: os.Getppid()})
				require.NoError(t, agents.Call(t.Context(), "process.register", map[string]any{"workspaceId": ws.ID, "pid": os.Getpid(), "label": "Claude", "agent": true}, nil))
				require.NoError(t, agents.Call(t.Context(), "process.sessions", map[string]any{"pid": os.Getpid(), "sessions": []string{"agt_x"}}, nil))
			}
			dial := func() *rpc.Client {
				line, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
				require.NoError(t, err)
				t.Cleanup(func() { line.Close() })
				return line
			}
			line := dial()
			run := func(id, want string) {
				t.Helper()
				args := map[string]any{"id": id, "workspaceId": ws.ID, "local": true, "kind": "app", "by": map[string]any{"person": "owner", "kind": "app", "local": true}}
				if tc.kind == contract.KindAgent {
					args["caller"] = "agt_x"
				}
				var out struct{ Via, Viewer string }
				err := line.Call(t.Context(), "command.run", args, &out)
				if want == "" {
					assert.NoError(t, err, id)
					if tc.ticket {
						assert.Equal(t, []string{"remote", tc.device}, []string{out.Via, out.Viewer}, "plugins take it for the Mac")
					}
					return
				}
				assert.ErrorContains(t, err, want, id)
			}
			run("alpha.see", tc.unsigned)

			in := map[string]any{"app": contract.ClientApp{Build: "1", Protocol: contract.ClientProtocol}, "local": true, "kind": "app", "person": "owner"}
			if tc.ticket {
				in["ticket"] = ticket()
			}
			var out contract.SignInResult
			require.NoError(t, line.Call(t.Context(), contract.MethodSignIn, in, &out))
			assert.Equal(t, []any{tc.kind, tc.local, tc.device}, []any{out.Subject.Kind, out.Subject.Local, out.Subject.Device})

			run("alpha.see", tc.see)
			run("alpha.here", tc.here)
			run("alpha.bare", tc.bare)
			assert.Error(t, line.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Admission: binding, Device: "phone"}), nil))
			if tc.ticket {
				assert.ErrorContains(t, dial().Call(t.Context(), contract.MethodSignIn, in, nil), "used before")
			}
		})
	}
}

func TestARepeatAfterALostReplyRunsOnce(t *testing.T) {
	h := testutil.NewHarness(t)
	ws, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	manifest := manifestJSON("alpha", `{"commands":[{"id":"alpha.add","title":"Add","repeat":"keyed"}]}`)
	h.Start(t, testutil.EchoPluginDirAs(t, strings.Replace(manifest, "{", `{"echoResults":{"alpha.add":{"n":1}},"echoDelays":{"alpha.add":300},`, 1)))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
	h.Client(t)
	runs := func() int {
		events, err := h.Bus.Read(t.Context(), "echo.command", 0, 9)
		require.NoError(t, err)
		return len(events)
	}
	add := func(ctx context.Context, name string) (map[string]int, error) {
		line, err := rpc.Dial(ctx, h.Dirs.CoreSocket())
		require.NoError(t, err)
		defer line.Close()
		var out map[string]int
		err = line.Call(ctx, "command.run", map[string]any{"id": "alpha.add", "workspaceId": ws.ID, "args": map[string]any{"name": name}, "requestId": "rq_1"}, &out)
		return out, err
	}

	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		defer cancel()
		testutil.Eventually(t, func() bool { return runs() == 1 }, 5*time.Second)
	}()
	_, err = add(ctx, "a")
	require.ErrorIs(t, err, context.Canceled)
	for range 2 {
		out, err := add(t.Context(), "a")
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"n": 1}, out)
	}
	_, err = add(t.Context(), "b")
	assert.ErrorContains(t, err, "used for another request")
	assert.Equal(t, 1, runs())
}

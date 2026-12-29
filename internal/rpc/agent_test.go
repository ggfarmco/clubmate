package rpc_test

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/internal/workspace"
)

type confirmRequest struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	WorkspaceName string          `json:"workspaceName"`
	Command       string          `json:"command"`
	Args          json.RawMessage `json:"args"`
	Body          string          `json:"body"`
	Plugin        bool            `json:"plugin"`
	TimeoutMs     int64           `json:"timeoutMs"`
	Session       *confirmSession `json:"session"`
	From          *confirmSession `json:"from"`
}

type confirmSession struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	WorkspaceName string `json:"workspaceName"`
}

type approver struct {
	conn      *jsonrpc2.Conn
	asked     chan confirmRequest
	reply     chan bool
	withdrawn chan string
}

func TestAgentCannotReachHidden(t *testing.T) {
	h, p := startAlpha(t, `{"id":"alpha.say","title":"Say","hidden":true,"provides":["echo.cap"]}`)
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "alpha.say", "workspaceId": p.ID}, nil))
	for _, id := range []string{"alpha.say", "echo.cap"} {
		err := c.Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": p.ID, "agent": true}, nil)
		assert.ErrorIs(t, err, rpc.ErrNotFound, id)
	}
}

func TestDestructiveNeedsApproval(t *testing.T) {
	h, p := startAlpha(t, `{"id":"alpha.say","title":"Drop Everything","agent":true,"destructive":true,"args":{"properties":{"n":{"type":"integer"}}}}`)
	c := h.Client(t)
	run := func() (map[string]any, error) {
		var out map[string]any
		err := c.Call(t.Context(), "command.run", map[string]any{"id": "alpha.say", "workspaceId": p.ID, "agent": true, "args": map[string]any{"n": 1}}, &out)
		return out, err
	}
	_, err := run()
	require.ErrorIs(t, err, rpc.ErrDenied)
	assert.ErrorContains(t, err, "no app to approve")

	a := newApprover(t, h)
	for _, approved := range []bool{true, false} {
		done := make(chan struct{})
		var out map[string]any
		go func() {
			defer close(done)
			out, err = run()
		}()
		asked := <-a.asked
		assert.Equal(t, confirmRequest{ID: asked.ID, Title: "Drop Everything", WorkspaceName: "demo", Command: "alpha.say", Args: json.RawMessage(`{"n":1}`), TimeoutMs: 60000}, asked)
		a.reply <- approved
		<-done
		if approved {
			require.NoError(t, err)
			assert.Equal(t, "alpha", out["plugin"])
			continue
		}
		require.ErrorIs(t, err, rpc.ErrDenied)
		assert.ErrorContains(t, err, "denied by user")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = run()
	}()
	<-a.asked
	_, err = run()
	require.ErrorIs(t, err, rpc.ErrDenied)
	assert.ErrorContains(t, err, "approval busy")
	a.reply <- false
	<-done
}

func startAlpha(t *testing.T, command string) (*testutil.PluginHarness, workspace.Workspace) {
	t.Helper()
	h := testutil.NewHarness(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"views":[{"slot":"alpha.settings"}],"commands":[`+command+`]}`)))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
	return h, p
}

func newApprover(t *testing.T, h *testutil.PluginHarness) *approver {
	t.Helper()
	h.IsApp = func(pid int) bool { return pid == 0 }
	serverSide, clientSide := net.Pipe()
	server := h.Srv.ServeConn(context.Background(), jsonrpc2.NewPlainObjectStream(serverSide), rpc.Caller{})
	a := answerOn(t, clientSide)
	t.Cleanup(func() { server.Close() })
	require.NoError(t, a.conn.Call(t.Context(), "client.sign-in", map[string]any{"app": map[string]any{"protocol": 1}}, nil))
	require.NoError(t, a.conn.Call(t.Context(), "client.register", map[string]any{"handles": []string{"ui.confirm"}}, nil))
	return a
}

func answerOn(t *testing.T, clientSide net.Conn) *approver {
	a := &approver{asked: make(chan confirmRequest, 4), reply: make(chan bool), withdrawn: make(chan string, 4)}
	handler := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		if req.Method == "ui.confirm.cancelled" {
			var p struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(*req.Params, &p); err != nil {
				return nil, err
			}
			a.withdrawn <- p.ID
			return nil, nil
		}
		if req.Method != "ui.confirm" {
			return nil, nil
		}
		var p confirmRequest
		if err := json.Unmarshal(*req.Params, &p); err != nil {
			return nil, err
		}
		a.asked <- p
		return map[string]bool{"approved": <-a.reply}, nil
	})
	a.conn = jsonrpc2.NewConn(context.Background(), jsonrpc2.NewPlainObjectStream(clientSide), jsonrpc2.AsyncHandler(handler))
	t.Cleanup(func() { a.conn.Close() })
	return a
}

func TestAgentReadsOnlyItsWorkspaceSessions(t *testing.T) {
	h := testutil.NewHarness(t)
	own, err := h.Svc.CreateWorkspace(t.Context(), "own", nil)
	require.NoError(t, err)
	other, err := h.Svc.CreateWorkspace(t.Context(), "other", nil)
	require.NoError(t, err)
	h.Start(t)
	s, err := h.Svc.CreateSession(t.Context(), session.CreateRequest{WorkspaceID: other.ID, Title: "Build", Command: []string{"sh", "-c", "exec cat"}})
	require.NoError(t, err)
	c := h.Client(t)
	read := func(workspaceID string) error {
		return c.Call(t.Context(), "command.run", map[string]any{"id": "session.read", "workspaceId": workspaceID, "agent": true, "args": map[string]any{"id": s.ID}}, nil)
	}
	assert.ErrorIs(t, read(own.ID), rpc.ErrDenied)
	assert.NoError(t, read(other.ID))
}

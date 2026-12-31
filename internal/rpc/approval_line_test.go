package rpc

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

func TestApprovalLease(t *testing.T) {
	s := NewServer(nil, nil)
	app := func(local bool) *jsonrpc2.Conn {
		a, b := net.Pipe()
		handler := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
			return confirmResult{Approved: true}, nil
		})
		peer := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(a), handler)
		conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(b), handler)
		t.Cleanup(func() { peer.Close(); conn.Close() })
		l := &line{subs: newSubscriptions()}
		l.enter(contract.Subject{Kind: contract.KindApp, Person: contract.PersonOwner, Local: local}, contract.ClientApp{Caps: []string{contract.CapUIConfirm, handleBrowserCall}}, nil)
		s.trackClient(conn, l)
		return conn
	}
	app(false)
	_, err := s.clientFor(handleBrowserCall, "")
	require.ErrorIs(t, err, errNoBrowserApp)
	first, second := app(true), app(true)
	s.registerClient(first, handleUIConfirm)
	check, err := s.confirm(t.Context(), "", confirmParams{})
	require.NoError(t, err)
	require.NoError(t, check())
	s.registerClient(second, handleUIConfirm)
	_, err = s.once(t.Context(), request{beforeRun: check}, func(context.Context) (json.RawMessage, error) {
		t.Fatal("ran after the registered handler changed")
		return nil, nil
	})
	require.ErrorIs(t, err, errNoApprover)
	conn, release, err := s.approver("")
	require.NoError(t, err)
	require.Same(t, second, conn)
	_, _, err = s.approver("")
	require.ErrorIs(t, err, errApprovalBusy)
	release()
}

func TestApprovalCancelledOrExpired(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		s := NewServer(nil, nil)
		a, b := net.Pipe()
		asked := make(chan string, 1)
		gone := make(chan string, 1)
		reply := make(chan struct{})
		handler := jsonrpc2.AsyncHandler(jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
			var p confirmIDParams
			if err := json.Unmarshal(*req.Params, &p); err != nil {
				return nil, err
			}
			if req.Method == notifyConfirmGone {
				gone <- p.ID
				return nil, nil
			}
			asked <- p.ID
			<-reply
			return confirmResult{Approved: true}, nil
		}))
		peer := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(a), handler)
		conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(b), handler)
		t.Cleanup(func() { peer.Close(); conn.Close() })
		l := &line{subs: newSubscriptions()}
		l.enter(contract.Subject{Kind: contract.KindApp, Person: contract.PersonOwner, Local: true}, contract.ClientApp{}, nil)
		s.trackClient(conn, l)
		s.registerClient(conn, handleUIConfirm)
		ctx, cancel := context.WithCancel(t.Context())
		if timeout {
			cancel()
			ctx, cancel = context.WithTimeout(t.Context(), 150*time.Millisecond)
		}
		done := make(chan error, 1)
		go func() { _, err := s.confirm(ctx, "", confirmParams{}); done <- err }()
		id := <-asked
		if !timeout {
			cancel()
		}
		require.Equal(t, id, <-gone)
		close(reply)
		if timeout {
			require.ErrorIs(t, <-done, errApprovalTimeout)
		} else {
			require.ErrorIs(t, <-done, errNoApprover)
		}
		cancel()
	}
}

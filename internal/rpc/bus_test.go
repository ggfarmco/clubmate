package rpc_test

import (
	"context"
	"net"
	"testing"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/rpc"
)

func connectAs(t *testing.T, srv *rpc.Server, caller rpc.Caller) *jsonrpc2.Conn {
	t.Helper()
	return connectAsInstance(t, srv, caller, nil)
}

func connectAsInstance(t *testing.T, srv *rpc.Server, caller rpc.Caller, i rpc.RemoteInstance) *jsonrpc2.Conn {
	t.Helper()
	ctx := t.Context()
	if i != nil {
		ctx = rpc.WithRemoteInstance(ctx, i)
	}
	coreSide, peerSide := net.Pipe()
	conn := srv.ServeConn(ctx, jsonrpc2.NewPlainObjectStream(coreSide), caller)
	client := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(peerSide), jsonrpc2.HandlerWithError(ignoreRequest))
	t.Cleanup(func() { client.Close(); conn.Close() })
	return client
}

func ignoreRequest(context.Context, *jsonrpc2.Conn, *jsonrpc2.Request) (any, error) {
	return nil, nil
}

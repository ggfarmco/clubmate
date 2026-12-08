package rpc

import (
	"io"
	"net"
	"testing"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClientRegisterBeforeTrackSurvivesTheHandoff(t *testing.T) {
	s := &Server{clients: map[*jsonrpc2.Conn]*client{}}
	peer, local := net.Pipe()
	t.Cleanup(func() { peer.Close() })
	conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(local), jsonrpc2.AsyncHandler(s.handler()))
	t.Cleanup(func() { conn.Close() })
	go func() { _, _ = io.Copy(io.Discard, peer) }()

	s.registerClient(conn, handleWorkspaceShow)
	s.trackClient(conn)

	s.clientsMu.Lock()
	c := s.clients[conn]
	s.clientsMu.Unlock()
	require.NotNil(t, c)
	assert.Contains(t, c.handles, handleWorkspaceShow)

	assert.Equal(t, 1, s.notifyClients(notifyWorkspaceShow, map[string]string{"id": "prj_0123456789abcdef"}, nil, handleWorkspaceShow))
}

func TestClientRegisterAfterDisconnectAddsNoEntry(t *testing.T) {
	s := &Server{clients: map[*jsonrpc2.Conn]*client{}}
	peer, local := net.Pipe()
	t.Cleanup(func() { peer.Close() })
	conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(local), jsonrpc2.AsyncHandler(s.handler()))
	go func() { _, _ = io.Copy(io.Discard, peer) }()

	s.trackClient(conn)
	require.NoError(t, conn.Close())
	<-conn.DisconnectNotify()
	s.untrackClient(conn)

	s.registerClient(conn, handleWorkspaceShow)

	s.clientsMu.Lock()
	_, ok := s.clients[conn]
	s.clientsMu.Unlock()
	assert.False(t, ok)
}

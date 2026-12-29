package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/tunnel"
)

const testSignIn = `{"jsonrpc":"2.0","id":1,"method":"client.sign-in","params":{"ticket":"mine"}}` + "\n"

type testLine struct {
	conn *websocket.Conn
	ch   *tunnel.Channel
	re   uint32
	seq  uint32
}

func openLine(t *testing.T, f *fixture, mac []byte, token string) *testLine {
	t.Helper()
	return openLineWithProof(t, f, mac, token, phoneKey, "", http.StatusOK)
}

func openLineWithProof(t *testing.T, f *fixture, mac []byte, token string, key ed25519.PrivateKey, ticket string, want int) *testLine {
	t.Helper()
	conn, _, err := websocket.Dial(t.Context(), f.ts.URL+tunnel.StreamPath, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() })
	l := &testLine{conn: conn}
	hs, msg1, err := tunnel.Initiate(mac, nil, []int{tunnel.DictV1}, "")
	require.NoError(t, err)
	l.write(t, msg1)
	msg2, err := readFrame(t.Context(), conn)
	require.NoError(t, err)
	l.ch, err = hs.Finish(tunnel.SocketChannel(msg1), msg2)
	require.NoError(t, err)
	body, err := json.Marshal(tunnel.StreamOpen{Key: key.Public().(ed25519.PublicKey), Sign: l.ch.Sign(key, "phone"), RelayTicket: ticket})
	require.NoError(t, err)
	head := tunnel.RequestHead{Method: http.MethodGet, Path: tunnel.StreamPath, Header: map[string]string{"Authorization": "Bearer " + token}}
	plain, flags, err := tunnel.PackRequest(head, body, l.ch.Dict)
	require.NoError(t, err)
	sealed, re, err := l.ch.SealRequest(flags, plain)
	require.NoError(t, err)
	l.re = re
	l.write(t, sealed)
	m, err := readMessage(t.Context(), conn, l.ch)
	require.NoError(t, err)
	reply, _, err := tunnel.Unpack(m, l.ch.Dict, maxTunnelHead)
	require.NoError(t, err)
	var headReply struct {
		Status int `json:"s"`
	}
	require.NoError(t, json.Unmarshal(reply, &headReply))
	require.Equal(t, want, headReply.Status)
	return l
}

func (l *testLine) seal(t *testing.T, body string) []byte {
	t.Helper()
	l.seq++
	frame, err := l.ch.SealChunk(tunnel.TypeChunk, l.re, l.seq, []byte(body))
	require.NoError(t, err)
	return frame
}

func (l *testLine) write(t *testing.T, frame []byte) {
	t.Helper()
	require.NoError(t, l.conn.Write(t.Context(), websocket.MessageBinary, frame))
}

func (l *testLine) closed(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for {
		if _, _, err := l.conn.Read(ctx); err != nil {
			require.NoError(t, ctx.Err(), "the line stays open")
			return
		}
	}
}

func TestLineTakesEachRecordOnce(t *testing.T) {
	f, _ := newTunnelFixture(t)
	tc := newTestTunnel(t, f, fileStore{path: filepath.Join(t.TempDir(), "key")})
	require.NoError(t, tc.configure(t.Context(), true))
	token, mac := f.pair(t, "phone"), macKey(t, tc)
	heard := make(chan string, 1)
	f.srv.dial = func(context.Context) (net.Conn, error) {
		near, far := net.Pipe()
		go func() {
			var got bytes.Buffer
			_, _ = io.Copy(&got, far)
			heard <- got.String()
		}()
		return near, nil
	}

	l := openLine(t, f, mac, token)
	l.write(t, l.seal(t, testSignIn))
	once := l.seal(t, "once\n")
	l.write(t, once)
	l.write(t, once)
	l.closed(t)
	got := <-heard
	assert.Equal(t, 1, strings.Count(got, "once"), "a repeated record")
	assert.NotContains(t, got, "mine", "the ticket comes from the core, not from the device")

	l = openLine(t, f, mac, token)
	l.write(t, l.seal(t, testSignIn))
	_, late := l.seal(t, "first\n"), l.seal(t, "second\n")
	l.write(t, late)
	l.closed(t)
	assert.NotContains(t, <-heard, "second", "a record out of order")
}

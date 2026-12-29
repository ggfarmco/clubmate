package tunnel

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestStrictRekeyBoundary(t *testing.T) {
	host := newStatic(t)
	hs, first, err := Initiate(host.Public(), nil, nil, "")
	require.NoError(t, err)
	server, reply, err := Respond("line", first, []*Static{host}, nil)
	require.NoError(t, err)
	client, err := hs.Finish("line", reply)
	require.NoError(t, err)
	server.Strict()
	server.counter = StreamRecords - 1
	server.window.top = StreamRecords - 1
	client.counter = StreamRecords - 1
	require.False(t, server.Spent())
	_, err = server.Seal(Header{Type: TypeReply}, nil)
	require.NoError(t, err)
	require.True(t, server.Spent())
	_, err = server.Seal(Header{}, nil)
	require.ErrorIs(t, err, ErrExhausted)
	for _, last := range []bool{false, true} {
		rec, err := client.Seal(Header{Type: TypeRequest}, nil)
		require.NoError(t, err)
		_, _, err = server.Open(rec)
		if last {
			require.ErrorIs(t, err, ErrReplay)
		} else {
			require.NoError(t, err)
		}
	}
}

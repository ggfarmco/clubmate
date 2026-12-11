package tunnel

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnpackStopsInflateAtTheLimit(t *testing.T) {
	plain, flags, err := PackRequest(RequestHead{Method: "POST", Path: "/v1/rpc"}, make([]byte, 1<<20), DictNone)
	require.NoError(t, err)
	m := Message{Type: TypeRequest, Flags: flags, Plain: plain}

	_, _, err = Unpack(m, DictNone, 1<<20)
	require.ErrorIs(t, err, ErrTooLarge)
	_, body, err := Unpack(m, DictNone, 2<<20)
	require.NoError(t, err)
	require.Len(t, body, 1<<20)
}

package tunnel

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func newStatic(t *testing.T) *Static {
	t.Helper()
	s, err := NewStatic()
	require.NoError(t, err)
	return s
}

func TestHandshakeWrongStaticFails(t *testing.T) {
	real, other := newStatic(t), newStatic(t)
	_, msg1, err := Initiate(real.Public(), nil, []int{DictV1}, "")
	require.NoError(t, err)
	_, _, err = Respond("ch_a", msg1, []*Static{other}, nil)
	require.ErrorIs(t, err, ErrHandshake)
}

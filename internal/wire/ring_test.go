package wire_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/wire"
)

func TestRingReplayStartsAtALineOnceOverflowed(t *testing.T) {
	for _, tc := range []struct {
		size     int
		in, want string
	}{
		{16, "one\ntwo\nthree", "one\ntwo\nthree"},
		{8, "one\ntwo\nthree", "three"},
		{4, "\x1b_Gbase64", ""},
		{8, "abc\rprogress\rdone", "\rdone"},
		{8, "aaaaaaaa1%\r2%\r", "\r2%\r"},
	} {
		r := wire.NewRing(tc.size)
		_, _ = r.Write([]byte(tc.in))
		assert.Equal(t, tc.want, string(r.Replay()), tc.in)
	}
}

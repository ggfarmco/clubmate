package tuihost

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStopGivesUpWhileTheInstanceIsBusy(t *testing.T) {
	o := New(Spec[NoConn, struct{}]{Name: "Demo", Title: "demo"})
	e := o.At("ws", "/repo/wt")
	e.Lock()
	defer e.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	err := o.stop(ctx, nil, e, []string{"s1"}, true)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ErrorIs(t, err, ErrBusy)
	assert.ErrorContains(t, err, "Demo is busy, try again")
	assert.False(t, o.IsStopping("ws", "/repo/wt"))
	assert.Same(t, e, o.Lookup("ws", "/repo/wt"))
}

func TestBaseLaunchNamesAMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := BaseLaunch("", "no-such-bin")

	require.ErrorIs(t, err, ErrMissing)
	assert.EqualError(t, err, "no-such-bin not found in PATH")
}

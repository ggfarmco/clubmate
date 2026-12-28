package starts

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReserveWaitsOnEitherSessionOrReport(t *testing.T) {
	var b Book
	release, err := b.Reserve(t.Context(), "new-a", "source")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, ids := range [][2]string{{"new-b", "source"}, {"new-a", "other"}} {
		_, err = b.Reserve(ctx, ids[0], ids[1])
		require.ErrorIs(t, err, context.Canceled)
	}
	other, err := b.Reserve(t.Context(), "another", "")
	require.NoError(t, err)
	other()
	release()
	again, err := b.Reserve(t.Context(), "new-b", "source")
	require.NoError(t, err)
	again()
}

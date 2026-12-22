package keychain

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFileSavesLoadsAndRemoves(t *testing.T) {
	missing := errors.New("no key")
	f := File{Path: filepath.Join(t.TempDir(), "state", "some.key"), Missing: missing}
	ctx := t.Context()

	_, err := f.Load(ctx)
	require.ErrorIs(t, err, missing)

	require.NoError(t, f.Save(ctx, "k1"))
	got, err := f.Load(ctx)
	require.NoError(t, err)
	require.Equal(t, "k1", got)

	require.NoError(t, f.Remove(ctx))
	_, err = f.Load(ctx)
	require.ErrorIs(t, err, missing)
	require.NoError(t, f.Remove(ctx))
}

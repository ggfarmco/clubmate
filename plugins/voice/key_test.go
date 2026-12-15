package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFileKeyStoreSavesLoadsAndRemoves(t *testing.T) {
	ks := fileKeyStore{path: filepath.Join(t.TempDir(), "state", "scribe.key")}
	ctx := t.Context()

	_, err := ks.load(ctx)
	require.ErrorIs(t, err, errNoKey)

	require.NoError(t, ks.save(ctx, "k1"))
	got, err := ks.load(ctx)
	require.NoError(t, err)
	require.Equal(t, "k1", got)

	require.NoError(t, ks.remove(ctx))
	_, err = ks.load(ctx)
	require.ErrorIs(t, err, errNoKey)
	require.NoError(t, ks.remove(ctx))
}

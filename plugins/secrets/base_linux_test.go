package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoteBaseLinuxPlatform(t *testing.T) {
	t.Setenv("CREDENTIALS_DIRECTORY", t.TempDir())
	t.Setenv(testFileEnv, "1")
	for _, s := range []valueStore{newValueStore(), newKeyStore(nil)} {
		require.Error(t, s.save(t.Context(), "test", nil))
		require.Error(t, s.remove(t.Context(), "test"))
		_, err := s.load(t.Context(), "test")
		require.Error(t, err)
	}
}

func TestLinuxSealed(t *testing.T) {
	dir, state := t.TempDir(), t.TempDir()
	ctx := t.Context()
	file := filepath.Join(dir, "clubmate-secrets")
	require.NoError(t, os.WriteFile(file, bytes.Repeat([]byte{9}, 32), 0400))
	s := linuxValues(dir, state)
	value := []byte("private value")
	require.NoError(t, s.save(ctx, "a", value))
	path := filepath.Join(state, "sealed", secretFile("a"))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.False(t, bytes.Contains(raw, value))
	got, err := linuxValues(dir, state).load(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, value, got)
	require.NoError(t, os.WriteFile(filepath.Join(state, "sealed", secretFile("b")), raw, 0600))
	_, err = s.load(ctx, "b")
	require.Error(t, err)
	require.NoError(t, os.Remove(file))
	require.Error(t, linuxValues(dir, state).remove(ctx, "a"))
	require.FileExists(t, path)
}

func TestLinuxSecretDeleteRecovery(t *testing.T) {
	dir, state := t.TempDir(), t.TempDir()
	key := bytes.Repeat([]byte{9}, 32)
	path := filepath.Join(dir, "clubmate-secrets")
	require.NoError(t, os.WriteFile(path, key, 0400))
	e := newEnvWith(t, linuxValues(dir, state))
	e.set("EXAMPLE", "original-value")
	restart := func(raw []byte) {
		if err := os.Remove(path); err != nil {
			require.ErrorIs(t, err, os.ErrNotExist)
		}
		if raw != nil {
			require.NoError(t, os.WriteFile(path, raw, 0400))
		}
		e.values = linuxValues(dir, state)
		e.restart()
	}
	remove := func() error { return e.user("secrets.delete", map[string]string{"name": "EXAMPLE"}, nil) }
	for _, bad := range [][]byte{nil, bytes.Repeat([]byte{1}, 32)} {
		restart(bad)
		require.Error(t, remove())
		require.Error(t, e.user("secrets.set", setArgs("EXAMPLE", "new-value"), nil))
		_, ok, err := e.p.secret(t.Context(), "EXAMPLE")
		require.NoError(t, err)
		require.True(t, ok)
		pending, err := e.p.pending(t.Context(), "EXAMPLE")
		require.NoError(t, err)
		require.Empty(t, pending)
		restart(key)
		e.p.sweepAll(t.Context())
		require.Equal(t, "original-value", e.value("EXAMPLE"))
	}
	require.NoError(t, remove())
	restart(key)
	_, ok, err := e.p.secret(t.Context(), "EXAMPLE")
	require.NoError(t, err)
	require.False(t, ok)
}

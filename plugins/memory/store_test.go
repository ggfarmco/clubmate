package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestStore(t *testing.T, path string) *Store {
	t.Helper()
	st, err := OpenStore(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { st.Close() })
	return st
}

func fact(scope, key, title, body string) Fact {
	return Fact{Scope: scope, Key: key, Type: "project", Title: title, Description: title, Body: body}
}

func TestStoreSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	st, err := OpenStore(t.Context(), path)
	require.NoError(t, err)
	f, _, err := st.Upsert(t.Context(), fact("user", "k", "Title", "body"))
	require.NoError(t, err)
	require.NoError(t, st.Journal(t.Context(), Entry{Kind: "write", IDs: []string{f.ID}}))
	require.NoError(t, st.Close())

	st = openTestStore(t, path)
	got, ok, err := st.ByKey(t.Context(), "user", "k")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, f.ID, got.ID)
	entries, err := st.Entries(t.Context(), "", f.Created.Add(-1), f.Created.Add(1e12))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, []string{f.ID}, entries[0].IDs)
}

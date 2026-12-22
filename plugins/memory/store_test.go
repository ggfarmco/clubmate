package main

import (
	"fmt"
	"path/filepath"
	"sync"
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

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return openTestStore(t, filepath.Join(t.TempDir(), "memory.db"))
}

func fact(scope, key, title, body string) Fact {
	return Fact{Scope: scope, Key: key, Type: "project", Title: title, Description: title, Body: body}
}

func TestUpsertByScopeAndKey(t *testing.T) {
	st := newTestStore(t)
	first, created, err := st.Upsert(t.Context(), fact("user", "k", "Title", "old body"))
	require.NoError(t, err)
	assert.True(t, created)

	second, created, err := st.Upsert(t.Context(), fact("user", "k", "Title", "new body"))
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, first.ID, second.ID)
	assert.Equal(t, "old body", second.Prev)
	all, err := st.List(t.Context(), nil)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestTombstoneHidesFactButKeepsRow(t *testing.T) {
	st := newTestStore(t)
	f, _, err := st.Upsert(t.Context(), fact("user", "k", "Title", "body"))
	require.NoError(t, err)
	require.NoError(t, st.Tombstone(t.Context(), f.ID, "wrong"))

	all, err := st.List(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, all)
	got, ok, err := st.Get(t.Context(), f.ID)
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, got.Deleted)
}

func TestSearchRanksTitleOverBody(t *testing.T) {
	st := newTestStore(t)
	_, _, err := st.Upsert(t.Context(), fact("user", "body", "Release notes", "how to install the app"))
	require.NoError(t, err)
	_, _, err = st.Upsert(t.Context(), fact("user", "title", "Installing the companion", "steps on the phone"))
	require.NoError(t, err)

	hits, err := st.Search(t.Context(), Query{Text: "install"})
	require.NoError(t, err)
	require.Len(t, hits, 2)
	assert.Equal(t, "title", hits[0].Key)
}

func TestSearchFiltersByScope(t *testing.T) {
	st := newTestStore(t)
	for _, scope := range []string{"repo:/a", "repo:/b", "path:/a:docs/*"} {
		_, _, err := st.Upsert(t.Context(), fact(scope, "k", "Gate review", "x"))
		require.NoError(t, err)
	}

	hits, err := st.Search(t.Context(), Query{Text: "gate", Scopes: []string{"repo:/a", "path:/a:*"}})
	require.NoError(t, err)
	var scopes []string
	for _, h := range hits {
		scopes = append(scopes, h.Scope)
	}
	assert.ElementsMatch(t, []string{"repo:/a", "path:/a:docs/*"}, scopes)
}

func TestToldReturnsOnlyNewIDs(t *testing.T) {
	st := newTestStore(t)
	fresh, err := st.Told(t.Context(), "s1", []string{"a", "b"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, fresh)

	fresh, err = st.Told(t.Context(), "s1", []string{"b", "c"})
	require.NoError(t, err)
	assert.Equal(t, []string{"c"}, fresh)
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

func TestConcurrentUpsertKeepsOneFact(t *testing.T) {
	st := newTestStore(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			_, _, err := st.Upsert(t.Context(), fact("user", "k", "Title", fmt.Sprint("body ", i)))
			assert.NoError(t, err)
		})
	}
	wg.Wait()
	all, err := st.List(t.Context(), nil)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

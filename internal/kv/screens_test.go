package kv

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpgradeOnlyDropsScreenKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugins.db")
	store, err := Open(path)
	require.NoError(t, err)
	_, err = store.DB().Exec("DELETE FROM kv")
	require.NoError(t, err)
	old := map[string][]string{"agents": {"selected/", "previous/", "askleft/", "collapsed/", "chat/", "code/", "shownSessions/", "flow/mac/", "flow/phone/", "once/", "graph/selected/"}, "factory": {"lastboard/", "historyperiod/"}, "@core": {"legacy/"}, "@client": {""}}
	keep := map[string][]string{"agents": {"session/", "inbox/", "run/", "graph/run/", "flow/macos/", "Selected/", "selected2/"}, "factory": {"runs/", "req/", "card/", "tl/"}, "wiki": {"read/", "selected/"}, "secrets": {"run/"}}
	for _, keys := range []map[string][]string{old, keep} {
		for plugin, list := range keys {
			for _, prefix := range list {
				require.NoError(t, store.Set(t.Context(), plugin, prefix+"a", []byte("42")))
			}
		}
	}
	require.NoError(t, store.Close())
	for pass := 0; pass < 2; pass++ {
		store, err = Open(path)
		require.NoError(t, err)
		for i, keys := range []map[string][]string{old, keep} {
			for plugin, list := range keys {
				for _, prefix := range list {
					raw, ok, err := store.Get(t.Context(), plugin, prefix+"a")
					require.NoError(t, err)
					require.Equal(t, i == 1, ok, plugin+" "+prefix)
					if ok {
						require.Equal(t, "42", string(raw))
					}
				}
			}
		}
		if pass == 0 {
			require.NoError(t, store.Set(t.Context(), "agents", "selected/b", []byte("1")))
		} else {
			_, ok, err := store.Get(t.Context(), "agents", "selected/b")
			require.NoError(t, err)
			require.True(t, ok)
		}
		require.NoError(t, store.Close())
	}
}

package main_test

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/landgate"
)

const verdictAge = 100 * 24 * time.Hour

type verdictStore struct {
	h *testutil.PluginHarness
}

func (s verdictStore) put(t *testing.T, key string, v landgate.Verdict) {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	require.NoError(t, s.h.KV.Set(t.Context(), "agents", key, raw))
}

func (s verdictStore) has(t *testing.T, key string) bool {
	t.Helper()
	_, found, err := s.h.KV.Get(t.Context(), "agents", key)
	require.NoError(t, err)
	return found
}

func (s verdictStore) file(old, tree string) string {
	return filepath.Join(s.h.Dirs.PluginState("agents"), "land-verdicts", old+"-"+tree+".json")
}

func (s verdictStore) putLand(t *testing.T, old, tree string, at time.Time) {
	t.Helper()
	v := landgate.Verdict{Old: old, OldTree: "ot-" + old, Tree: tree, Outcome: "approved", By: landgate.ByReviewer, At: at}
	s.put(t, "land-verdict/"+old+"-"+tree, v)
	s.put(t, "land-verdict-tree/ot-"+old+"-"+tree, v)
	require.NoError(t, landgate.Write(filepath.Dir(s.file(old, tree)), v))
}

func TestVerdictsOlderThanTheKeepAreForgottenAcrossARestart(t *testing.T) {
	t.Parallel()
	var store verdictStore
	old, recent := time.Now().Add(-verdictAge), time.Now().Add(-time.Hour)
	f := startSeeded(t, nil, map[string]any{}, func(h *testutil.PluginHarness) {
		store = verdictStore{h}
		store.putLand(t, "o1", "t1", old)
		store.putLand(t, "o2", "t2", recent)
		store.put(t, "turn-verdict/g/old", landgate.Verdict{Outcome: "approved", At: old})
		store.put(t, "turn-verdict/g/recent", landgate.Verdict{Outcome: "approved", At: recent})
		store.put(t, "tool-verdict/g/old", landgate.Verdict{Outcome: "approved", At: old})
	})
	workspace := f.workspace(t, newRepo(t))
	gone := func() bool {
		return !store.has(t, "land-verdict/o1-t1") && !store.has(t, "land-verdict-tree/ot-o1-t1") && !store.has(t, "turn-verdict/g/old") && !store.has(t, "tool-verdict/g/old")
	}

	testutil.Eventually(t, gone, wait)
	assert.NoFileExists(t, store.file("o1", "t1"))
	f.restartPlugin(t, workspace)

	assert.True(t, gone())
	assert.True(t, store.has(t, "land-verdict/o2-t2"))
	assert.True(t, store.has(t, "turn-verdict/g/recent"))
	assert.FileExists(t, store.file("o2", "t2"))
}

func TestOldVerdictOfAHeldTurnStaysWhileTheHoldIsOpen(t *testing.T) {
	t.Parallel()
	d := startDone(t, nil, map[string]any{}, nil)
	d.f.waitHeld(t, d.workspace, d.session)
	store := verdictStore{d.f.h}
	held := "turn-verdict/" + d.gate + "/" + d.f.held(t, d.workspace, d.session).Key
	other := "turn-verdict/" + d.gate + "/other"
	old := landgate.Verdict{Outcome: "changes", At: time.Now().Add(-verdictAge)}
	store.put(t, held, old)
	store.put(t, other, old)

	d.f.restartPlugin(t, d.workspace)

	testutil.Eventually(t, func() bool { return !store.has(t, other) }, wait)
	assert.True(t, store.has(t, held))
}

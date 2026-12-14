package graphs

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	oneNodeGraph = `{"title":"One","nodes":[{"id":"a","role":"A","start":true,"prompt":"x","outcomes":["ok"],"end":["ok"]}]}`
	twoNodeGraph = `{"title":"Two","nodes":[{"id":"a","role":"A","start":true,"prompt":"x"},{"id":"b","role":"B","prompt":"y","outcomes":["ok"],"end":["ok"]}],"edges":[{"from":"a","to":"b","on":"done"}]}`
)

func writeGraphFile(t *testing.T, dir, name, body string, mtime time.Time) {
	t.Helper()
	path := filepath.Join(dir, graphsDir, name+graphExt)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(body), 0o644))
	require.NoError(t, os.Chtimes(path, mtime, mtime))
}

func TestDefinitionsFollowAGraphFileChangedOnDisk(t *testing.T) {
	a := testApp(t, &fakeCore{})
	e := &Engine{a: a}
	at := time.Now().Add(-time.Hour)
	definition := func() (Definition, bool) {
		defs := e.Definitions(t.Context(), "ws1")
		i := slices.IndexFunc(defs, func(d Definition) bool { return d.Name == "mine" })
		if i < 0 {
			return Definition{}, false
		}
		return defs[i], true
	}

	writeGraphFile(t, a.home, "mine", oneNodeGraph, at)
	d, ok := definition()
	require.True(t, ok)
	assert.Equal(t, 1, d.Nodes)

	writeGraphFile(t, a.home, "mine", twoNodeGraph, at.Add(time.Second))
	d, ok = definition()
	require.True(t, ok)
	assert.Equal(t, 2, d.Nodes)

	require.NoError(t, os.Remove(filepath.Join(a.home, graphsDir, "mine"+graphExt)))
	_, ok = definition()
	assert.False(t, ok)
}

func TestGateGraphHashFollowsTheFileOnDisk(t *testing.T) {
	a := testApp(t, &fakeCore{})
	e := &Engine{a: a}
	repo := t.TempDir()
	at := time.Now().Add(-time.Hour)

	writeGraphFile(t, repo, "pin", oneNodeGraph, at)
	first, _, err := e.GateGraph(t.Context(), repo, "pin")
	require.NoError(t, err)
	again, _, err := e.GateGraph(t.Context(), repo, "pin")
	require.NoError(t, err)
	assert.Equal(t, first, again)

	writeGraphFile(t, repo, "pin", twoNodeGraph, at.Add(time.Second))
	changed, _, err := e.GateGraph(t.Context(), repo, "pin")
	require.NoError(t, err)
	assert.NotEqual(t, first, changed)
}

package turntimes_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/turntimes"
)

func openStore(t *testing.T, dir string) *turntimes.Store {
	t.Helper()
	s, err := turntimes.OpenStore(dir, now)
	require.NoError(t, err)
	return s
}

func load(t *testing.T, s *turntimes.Store) []turntimes.Row {
	t.Helper()
	rows, err := s.Load(time.Time{}, "")
	require.NoError(t, err)
	return rows
}

func stored(id string, age time.Duration, off int64) turntimes.Row {
	r := row(id, age, turntimes.Tool{Name: "make", Exact: []int64{5}})
	r.V, r.Off, r.Last, r.Seq = turntimes.Version, off, off/10, off/10-1
	return r
}

func TestLastRowOfATurnWins(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "times")
	s := openStore(t, dir)
	first, other := stored("a", day, 100), stored("b", 2*day, 50)
	again := first
	again.Turn = 7
	require.NoError(t, s.Append([]turntimes.Row{first, other}, nil))
	require.NoError(t, s.Append([]turntimes.Row{again}, nil))
	require.NoError(t, s.Append(nil, &turntimes.Mark{Session: other.Session, Off: 90, Last: 9}))

	for _, x := range []*turntimes.Store{s, openStore(t, dir)} {
		assert.Equal(t, []turntimes.Row{other, again}, load(t, x))
		assert.Equal(t, turntimes.Cursor{Off: 90, Last: 9}, x.Cursor(other.Session))
		last, err := x.LastRow(other.Session)
		require.NoError(t, err)
		assert.Equal(t, &other, last)
	}
}

func TestTornLastLineIsReadAgain(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "times")
	s := openStore(t, dir)
	first, second := stored("a", day, 100), stored("b", day, 200)
	require.NoError(t, s.Append([]turntimes.Row{first, second}, nil))
	path := filepath.Join(dir, first.From.Format(time.DateOnly)+".jsonl")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw[:len(raw)-20], 0o600))

	again := openStore(t, dir)
	assert.Zero(t, again.Cursor(second.Session))
	require.NoError(t, again.Append([]turntimes.Row{second}, nil))

	assert.Equal(t, []turntimes.Row{first, second}, load(t, openStore(t, dir)))
}

func TestFilesOlderThan90DaysGo(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "times")
	s := openStore(t, dir)
	require.NoError(t, s.Append([]turntimes.Row{stored("kept", 89*day, 1), stored("old", 91*day, 1)}, nil))
	assert.Len(t, load(t, s), 1)
	assert.Equal(t, turntimes.Cursor{Off: 1}, openStore(t, dir).Cursor("agt_old"))

	later, err := turntimes.OpenStore(dir, now.Add(3*day))

	require.NoError(t, err)
	assert.Empty(t, load(t, later))
	assert.Equal(t, now, later.Since())
}

func TestSessionWhoseLastDayIsGoneGoesOn(t *testing.T) {
	t.Parallel()
	s := openStore(t, filepath.Join(t.TempDir(), "times"))
	require.NoError(t, s.Append([]turntimes.Row{stored("a", 89*day, 1)}, nil))
	require.NoError(t, s.Prune(now.Add(3*day)))

	last, err := s.LastRow("agt_a")

	require.NoError(t, err)
	assert.Nil(t, last)
}

func TestFilesAreForTheUserOnly(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "times")
	require.NoError(t, openStore(t, dir).Append([]turntimes.Row{stored("a", day, 1)}, nil))

	require.NoError(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		require.NoError(t, err)
		info, err := d.Info()
		require.NoError(t, err)
		want := fs.FileMode(0o600)
		if d.IsDir() {
			want = 0o700
		}
		assert.Equal(t, want, info.Mode().Perm(), path)
		return nil
	}))
}

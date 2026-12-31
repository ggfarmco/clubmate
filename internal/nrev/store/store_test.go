package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const firstSchema = `
CREATE TABLE comments (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  file        TEXT NOT NULL,
  side        TEXT NOT NULL DEFAULT 'new' CHECK (side IN ('old','new')),
  line_start  INTEGER NOT NULL,
  line_end    INTEGER NOT NULL,
  rev         TEXT NOT NULL,
  line_text   TEXT NOT NULL,
  type        TEXT NOT NULL CHECK (type IN ('issue','suggestion','question','note','praise')),
  text        TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','resolved')),
  resolution  TEXT,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
CREATE TABLE reviewed (rev_range TEXT NOT NULL, file TEXT NOT NULL, reviewed_at TEXT NOT NULL, PRIMARY KEY (rev_range, file));
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO comments (file, line_start, line_end, rev, line_text, type, text, created_at, updated_at)
  VALUES ('a.go', 1, 1, 'WORKING', 'x', 'note', 'kept', '2026-08-01T00:00:00Z', '2026-08-01T00:00:00Z');
PRAGMA user_version = 1;
`

func TestOldDatabaseKeepsItsComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.db")
	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = raw.Exec(firstSchema)
	require.NoError(t, err)
	require.NoError(t, raw.Close())

	s, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	_, err = s.Add(AddParams{File: "b.go", LineStart: 1, Rev: "WORKING", Type: "note", Text: "new", Scope: "48.1"})
	require.NoError(t, err)

	unscoped, scoped := "", "48.1"
	old, err := s.List(ListFilter{Scope: &unscoped})
	require.NoError(t, err)
	require.Len(t, old, 1)
	require.Equal(t, "kept", old[0].Text)
	fresh, err := s.List(ListFilter{Scope: &scoped})
	require.NoError(t, err)
	require.Len(t, fresh, 1)
	require.Equal(t, "new", fresh[0].Text)
	var version int
	require.NoError(t, s.db.QueryRow("PRAGMA user_version").Scan(&version))
	require.Equal(t, 4, version)
}

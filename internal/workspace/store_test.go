package workspace_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/workspace"
)

func TestMigrationKeepsWorkspaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = raw.Exec(`CREATE TABLE projects(id TEXT PRIMARY KEY, name TEXT NOT NULL, created_at INTEGER NOT NULL);
		INSERT INTO projects(id, name, created_at) VALUES('prj_old', 'old', 1)`)
	require.NoError(t, err)
	require.NoError(t, raw.Close())
	s, err := workspace.Open(path)
	require.NoError(t, err)
	all, err := s.List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.Equal(t, "prj_old", all[0].ID)
	assert.False(t, all[0].Home)
	assert.Nil(t, all[0].LastOpenedAt)
	require.NoError(t, s.Close())
	s, err = workspace.Open(path)
	require.NoError(t, err)
	require.NoError(t, s.Close())
}

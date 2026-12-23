package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sampleEnv = `# database
DATABASE_URL="postgres://dummy:dummy-password@localhost/db"
PORT=3000

PRIVATE_KEY="-----BEGIN DUMMY-----\nabcdef\n-----END DUMMY-----"
CALLBACK=${HOST}/back
EMPTY=
`

func envRepo(t *testing.T, content string) (repo, path string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "shop")
	require.NoError(t, exec.Command("git", "init", "-q", repo).Run())
	repo, err := filepath.EvalSymlinks(repo)
	require.NoError(t, err)
	path = filepath.Join(repo, ".env")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o640))
	return repo, path
}

func (e *testEnv) importEnv(path string, more map[string]any, lines ...string) (importReply, error) {
	e.t.Helper()
	args := map[string]any{"path": path, "lines": lines}
	for k, v := range more {
		args[k] = v
	}
	var reply importReply
	err := e.user("secrets.import-env", args, &reply)
	return reply, err
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(raw)
}

func TestFailedImportKeepsTheFile(t *testing.T) {
	t.Parallel()
	values := newMemValues()
	e := newEnvWith(t, values)
	repo, path := envRepo(t, sampleEnv)
	values.onSave = func(name string, _ []byte) error {
		if strings.HasPrefix(name, "PRIVATE_KEY@") {
			return assert.AnError
		}
		return nil
	}
	_, err := e.importEnv(path, nil, "PORT", "PRIVATE_KEY")
	require.ErrorContains(t, err, "the Keychain did not save PRIVATE_KEY")
	assert.Equal(t, sampleEnv, fileText(t, path))
	assert.Empty(t, e.p.allProfiles())

	values.onSave = nil
	reply, err := e.importEnv(path, nil, "PORT", "PRIVATE_KEY")
	require.NoError(t, err)
	assert.Equal(t, []ProfileVar{{"PORT", "PORT"}, {"PRIVATE_KEY", "PRIVATE_KEY"}}, reply.Vars)

	require.NoError(t, os.Chmod(repo, 0o500))
	t.Cleanup(func() { _ = os.Chmod(repo, 0o700) })
	left := fileText(t, path)
	_, err = e.importEnv(path, map[string]any{"profile": "test"}, "DATABASE_URL")
	require.ErrorContains(t, err, "no profile was made")
	assert.Equal(t, left, fileText(t, path))
	assert.Len(t, e.p.allProfiles(), 1)
}

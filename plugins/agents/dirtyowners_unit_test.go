package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDirtyOwnersGiveEveryFileTheSessionWhoseCommandRan(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	ran := time.Now().UTC().Truncate(time.Second)
	files := []string{"a.go", "b.go", "c.go"}
	for _, f := range files {
		path := filepath.Join(dir, f)
		require.NoError(t, os.WriteFile(path, []byte("dirty\n"), 0o600))
		require.NoError(t, os.Chtimes(path, ran, ran))
	}
	a := &app{registry: newRegistry()}
	for _, id := range []string{"s1", "s2"} {
		s := newSession(record{ID: id, Workspace: "ws", Worktree: dir, Status: statusRunning}, newEventLog(filepath.Join(t.TempDir(), id+".jsonl")), true, nil)
		s.mu.Lock()
		en := s.upsert(entryTool, "c1", 1)
		en.At, en.Tool = ran.Add(-time.Second), map[string]json.RawMessage{"kind": json.RawMessage(`"execute"`)}
		s.mu.Unlock()
		a.sessions[id] = s
	}

	owners, byCommand := a.dirtyOwners(dir, files)

	for _, f := range files {
		assert.NotEmpty(t, owners[f])
		assert.True(t, byCommand[f])
	}
}

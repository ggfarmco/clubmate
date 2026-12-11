package rpc_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
)

func TestFolderMethodsAreNotCommands(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	dir := t.TempDir()
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{dir, t.TempDir()})
	require.NoError(t, err)
	c := h.Client(t)
	for _, id := range []string{"workspace.folder.remove", "workspace.folder.seen"} {
		args := map[string]string{"id": p.ID, "path": dir}
		err := c.Call(t.Context(), "command.run", map[string]any{"id": id, "agent": true, "args": args}, nil)
		assert.ErrorIs(t, err, rpc.ErrNotFound, id)
	}
}

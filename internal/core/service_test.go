package core_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/testutil"
)

func TestKillOrphansScopedToWorkspace(t *testing.T) {
	svc := testutil.NewService(t)
	a, err := svc.CreateWorkspace(t.Context(), "a", nil)
	require.NoError(t, err)
	b, err := svc.CreateWorkspace(t.Context(), "b", nil)
	require.NoError(t, err)
	orphanA := testutil.StartOrphanSession(t, svc, a.ID)
	orphanB := testutil.StartOrphanSession(t, svc, b.ID)
	killed, err := svc.KillProcesses(t.Context(), core.KillRequest{WorkspaceID: a.ID, OrphansOnly: true})
	require.NoError(t, err)
	assert.Equal(t, []int{orphanA}, killed)
	testutil.Eventually(t, func() bool { return !testutil.Alive(orphanA) }, 5*time.Second)
	assert.True(t, testutil.Alive(orphanB))
}

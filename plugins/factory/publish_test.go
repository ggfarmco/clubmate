package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitIn(t *testing.T, dir string, args ...string) {
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func writeFile(t *testing.T, path, text string) string {
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	return path
}

func TestATeamServerNeverGetsTheNameOfAnotherBoard(t *testing.T) {
	a := newTestApp(t)
	shared, private := a.testBoard(t), a.testBoard(t)
	private, err := a.store.mutateBoard(t.Context(), testWS, private.ID, Editor{By: userLocal}, func(b *Board) error { b.Title = "Checkout"; return nil })
	require.NoError(t, err)
	held := a.testCard(t, private, "dev", stateWorking)
	require.NoError(t, a.store.setClaimLocked(t.Context(), testWS, claim{Card: held.ID, Step: "dev", Agent: "agent:fa_1", Run: "fs_1"}))
	own := a.testCard(t, shared, "dev", stateWorking)
	require.NoError(t, a.store.setClaimLocked(t.Context(), testWS, claim{Card: own.ID, Step: "dev", Agent: "agent:fa_1", Run: "fs_2"}))
	c := a.testCard(t, shared, "dev", stateQueued)
	zed := Agent{ID: "fa_1", Name: "Zed", CardsAtOnce: 2}
	busy := a.busyWith(testWS, shared, zed, a.store.openClaims(testWS)[zed.address()])
	c.Waits, c.WaitsFor = waitsWords([]busyAgent{busy}), []busyAgent{busy}
	require.Contains(t, c.Waits, "on Checkout")
	assert.Equal(t, "Zed busy with #"+cardNo(own), outgoing{}.wireCard(c, nil).Waits)

	busy.Did = "Plan"
	c.Waits, c.WaitsFor = waitsWords([]busyAgent{busy}), []busyAgent{busy}
	assert.Equal(t, "waits for Zed, who did Plan, busy with #"+cardNo(own), outgoing{}.wireCard(c, nil).Waits)
}

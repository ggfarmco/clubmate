package main_test

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const passesOnlySecond = `n=$(cat '%[1]s' 2>/dev/null || echo 0); echo $((n+1)) > '%[1]s'
[ "$n" = 1 ] && exit 0
printf -- '--- FAIL: TestX (0.00s)\n    x_test.go:7: cause of X\nFAIL\nFAIL\tm/x\t0.1s\n'
seq 40
exit 1
`

func TestFlakyTestIsNamedAfterAPluginRestart(t *testing.T) {
	t.Parallel()
	repo, feat := testedWorktree(t, fmt.Sprintf(passesOnlySecond, filepath.Join(t.TempDir(), "runs")))
	h, id := openAgents(t, repo)
	test := func() error { return agentCommand(t, h, id, "git.test", map[string]string{"path": feat}, nil) }

	first := test()
	require.ErrorContains(t, first, "Failed tests: TestX (m/x).")
	require.ErrorContains(t, first, "x_test.go:7: cause of X")
	assert.NotContains(t, first.Error(), "then passed")
	require.NoError(t, test())

	require.NoError(t, h.Sup.Restart("git"))
	testutil.Eventually(t, func() bool {
		return h.PluginCall(t, "agents", "command.run", map[string]any{"id": "git.worktree-index", "workspaceId": id}) == nil
	}, readyWait)
	write(t, filepath.Join(feat, "b.go"), "three\n")
	git(t, feat, "commit", "-qam", "three")

	require.ErrorContains(t, test(), "TestX (m/x) failed and then passed on the same code on 1 tree in the last 14 days.")
}

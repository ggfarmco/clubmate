package hookrun_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"

	"clubmate/plugins/internal/hookrun"
)

func TestRunKillsProcessGroupOnTimeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	res, err := hookrun.Run(t.Context(), hookrun.Spec{Dir: dir, Name: "slow.sh", Data: []byte("echo $$ > pid\nsleep 30 & sleep 30\n"), Timeout: 200 * time.Millisecond})
	require.NoError(t, err)
	assert.True(t, res.TimedOut)
	assert.NotZero(t, res.ExitCode)
	pid, err := os.ReadFile(pidFile)
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		out, _ := exec.Command("pgrep", "-g", strings.TrimSpace(string(pid))).Output()
		return strings.TrimSpace(string(out)) == ""
	}, testutil.Timeout(5*time.Second))
}

func TestRunKeepsOutputTail(t *testing.T) {
	t.Parallel()
	res, err := hookrun.Run(t.Context(), hookrun.Spec{Dir: t.TempDir(), Name: "loud.sh", Data: []byte("head -c 10240 /dev/zero | tr '\\0' a\necho END\nexit 3\n")})
	require.NoError(t, err)
	assert.Equal(t, 3, res.ExitCode)
	assert.False(t, res.TimedOut)
	assert.LessOrEqual(t, len(res.Tail), hookrun.TailBytes)
	assert.Greater(t, len(res.Tail), hookrun.TailBytes-8)
	assert.True(t, strings.HasSuffix(res.Tail, "END"))
	assert.False(t, res.Ended.Before(res.Started))
}

func TestEnvDropsClubmateAddsHook(t *testing.T) {
	t.Parallel()
	env := hookrun.Env([]string{"PATH=/bin", "CLUBMATE_AGENT_SESSION=agt_1"}, map[string]string{"CLUBMATE_HOOK_EVENT": "turn-ended"})
	assert.ElementsMatch(t, []string{"PATH=/bin", "CLUBMATE_HOOK_EVENT=turn-ended"}, env)
}

func TestRunGivesStdinAndKeepsStdoutApart(t *testing.T) {
	t.Setenv("DUMMY_TOKEN", "dummy")
	res, err := hookrun.Run(t.Context(), hookrun.Spec{
		Dir: t.TempDir(), Name: "decide.sh", Data: []byte("read line\necho \"$line${DUMMY_TOKEN-gone} and more\"\necho note >&2\n"),
		Stdin: []byte("hello "), DropEnv: []string{"DUMMY_TOKEN"}, MaxStdout: 9,
	})
	require.NoError(t, err)
	assert.Equal(t, "hellogone", string(res.Stdout))
	assert.Equal(t, "note", res.Tail)
}

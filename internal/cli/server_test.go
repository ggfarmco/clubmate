package cli

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAgentsNeverManageTheServer(t *testing.T) {
	t.Setenv(agentSessionEnv, "agt_test")
	for _, cmd := range (&app{out: io.Discard}).serverCmd().Commands() {
		root := NewRoot(io.Discard, io.Discard)
		args := []string{"server", cmd.Name()}
		if cmd.Args(cmd, nil) != nil {
			args = append(args, "x")
		}
		root.SetArgs(args)
		require.ErrorIs(t, root.Execute(), errServerOwner, cmd.Name())
	}
}

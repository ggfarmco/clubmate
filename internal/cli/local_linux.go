package cli

import (
	"errors"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"clubmate/internal/paths"
)

// useLoginRuntime finds the socket of the service from a shell that su or cron
// opened: only a real login sets the variable.
func useLoginRuntime() {
	dir := "/run/user/" + strconv.Itoa(os.Getuid())
	if os.Getenv("XDG_RUNTIME_DIR") == "" && paths.CheckPrivate(dir) == nil {
		_ = os.Setenv("XDG_RUNTIME_DIR", dir)
	}
}

func lockSecretRun(string) (*os.File, error) {
	return nil, errors.New("secret runs are unavailable on Linux")
}
func (*app) holdCmd() *cobra.Command {
	return &cobra.Command{Use: "hold", Hidden: true, RunE: func(*cobra.Command, []string) error { return errors.New("terminal hold is local to Mac") }}
}

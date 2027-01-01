package cli

import (
	"context"
	"errors"
	"time"

	"github.com/spf13/cobra"

	"clubmate/internal/core"
	"clubmate/internal/paths"
)

func (a *app) serverInstallCmd() *cobra.Command {
	return &cobra.Command{Use: "install", Short: "Install the service (Linux only)", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		return errors.New("a Mac needs no installation: the core starts at sign-in while access for other devices is on")
	}}
}

func (a *app) serverStart(ctx context.Context) error { return a.runCore(ctx, "start") }
func (a *app) serverStop(ctx context.Context) error  { return a.runCore(ctx, "stop") }

func (a *app) runCore(ctx context.Context, action string) error {
	cmd := a.coreCmd()
	cmd.SetArgs([]string{action})
	return cmd.ExecuteContext(ctx)
}

// serverZone is the zone of the Mac: its core has no settings of its own.
func serverZone() *time.Location { return time.Local }

func (a *app) serviceState(context.Context) string {
	dirs, err := paths.Resolve()
	if err != nil {
		return err.Error()
	}
	bin, err := coreBinaryPath()
	if err != nil {
		return err.Error()
	}
	if s, err := core.NewAutostart(bin, dirs); err == nil && s.Installed() {
		return "starts at sign-in (" + s.Name + ")"
	}
	return "starts with the app only"
}

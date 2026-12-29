package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"syscall"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"clubmate/internal/paths"
	"clubmate/internal/rpc"
)

type ExitError struct {
	Code int
}

func (e *ExitError) Error() string {
	return "exit status " + strconv.Itoa(e.Code)
}

type app struct {
	out    io.Writer
	asJSON bool
	launch func(ctx context.Context, workspaceID string) error
}

func NewRoot(stdout, stderr io.Writer) *cobra.Command {
	return newRoot(stdout, stderr, launchApp)
}

func newRoot(stdout, stderr io.Writer, launch func(ctx context.Context, workspaceID string) error) *cobra.Command {
	a := &app{out: stdout, launch: launch}
	root := &cobra.Command{
		Use:           "clubmate [folder...]",
		Short:         "Open folders in Clubmate, or manage its core, workspaces and sessions",
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			for _, arg := range args {
				if !allDirs([]string{arg}) {
					return fmt.Errorf("unknown command or folder %q", arg)
				}
			}
			if err := a.ensureCore(cmd.Context()); err != nil {
				return err
			}
			return a.openFolders(cmd.Context(), args)
		},
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.PersistentFlags().BoolVar(&a.asJSON, "json", false, "print raw result as JSON")
	root.AddCommand(a.serverCmd(), a.workspaceCmd(), a.sessionCmd(), a.processCmd(), a.attachCmd(), a.busCmd(), a.pluginCmd(), a.uiCmd(), a.commandCmd(), a.agentCmd(), a.openCmd(), a.editorCmd(), a.holdCmd(), a.addCmd(), a.mcpCmd(), a.coreCmd(), a.diagnosticsCmd(), a.debugCmd(), a.notifyCmd(), a.slotCmd(), a.secretsCmd(), a.versionCmd())
	return root
}

func Execute() int {
	useLoginRuntime()
	root := NewRoot(os.Stdout, os.Stderr)
	err := root.Execute()
	if err == nil {
		return 0
	}
	var exit *ExitError
	if errors.As(err, &exit) {
		return exit.Code
	}
	fmt.Fprintln(os.Stderr, err)
	return 1
}

func (a *app) call(ctx context.Context, method string, params, result any) error {
	c, err := a.dial(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Call(ctx, method, params, result)
}

func (a *app) idCmd(use, short, method, done string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res struct{}
			if err := a.call(cmd.Context(), method, map[string]string{"id": args[0]}, &res); err != nil {
				return err
			}
			return a.render(res, func(w io.Writer) { fmt.Fprintln(w, done, args[0]) })
		},
	}
}

func (a *app) dial(ctx context.Context) (*rpc.Client, error) {
	dirs, err := paths.Resolve()
	if err != nil {
		return nil, err
	}
	socket := dirs.CoreSocket()
	err = dirs.CheckRuntime()
	var c *rpc.Client
	if err == nil {
		c, err = rpc.Dial(ctx, socket)
	}
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) {
			return nil, fmt.Errorf("%w (socket %s)", errCoreNotRunning, socket)
		}
		return nil, err
	}
	if err := c.SignIn(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (a *app) render(v any, human func(w io.Writer)) error {
	if a.asJSON {
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	human(a.out)
	return nil
}

func table(out io.Writer, rows func(w *tabwriter.Writer)) {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	rows(w)
	w.Flush()
}

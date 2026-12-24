package cli

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"clubmate/internal/editorbridge"
	"clubmate/internal/rpc"
)

type editorCore struct {
	*rpc.Client
}

func (a *app) editorCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "editor",
		Short:  "Connect an editor to Clubmate (the editor starts this and talks to it on stdin and stdout)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			signal.Ignore(syscall.SIGHUP, syscall.SIGINT)
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM)
			defer stop()
			editorbridge.Serve(ctx, stdio{Reader: os.Stdin, Writer: a.out}, os.Getenv(sessionEnv), a.dialEditor)
			return nil
		},
	}
}

func (a *app) dialEditor(ctx context.Context) (editorbridge.Core, error) {
	c, err := a.dial(ctx)
	if err != nil {
		return nil, err
	}
	return editorCore{Client: c}, nil
}

func (c editorCore) Run(ctx context.Context, command string, args, result any) error {
	params := commandParams(command, "")
	params["args"] = args
	return c.Call(ctx, "command.run", params, result)
}

type stdio struct {
	io.Reader
	io.Writer
}

func (stdio) Close() error {
	return os.Stdin.Close()
}

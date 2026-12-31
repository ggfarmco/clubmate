package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/spf13/cobra"

	"clubmate/internal/buildinfo"
	"clubmate/internal/mcp"
	"clubmate/pkg/contract"
)

const mcpPoll = time.Minute

func (a *app) mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Serve the command registry to agents over MCP (stdio)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			tools, limited := contract.MCPToolsFromEnv()
			srv := &mcp.Server{
				Dial:      a.mcpDial,
				Version:   buildinfo.String(),
				Workspace: contract.WorkspaceFromEnv(),
				Log:       cmd.ErrOrStderr(),
				Poll:      mcpPoll,
				Caller:    os.Getenv(agentSessionEnv),
				Terminal:  os.Getenv(sessionEnv),
				Tools:     tools,
				Limited:   limited,
			}
			return srv.Serve(cmd.Context(), cmd.InOrStdin(), a.out)
		},
	}
}

func (a *app) mcpDial(ctx context.Context) (mcp.Core, error) {
	c, err := a.dial(ctx)
	if errors.Is(err, errCoreNotRunning) || errors.Is(err, fs.ErrNotExist) {
		return nil, mcp.ErrNoCore
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

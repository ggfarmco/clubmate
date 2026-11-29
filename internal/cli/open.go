package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"clubmate/pkg/contract"
)

const openCapability = "editor.open"

func (a *app) openCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "open <file>[:line] | <dir>...",
		Short: "Open a file in the workspace's editor, or folders as a workspace",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if allDirs(args) {
				if err := a.ensureCore(cmd.Context()); err != nil {
					return err
				}
				return a.openFolders(cmd.Context(), args)
			}
			if len(args) > 1 {
				return errors.New("pass one file, or only folders")
			}
			file, line := splitLine(args[0])
			path, err := filepath.Abs(file)
			if err != nil {
				return fmt.Errorf("resolve %s: %w", file, err)
			}
			values := map[string]any{"path": path}
			if line > 0 {
				values["line"] = line
			}
			params := commandParams(openCapability, workspaceID)
			params["args"] = values
			return a.callAndPrint(cmd.Context(), "command.run", params)
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "workspace id (default $"+contract.WorkspaceEnv+")")
	return cmd
}

func allDirs(args []string) bool {
	for _, arg := range args {
		if info, err := os.Stat(arg); err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

func splitLine(arg string) (string, int) {
	file, line, ok := cutNumber(arg)
	if !ok {
		return arg, 0
	}
	if inner, first, ok := cutNumber(file); ok {
		return inner, first
	}
	return file, line
}

func cutNumber(s string) (string, int, bool) {
	i := strings.LastIndexByte(s, ':')
	if i <= 0 || i == len(s)-1 || strings.Trim(s[i+1:], "0123456789") != "" {
		return s, 0, false
	}
	n, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return s, 0, false
	}
	return s[:i], n, true
}

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"clubmate/internal/buildinfo"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
)

const (
	idPrefix         = "prj_"
	lastOpenedLayout = "2006-01-02 15:04"
)

var errRemoveNeedsYes = errors.New("removing a workspace stops all its processes; pass --yes to confirm")

func (a *app) workspaceCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "workspace", Short: "Manage workspaces"}
	cmd.AddCommand(
		a.workspaceListCmd(),
		a.workspaceOpenCmd(),
		a.workspaceHomeCmd(),
		a.workspaceCreateCmd(),
		a.workspaceRenameCmd(),
		a.workspaceAddFolderCmd(),
		a.workspaceRemoveCmd(),
	)
	return cmd
}

func (a *app) workspaceListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List workspaces, most recently opened first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var list []workspace.Workspace
			if err := a.call(cmd.Context(), "workspace.list", struct{}{}, &list); err != nil {
				return err
			}
			return a.render(list, func(w io.Writer) {
				table(w, func(tw *tabwriter.Writer) {
					fmt.Fprintln(tw, "ID\tNAME\tLAST OPENED\tFOLDERS")
					for _, p := range list {
						fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.ID, p.Name, lastOpened(p), strings.Join(p.Paths(), ","))
					}
				})
			})
		},
	}
}

func (a *app) workspaceOpenCmd() *cobra.Command {
	var id string
	cmd := &cobra.Command{
		Use:   "open <dir>... | --id <id>",
		Short: "Open folders as a workspace, or an existing workspace by id, in the app",
		RunE: func(cmd *cobra.Command, args []string) error {
			if id != "" {
				if len(args) > 0 {
					return errors.New("pass either folders or --id, not both")
				}
				return a.openByID(cmd.Context(), id)
			}
			if len(args) == 0 {
				return errors.New("pass at least one folder or --id")
			}
			return a.openFolders(cmd.Context(), args)
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "workspace id")
	return cmd
}

func (a *app) workspaceHomeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "home",
		Short: "Open the home workspace rooted at ~ in the app",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var res struct {
				ID      string `json:"id"`
				Clients int    `json:"clients"`
			}
			if err := a.call(cmd.Context(), "workspace.home", struct{}{}, &res); err != nil {
				return err
			}
			if err := a.launchWithoutClients(cmd.Context(), res.Clients, res.ID); err != nil {
				return err
			}
			return a.render(res, func(w io.Writer) { fmt.Fprintln(w, res.ID) })
		},
	}
}

func (a *app) workspaceCreateCmd() *cobra.Command {
	var repos []string
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a named workspace",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var p workspace.Workspace
			params := map[string]any{"name": args[0], "repos": repos}
			if err := a.call(cmd.Context(), "workspace.create", params, &p); err != nil {
				return err
			}
			return a.render(p, func(w io.Writer) { fmt.Fprintln(w, p.ID) })
		},
	}
	cmd.Flags().StringArrayVar(&repos, "repo", nil, "folder path (repeatable)")
	return cmd
}

func (a *app) workspaceRenameCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <id> <name>",
		Short: "Rename a workspace",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var p workspace.Workspace
			if err := a.call(cmd.Context(), "workspace.rename", map[string]string{"id": args[0], "name": args[1]}, &p); err != nil {
				return err
			}
			return a.render(p, func(w io.Writer) { fmt.Fprintln(w, p.Name) })
		},
	}
}

func (a *app) workspaceAddFolderCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "add-folder <id> <dir>",
		Aliases: []string{"add-repo"},
		Short:   "Add a folder to a workspace",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.addFolders(cmd.Context(), cmd.ErrOrStderr(), args[0], args[1:])
		},
	}
}

func (a *app) addCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "add [dir...]",
		Short: "Add folders (default .) to the current workspace",
		RunE: func(cmd *cobra.Command, args []string) error {
			if workspaceID == "" {
				workspaceID = contract.WorkspaceFromEnv()
			}
			if workspaceID == "" {
				return fmt.Errorf("%w: run inside a Clubmate terminal or pass --workspace", errNoWorkspace)
			}
			if len(args) == 0 {
				args = []string{"."}
			}
			return a.addFolders(cmd.Context(), cmd.ErrOrStderr(), workspaceID, args)
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "workspace id (default $"+contract.WorkspaceEnv+")")
	return cmd
}

func (a *app) addFolders(ctx context.Context, stderr io.Writer, id string, dirs []string) error {
	folders := make([]string, 0, len(dirs))
	for _, d := range dirs {
		dir, err := filepath.Abs(d)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", d, err)
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("%s is not a folder", d)
		}
		folders = append(folders, workspace.CanonicalPath(dir))
	}
	var p workspace.Workspace
	if err := a.call(ctx, "workspace.get", map[string]string{"id": id}, &p); err != nil {
		return err
	}
	have := workspace.CanonicalPaths(p.Paths())
	for _, dir := range workspace.CanonicalPaths(folders) {
		if slices.Contains(have, dir) {
			fmt.Fprintln(stderr, "already in the workspace:", dir)
			continue
		}
		if err := a.call(ctx, "workspace.folder.add", map[string]string{"id": id, "path": dir}, &p); err != nil {
			return err
		}
	}
	return a.render(p, func(w io.Writer) { fmt.Fprintln(w, strings.Join(p.Paths(), "\n")) })
}

func (a *app) workspaceRemoveCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "remove <id>",
		Aliases: []string{"delete"},
		Short:   "Remove a workspace and stop its processes",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yes {
				return errRemoveNeedsYes
			}
			var res struct{}
			if err := a.call(cmd.Context(), "workspace.delete", map[string]string{"id": args[0]}, &res); err != nil {
				return err
			}
			return a.render(res, func(w io.Writer) { fmt.Fprintln(w, "removed", args[0]) })
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm stopping the workspace's processes")
	return cmd
}

func (a *app) openByID(ctx context.Context, id string) error {
	var res struct {
		Clients int `json:"clients"`
	}
	if err := a.call(ctx, "workspace.show", map[string]string{"id": id}, &res); err != nil {
		return err
	}
	if err := a.launchWithoutClients(ctx, res.Clients, id); err != nil {
		return err
	}
	return a.render(res, func(w io.Writer) { fmt.Fprintln(w, "opened", id) })
}

func (a *app) openFolders(ctx context.Context, args []string) error {
	folders, err := absPaths(args)
	if err != nil {
		return err
	}
	var res struct {
		ID      string `json:"id"`
		Created bool   `json:"created"`
		Clients int    `json:"clients"`
	}
	if err := a.call(ctx, "workspace.open", map[string]any{"folders": folders}, &res); err != nil {
		return err
	}
	if err := a.launchWithoutClients(ctx, res.Clients, res.ID); err != nil {
		return err
	}
	return a.render(res, func(w io.Writer) { fmt.Fprintln(w, res.ID) })
}

func (a *app) launchWithoutClients(ctx context.Context, clients int, id string) error {
	if clients > 0 || runtime.GOOS == "linux" || os.Getenv("CLUBMATE_TEST_MODE") != "" {
		return nil
	}
	return a.launch(ctx, id)
}

func absPaths(paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if looksLikeID(p) {
			return nil, fmt.Errorf("%s is not a folder; to open a workspace by id use --id %s", p, p)
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, fmt.Errorf("resolve %s: %w", p, err)
		}
		out = append(out, abs)
	}
	return out, nil
}

func looksLikeID(arg string) bool {
	if !strings.HasPrefix(arg, idPrefix) {
		return false
	}
	info, err := os.Stat(arg)
	return err != nil || !info.IsDir()
}

func lastOpened(p workspace.Workspace) string {
	if p.LastOpenedAt == nil {
		return "-"
	}
	return p.LastOpenedAt.Format(lastOpenedLayout)
}

func appBundleID() string {
	if buildinfo.Flavor == "release" {
		return "com.clubmate.app"
	}
	return "com.clubmate.app.dev"
}

func launchApp(ctx context.Context, workspaceID string) error {
	out, err := exec.CommandContext(ctx, "open", "-b", appBundleID(), "--args", "--open-workspace", workspaceID).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launch app: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

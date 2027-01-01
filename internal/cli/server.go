package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"clubmate/internal/workspace"
	"clubmate/pkg/cmdid"
)

var (
	errServerOwner = errors.New("only the owner runs this, outside an agent session")
	errResetYes    = errors.New("this computer becomes a new one: its name, colour and port start again, and every phone and Mac must pair again; pass --yes to confirm")
)

// serverAccess is the part of remote.status that a terminal shows.
type serverAccess struct {
	Enabled bool     `json:"enabled"`
	Port    int      `json:"port"`
	Hosts   []string `json:"hosts"`
	Error   string   `json:"error"`
	HTTPS   string   `json:"https"`
	Tunnel  struct {
		State  string `json:"state"`
		Detail string `json:"detail"`
	} `json:"tunnel"`
	Tailnet struct {
		State string `json:"state"`
	} `json:"tailnet"`
	Access struct {
		State  string `json:"state"`
		Detail string `json:"detail"`
	} `json:"access"`
}

type serverStatus struct {
	Service string        `json:"service"`
	Core    *pingInfo     `json:"core"`
	Remote  *serverAccess `json:"remote"`
}

type serverLink struct {
	Link      string `json:"link"`
	ExpiresAt string `json:"expiresAt"`
}

func (a *app) serverCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "server",
		Short: "Install and manage the workspace service of this computer, and who connects to it",
		PersistentPreRunE: func(*cobra.Command, []string) error {
			if os.Getenv(agentSessionEnv) != "" {
				return errServerOwner
			}
			return nil
		},
	}
	action := func(use, short string, run func(ctx context.Context) error) *cobra.Command {
		return &cobra.Command{Use: use, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return run(cmd.Context()) }}
	}
	root.AddCommand(
		a.serverInstallCmd(),
		a.serverInitCmd(),
		action("start", "Start the service", a.serverStart),
		action("stop", "Stop the service until the next start of the computer", a.serverStop),
		action("status", "Show the service and the access from other devices", a.serverStatus),
		action("verify", "Check again that this is the computer the devices were paired with", func(ctx context.Context) error {
			if err := a.remote(ctx, cmdid.RemoteVerify, nil); err != nil {
				return err
			}
			return a.serverStatus(ctx)
		}),
		action("recover", "Show the code for a phone that must confirm this computer, or that lost its key", func(ctx context.Context) error {
			return a.showLink(ctx, cmdid.RemoteRecover, "Scan this code on the phone, in the entry of this computer. It gives no rights by itself.")
		}),
		a.serverResetCmd(),
		action("invite", "Turn access on and make a private link for one new device of yours", func(ctx context.Context) error {
			return a.showLink(ctx, cmdid.RemoteInvite, ownerWarning)
		}),
		action("cancel-invite", "End the open link", func(ctx context.Context) error {
			return a.remote(ctx, cmdid.RemoteCancelInvite, nil)
		}),
		action("replace", "Make a private link for a device that is paired already", func(ctx context.Context) error {
			return a.showLink(ctx, cmdid.RemoteReplace, ownerWarning)
		}),
	)
	return root
}

const ownerWarning = "Keep this link private. The first device that opens it, also from a copy, gets all your rights on this computer."

func (a *app) serverResetCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Set up as a new computer, when this one is a copy or its key is lost; its name, colour and port start again",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !yes {
				return errResetYes
			}
			if err := a.remote(cmd.Context(), cmdid.RemoteReset, nil); err != nil {
				return err
			}
			return a.serverStatus(cmd.Context())
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm that every device pairs again")
	return cmd
}

func (a *app) remote(ctx context.Context, id string, out any) error {
	return a.call(ctx, "command.run", commandParams(id, ""), out)
}

func (a *app) showLink(ctx context.Context, id, note string) error {
	var res serverLink
	if err := a.remote(ctx, id, &res); err != nil {
		return err
	}
	return a.render(res, func(w io.Writer) {
		fmt.Fprintln(w, note)
		if at, err := time.Parse(time.RFC3339, res.ExpiresAt); err == nil {
			fmt.Fprintf(w, "It works once, until %s.\n", at.In(serverZone()).Format("15:04:05"))
		}
		fmt.Fprintf(w, "\n%s\n", res.Link)
		drawQR(ctx, w, res.Link)
	})
}

// drawQR uses qrencode when it is there. The link goes through stdin: a command line is visible to others.
func drawQR(ctx context.Context, w io.Writer, link string) {
	bin, err := exec.LookPath("qrencode")
	if err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, bin, "-t", "UTF8", "-m", "2")
	cmd.Stdin = strings.NewReader(link)
	if out, err := cmd.Output(); err == nil {
		fmt.Fprintf(w, "\n%s", out)
	}
}

func (a *app) serverStatus(ctx context.Context) error {
	st := serverStatus{Service: a.serviceState(ctx)}
	info, err := a.ping(ctx)
	if err != nil && !errors.Is(err, errCoreNotRunning) {
		return err
	}
	var problem error
	if err == nil {
		st.Core, st.Remote = &info, &serverAccess{}
		if problem = a.remote(ctx, cmdid.RemoteStatus, st.Remote); problem != nil {
			st.Remote = nil
		}
	}
	if err := a.render(st, func(w io.Writer) { table(w, st.write) }); err != nil {
		return err
	}
	if st.Core == nil {
		return &ExitError{Code: exitNotUp}
	}
	return problem
}

func (st serverStatus) write(w *tabwriter.Writer) {
	fmt.Fprintf(w, "service\t%s\n", st.Service)
	if st.Core == nil {
		fmt.Fprintln(w, "core\tnot running")
		return
	}
	fmt.Fprintf(w, "core\trunning, pid %d, version %s\n", st.Core.PID, st.Core.Version)
	r := st.Remote
	if r == nil {
		return
	}
	fmt.Fprintf(w, "access\t%s\n", r.line())
	for _, host := range r.Hosts {
		fmt.Fprintf(w, "address\t%s port %d\n", host, r.Port)
	}
	if r.HTTPS != "" {
		fmt.Fprintf(w, "address\t%s\n", r.HTTPS)
	}
	if r.Tunnel.State != "" && r.Tunnel.State != "off" {
		fmt.Fprintf(w, "relay\t%s\n", cmp.Or(r.Tunnel.Detail, r.Tunnel.State))
	}
}

func (r serverAccess) line() string {
	next := map[string]string{"phone": "recover", "denied": "reset", "nokey": "reset", "retry": "verify"}[r.Access.State]
	switch {
	case next != "":
		return fmt.Sprintf("closed: %s (clubmate server %s)", cmp.Or(r.Access.Detail, r.Access.State), next)
	case r.Access.State == "waiting":
		return "waits for a phone to confirm this computer"
	case !r.Enabled && r.Error != "":
		return "off, and not ready: " + r.Error
	case !r.Enabled:
		return "off (clubmate server invite turns it on)"
	case r.HTTPS != "" && r.Tailnet.State == "off":
		return "on" // The owner has another address, so a computer with no Tailscale has no fault.
	case r.Error != "":
		return "on, but: " + r.Error
	}
	return "on"
}

func (a *app) serverInitCmd() *cobra.Command {
	var clone string
	cmd := &cobra.Command{
		Use:   "init <folder>",
		Short: "Start a workspace here from clean git: a new repository, a clone, or a clean checkout",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := a.ping(cmd.Context()); err != nil {
				return err
			}
			dir, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			if err := cleanRepo(cmd.Context(), cmd.ErrOrStderr(), dir, clone); err != nil {
				return err
			}
			return a.openFolders(cmd.Context(), []string{dir})
		},
	}
	cmd.Flags().StringVar(&clone, "clone", "", "address of the repository to clone")
	return cmd
}

// cleanRepo leaves dir as a repository with a commit and no open changes. It never touches files that are there.
func cleanRepo(ctx context.Context, progress io.Writer, dir, clone string) error {
	git := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && len(exit.Stderr) > 0 {
			err = errors.New(strings.TrimSpace(string(exit.Stderr)))
		}
		return strings.TrimSpace(string(out)), err
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(entries) > 0 {
		if clone != "" {
			return fmt.Errorf("%s is not empty, so nothing is cloned into it", dir)
		}
		top, err := git("rev-parse", "--show-toplevel")
		if err != nil || workspace.CanonicalPath(top) != workspace.CanonicalPath(dir) {
			return fmt.Errorf("%s has files and is not the top of a git repository", dir)
		}
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, key := range []string{"user.name", "user.email"} {
		if v, _ := git("config", key); v == "" {
			return fmt.Errorf("git does not know who commits here: git config --global %s <value>", key)
		}
	}
	switch {
	case clone != "":
		c := exec.CommandContext(ctx, "git", "clone", "--", clone, dir)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, progress, progress
		err = c.Run()
	case len(entries) == 0:
		if _, err = git("init", "-q", "-b", "main"); err == nil {
			_, err = git("commit", "-q", "--allow-empty", "-m", "Start")
		}
	}
	if err != nil {
		return fmt.Errorf("prepare %s: %w", dir, err)
	}
	if _, err := git("rev-parse", "--verify", "-q", "HEAD"); err != nil {
		return fmt.Errorf("%s has no commit yet", dir)
	}
	changes, err := git("status", "--porcelain")
	if err != nil {
		return err
	}
	if changes != "" {
		return fmt.Errorf("%s has changes that are not committed; commit them first:\n%s", dir, changes)
	}
	return nil
}

package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"

	"clubmate/internal/core"
	"clubmate/internal/paths"
	"clubmate/internal/proc"
	"clubmate/internal/rpc"
)

const (
	coreBinary    = "clubmate-core"
	exitNotUp     = 3
	pollInterval  = 50 * time.Millisecond
	pingTimeout   = time.Second
	coreStartWait = 15 * time.Second
	silentAfter   = 5 * time.Second
	termWait      = 2 * time.Second
)

var errCoreNotRunning = errors.New("clubmate-core is not running")

type pingInfo struct {
	Version string `json:"version"`
	PID     int    `json:"pid"`
}

func (a *app) coreCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "core", Short: "Manage the clubmate core"}
	cmd.AddCommand(a.coreStatusCmd(), a.coreStartCmd(), a.coreStopCmd())
	return cmd
}

func (a *app) coreStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show whether the core is running",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			info, err := a.ping(cmd.Context())
			if err != nil {
				return a.notRunning(err)
			}
			fmt.Fprintf(a.out, "running pid=%d version=%s\n", info.PID, info.Version)
			return nil
		},
	}
}

func (a *app) coreStartCmd() *cobra.Command {
	var wait time.Duration
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start the core in the background",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := a.ping(cmd.Context())
			if err == nil {
				fmt.Fprintln(a.out, "already running")
				return nil
			}
			if !errors.Is(err, errCoreNotRunning) {
				return err
			}
			dirs, err := paths.Resolve()
			if err != nil {
				return err
			}
			if err := startCore(cmd.Context(), dirs); err != nil {
				return err
			}
			info, ok := a.waitUp(cmd.Context(), wait)
			if !ok {
				return fmt.Errorf("core did not start; see %s", dirs.CoreLog())
			}
			fmt.Fprintf(a.out, "started pid=%d\n", info.PID)
			return nil
		},
	}
	cmd.Flags().DurationVar(&wait, "wait", coreStartWait, "how long to wait for the core")
	return cmd
}

func (a *app) ensureCore(ctx context.Context) error {
	_, err := a.ping(ctx)
	if !errors.Is(err, errCoreNotRunning) {
		return err
	}
	dirs, err := paths.Resolve()
	if err != nil {
		return err
	}
	if err := startCore(ctx, dirs); err != nil {
		return err
	}
	if _, ok := a.waitUp(ctx, coreStartWait); !ok {
		return fmt.Errorf("core did not start; see %s", dirs.CoreLog())
	}
	return nil
}

func (a *app) coreStopCmd() *cobra.Command {
	var (
		wait     time.Duration
		ifSilent bool
	)
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the core",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if ifSilent {
				return a.stopSilentCore(cmd.Context(), wait)
			}
			info, err := a.ping(cmd.Context())
			if err != nil {
				return a.notRunning(err)
			}
			if err := a.call(cmd.Context(), "core.shutdown", struct{}{}, nil); err != nil {
				return err
			}
			if !waitExit(cmd.Context(), wait, info.PID) {
				return errors.New("core did not stop in time")
			}
			fmt.Fprintln(a.out, "stopped")
			return nil
		},
	}
	cmd.Flags().DurationVar(&wait, "wait", 20*time.Second, "how long to wait for the core to exit")
	cmd.Flags().BoolVar(&ifSilent, "if-silent", false, "kill the core only when it does not answer for 5 s; a core that answers keeps running")
	return cmd
}

func (a *app) stopSilentCore(ctx context.Context, wait time.Duration) error {
	_, err := a.pingWithin(ctx, silentAfter)
	switch {
	case err == nil:
		fmt.Fprintln(a.out, "the core answers; not stopped")
		return nil
	case !errors.Is(err, context.DeadlineExceeded):
		return a.notRunning(err)
	}
	if err := killSilentCore(ctx, wait); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "stopped")
	return nil
}

func killSilentCore(ctx context.Context, wait time.Duration) error {
	dirs, err := paths.Resolve()
	if err != nil {
		return err
	}
	if err := dirs.CheckRuntime(); err != nil {
		return err
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", dirs.CoreSocket())
	if err != nil {
		return err
	}
	defer c.Close()
	pid := rpc.PeerPID(c)
	if exe, ok := proc.Executable(pid); !ok || filepath.Base(exe) != coreBinary {
		return fmt.Errorf("process %d on the core's socket is not %s", pid, coreBinary)
	}
	for _, step := range []struct {
		signal unix.Signal
		wait   time.Duration
	}{{unix.SIGTERM, termWait}, {unix.SIGKILL, wait}} {
		if err := unix.Kill(pid, step.signal); err != nil && !errors.Is(err, unix.ESRCH) {
			return fmt.Errorf("stop core %d: %w", pid, err)
		}
		if waitExit(ctx, step.wait, pid) {
			return nil
		}
	}
	return errors.New("core did not stop in time")
}

func (a *app) notRunning(err error) error {
	if !errors.Is(err, errCoreNotRunning) {
		return err
	}
	fmt.Fprintln(a.out, "not running")
	return &ExitError{Code: exitNotUp}
}

func (a *app) ping(ctx context.Context) (pingInfo, error) {
	return a.pingWithin(ctx, pingTimeout)
}

func (a *app) pingWithin(ctx context.Context, limit time.Duration) (pingInfo, error) {
	var info pingInfo
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	err := a.call(ctx, "core.ping", struct{}{}, &info)
	return info, err
}

func (a *app) waitUp(ctx context.Context, wait time.Duration) (pingInfo, bool) {
	var info pingInfo
	ok := poll(ctx, wait, func(ctx context.Context) bool {
		var err error
		info, err = a.ping(ctx)
		return err == nil
	})
	return info, ok
}

func waitExit(ctx context.Context, wait time.Duration, pid int) bool {
	return poll(ctx, wait, func(context.Context) bool {
		return errors.Is(unix.Kill(pid, 0), unix.ESRCH)
	})
}

func poll(ctx context.Context, wait time.Duration, done func(context.Context) bool) bool {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if done(ctx) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}

// startCore leaves the start to the system service when this computer has one, so
// that no second core runs beside it. On a Mac the app still gets a core when launchd refuses.
func startCore(ctx context.Context, dirs paths.Dirs) error {
	bin, err := coreBinaryPath()
	if err != nil {
		return err
	}
	service, err := core.NewAutostart(bin, dirs)
	if err != nil && !errors.Is(err, core.ErrNoAutostart) {
		return err
	}
	if err == nil && service.Installed() {
		if err = service.Start(ctx); err == nil || runtime.GOOS == "linux" {
			return err
		}
		fmt.Fprintln(os.Stderr, "launchd did not start the core, starting it directly:", err)
	}
	return spawnCore(dirs)
}

func spawnCore(dirs paths.Dirs) error {
	bin, err := coreBinaryPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dirs.State, 0o700); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	logFile, err := paths.OpenLog(dirs.CoreLog())
	if err != nil {
		return fmt.Errorf("open core log: %w", err)
	}
	defer logFile.Close()
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return fmt.Errorf("open %s: %w", os.DevNull, err)
	}
	defer devNull.Close()
	cmd := exec.Command(bin)
	cmd.Stdin = devNull
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", coreBinary, err)
	}
	return cmd.Process.Release()
}

func coreBinaryPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("executable path: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}
	return filepath.Join(filepath.Dir(exe), coreBinary), nil
}

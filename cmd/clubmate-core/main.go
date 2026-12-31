package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"clubmate/internal/buildinfo"
	"clubmate/internal/bus"
	"clubmate/internal/core"
	"clubmate/internal/diagnostics"
	"clubmate/internal/kv"
	"clubmate/internal/paths"
	"clubmate/internal/plugin"
	"clubmate/internal/proc"
	"clubmate/internal/rpc"
	"clubmate/internal/sdui"
	"clubmate/internal/session"
	"clubmate/internal/shellenv"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
)

const (
	shellEnvTimeout   = 10 * time.Second
	refreshEvery      = 2 * time.Second
	snapshotTTL       = 1500 * time.Millisecond
	pluginStopTimeout = 15 * time.Second
	logTrimEvery      = time.Minute
)

const usage = `usage: clubmate-core [-version] [-service]

Runs the Clubmate core. The app and "clubmate core start" launch it.
With -service (systemd, launchd) a core that runs already is no failure.
`

func main() {
	service, code, start := parseArgs(os.Args[1:], os.Stdout, os.Stderr)
	if !start {
		os.Exit(code)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	err := run(logger)
	if errors.Is(err, paths.ErrCoreRunning) {
		fmt.Fprintln(os.Stderr, "clubmate-core already running")
		if service {
			return // A failure would make the service manager try again and again.
		}
		os.Exit(1)
	}
	if err != nil {
		logger.Error("clubmate-core failed", "err", err)
		os.Exit(1)
	}
}

func parseArgs(args []string, stdout, stderr io.Writer) (service bool, code int, start bool) {
	fs := flag.NewFlagSet("clubmate-core", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	version := fs.Bool("version", false, "print the version and exit")
	fs.BoolVar(&service, "service", false, "a service manager runs the core")
	err := fs.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, usage)
		return service, 0, false
	case err != nil:
		fmt.Fprintf(stderr, "clubmate-core: %v\n%s", err, usage)
		return service, 2, false
	case fs.NArg() > 0:
		fmt.Fprintf(stderr, "clubmate-core: unexpected argument %q\n%s", fs.Arg(0), usage)
		return service, 2, false
	case *version:
		fmt.Fprintln(stdout, buildinfo.String())
		return service, 0, false
	}
	return service, 0, true
}

func run(logger *slog.Logger) error {
	dirs, err := paths.Resolve()
	if err != nil {
		return fmt.Errorf("resolve paths: %w", err)
	}
	if err := dirs.Ensure(); err != nil {
		return fmt.Errorf("ensure dirs: %w", err)
	}
	unlock, err := paths.LockCore(dirs)
	if err != nil {
		return err
	}
	defer unlock()

	applyShellEnv(logger)

	exe, err := coreExecutable()
	if err != nil {
		return err
	}
	hostBin, err := hostBinary(exe)
	if err != nil {
		return err
	}
	store, err := workspace.Open(dirs.DB())
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer store.Close()

	eventBus, err := bus.Open(dirs.BusDB(), bus.WithStateTopics(contract.TopicActivities))
	if err != nil {
		return fmt.Errorf("open bus: %w", err)
	}
	defer eventBus.Close()

	pluginKV, err := kv.Open(dirs.PluginsDB())
	if err != nil {
		return fmt.Errorf("open plugin storage: %w", err)
	}
	defer pluginKV.Close()
	computer, err := core.OpenComputer(context.Background(), pluginKV)
	if err != nil {
		return err
	}

	listener, err := listen(dirs.CoreSocket())
	if err != nil {
		return err
	}
	defer os.Remove(dirs.CoreSocket())

	manifests, discoverErrs := plugin.Discover(plugin.SearchPath(exe, dirs))
	for _, err := range discoverErrs {
		logger.Error("plugin discovery", "err", err)
	}

	var sup *plugin.Supervisor
	tracker := proc.NewTracker(proc.ReadEnv, os.Getpid())
	svc := core.NewService(store, session.NewManager(dirs, hostBin, session.WithPathDir(filepath.Dir(exe))), tracker, proc.Snapshot,
		core.WithBus(eventBus), core.WithLogger(logger), core.WithExcludePIDs(func() []int { return sup.PIDs() }), core.WithSnapshotTTL(snapshotTTL), core.WithProcessList(proc.List))
	var crashDirs []string
	if home, err := os.UserHomeDir(); err == nil {
		crashDirs = diagnostics.CrashDirs(home)
	}
	srv := rpc.NewServer(svc, eventBus, rpc.WithKV(pluginKV), rpc.WithLogger(logger), rpc.WithDirs(dirs), rpc.WithCrashDirs(crashDirs),
		rpc.WithComputer(computer), rpc.WithPluginPIDs(func() []int { return sup.PIDs() }))
	if err := srv.RemoveStaleReports(); err != nil {
		logger.Error("remove stale reports", "err", err)
	}
	control, err := plugin.NewControl(context.Background(), pluginKV, manifests)
	if err != nil {
		return fmt.Errorf("load plugin preferences: %w", err)
	}
	if _, err := svc.EnsureHome(context.Background()); err != nil {
		logger.Error("ensure home workspace", "err", err)
	}
	sup = plugin.NewSupervisor(srv, dirs, logger, plugin.WithBus(eventBus), plugin.WithResourcesDir(filepath.Dir(filepath.Dir(exe))), plugin.WithEnabled(control.StartEnabled))
	router := plugin.NewRouter(sup)
	if err := control.Attach(sup, router); err != nil {
		return err
	}
	srv.SetPluginList(func() any { return sup.Statuses() })
	srv.SetPluginStates(sup.States)
	srv.SetPluginRestart(sup.Restart)
	srv.SetPluginControl(control)
	srv.SetUI(sdui.NewSections(plugin.SectionDefs(manifests)),
		sdui.NewRoutes(plugin.ScreenDefs(manifests)), router)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv.SetShutdown(stop)
	context.AfterFunc(ctx, func() { logger.Info("clubmate-core stopping", "cause", context.Cause(ctx)) })

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		svc.RefreshLoop(ctx, refreshEvery)
	}()
	if auto, err := core.NewAutostart(exe, dirs); err == nil {
		go auto.Follow(ctx, eventBus, pluginKV, logger)
	} else if !errors.Is(err, core.ErrNoAutostart) {
		logger.Error("start of the core with no app", "err", err)
	}
	go trimLogs(ctx, logger, func() []string { return logPaths(dirs, manifests) })

	sup.Start(ctx, manifests)
	logger.Info("clubmate-core listening", "socket", dirs.CoreSocket(), "version", buildinfo.String(), "plugins", len(manifests))
	serveErr := srv.Serve(ctx, listener)
	stop()
	stopPlugins(sup)
	<-loopDone
	logger.Info("clubmate-core stopped")
	return serveErr
}

func logPaths(dirs paths.Dirs, manifests []plugin.Manifest) []string {
	out := []string{dirs.CoreLog()}
	for _, m := range manifests {
		out = append(out, dirs.PluginLog(m.ID))
	}
	return append(out, dirs.SessionLogs()...)
}

func trimLogs(ctx context.Context, logger *slog.Logger, logs func() []string) {
	t := time.NewTicker(logTrimEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, path := range logs() {
			if err := paths.TrimLog(path); err != nil {
				logger.Warn("trim log", "path", path, "err", err)
			}
		}
	}
}

func applyShellEnv(logger *slog.Logger) {
	if os.Getenv("CLUBMATE_SHELL_ENV") == "0" {
		return
	}
	shell := shellenv.LoginShell()
	ctx, cancel := context.WithTimeout(context.Background(), shellEnvTimeout)
	defer cancel()
	base := os.Environ()
	var env []string
	resolved, err := shellenv.Resolve(ctx, shell)
	if err != nil {
		logger.Error("resolve login shell environment", "shell", shell, "err", err)
		env = withHomebrewPath(base)
	} else {
		env = shellenv.Merge(base, resolved)
	}
	if err := shellenv.Apply(env); err != nil {
		logger.Error("apply login shell environment", "err", err)
	}
}

func withHomebrewPath(env []string) []string {
	out := make([]string, 0, len(env)+1)
	found := false
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, "PATH="); ok {
			found = true
			entry = "PATH=" + prependMissing(value, "/opt/homebrew/bin", "/usr/local/bin")
		}
		out = append(out, entry)
	}
	if !found {
		out = append(out, "PATH=/opt/homebrew/bin:/usr/local/bin")
	}
	return out
}

func prependMissing(path string, dirs ...string) string {
	have := strings.Split(path, ":")
	var add []string
	for _, d := range dirs {
		if !slices.Contains(have, d) {
			add = append(add, d)
		}
	}
	return strings.Join(append(add, have...), ":")
}

func listen(socket string) (net.Listener, error) {
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove stale socket: %w", err)
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", socket, err)
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		l.Close()
		return nil, fmt.Errorf("chmod socket: %w", err)
	}
	return l, nil
}

func stopPlugins(sup *plugin.Supervisor) {
	ctx, cancel := context.WithTimeout(context.Background(), pluginStopTimeout)
	defer cancel()
	sup.Stop(ctx)
}

func coreExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("executable path: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}
	return exe, nil
}

func hostBinary(exe string) (string, error) {
	bin := filepath.Join(filepath.Dir(exe), "clubmate-session")
	info, err := os.Stat(bin)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("clubmate-session not found next to clubmate-core: %s", bin)
	}
	return bin, nil
}

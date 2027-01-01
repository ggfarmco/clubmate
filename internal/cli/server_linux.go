package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"clubmate/internal/buildinfo"
	"clubmate/internal/core"
	"clubmate/internal/paths"
	"clubmate/pkg/files"
)

const (
	serviceWait  = 45 * time.Second
	managerWait  = 15 * time.Second
	defaultProxy = "127.0.0.1:47622"
	zoneVar      = "TZ"
	httpsVar     = "CLUBMATE_REMOTE_HTTPS"
	proxyVar     = "CLUBMATE_REMOTE_PROXY"

	settingsText = "# Variables of the Clubmate service. Restart it after a change: clubmate server stop, clubmate server start.\n"
)

var (
	errNotInstalled = errors.New("the service is not installed: run clubmate server install from the unpacked release")
	errInside       = errors.New("this terminal runs inside the service and would end with it; use a shell outside Clubmate, for example ssh")
	errOutside      = errors.New("a core runs outside the service; stop it first: clubmate core stop")
)

type installOptions struct {
	https, proxy string
	zone         string
	setHTTPS     bool
	newKey       bool
}

func (a *app) serverInstallCmd() *cobra.Command {
	var o installOptions
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install or update the service for this user, from the release this program belongs to",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			o.setHTTPS = cmd.Flags().Changed("https")
			return a.serverInstall(cmd.Context(), o)
		},
	}
	cmd.Flags().StringVar(&o.https, "https", "", "address of the TLS proxy on this computer, https://<host>; empty turns it off")
	cmd.Flags().StringVar(&o.proxy, "proxy", defaultProxy, "loopback address where that proxy reaches Clubmate")
	cmd.Flags().StringVar(&o.zone, "timezone", "", "your time zone, for example Europe/London: deadlines and times are shown in it")
	cmd.Flags().BoolVar(&o.newKey, "new-secrets-key", false, "make a new key when the old one is lost; the stored secrets stay unreadable")
	return cmd
}

func service() (core.Autostart, error) {
	dirs, err := paths.Resolve()
	if err != nil {
		return core.Autostart{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return core.Autostart{}, err
	}
	return core.NewAutostart(filepath.Join(libraryDir(home), "current", "bin", coreBinary), dirs)
}

func libraryDir(home string) string { return filepath.Join(home, ".local", "lib", "clubmate") }

func (a *app) serverInstall(ctx context.Context, o installOptions) error {
	if os.Getuid() == 0 {
		return errors.New("run this as the user who will own the workspaces, not as root")
	}
	if err := o.check(); err != nil {
		return err
	}
	root, err := releaseRoot()
	if err != nil {
		return err
	}
	if err := checkMachine(); err != nil {
		return err
	}
	if err := linger(ctx); err != nil {
		return err
	}
	s, err := service()
	if err != nil {
		return err
	}
	if s.Inside() {
		return errInside
	}
	if _, err := core.Systemctl(ctx, "show-environment"); err != nil {
		return fmt.Errorf("the systemd user manager does not answer: %w", err)
	}
	if err := a.onlyService(ctx, s); err != nil {
		return err
	}
	if err := secretsKey(s, o.newKey); err != nil {
		return err
	}
	if err := writeSettings(s.Settings(), o); err != nil {
		return err
	}
	if err := s.Dirs.Ensure(); err != nil {
		return err
	}
	// systemd would make the log with its own mode.
	log, err := paths.OpenLog(s.Dirs.CoreLog())
	if err != nil {
		return err
	}
	log.Close()
	next, err := stageRelease(root)
	if err != nil {
		return err
	}
	if s.Installed() {
		if err := s.Stop(ctx); err != nil {
			return err
		}
	}
	if err := switchRelease(next); err != nil {
		return err
	}
	if _, err := s.Write(); err != nil {
		return err
	}
	if err := s.Enable(ctx); err != nil {
		return err
	}
	if err := a.startService(ctx, s); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "installed %s in %s\n\n", buildinfo.String(), next.dir)
	if zone, _ := time.Now().Zone(); o.zone == "" && zone == "UTC" && !hasVar(s.Settings(), zoneVar) {
		fmt.Fprint(a.out, "Times are shown in UTC, the zone of this server. For your own zone run: clubmate server install --timezone <Area/City>\n\n")
	}
	return a.serverStatus(ctx)
}

func (o installOptions) check() error {
	if o.zone != "" {
		if _, err := time.LoadLocation(o.zone); err != nil {
			return fmt.Errorf("--timezone wants a name like Europe/London, and this server must have it (package tzdata): %w", err)
		}
	}
	u, err := url.Parse(o.https)
	if err != nil {
		return fmt.Errorf("--https: %w", err)
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !ip.IsLoopback() {
		return errors.New("--https wants a host name: no device takes an IP address in an invitation")
	}
	return nil
}

func checkMachine() error {
	if _, err := os.Stat("/sys/fs/cgroup/cgroup.controllers"); err != nil {
		return errors.New("this system has no cgroup v2, and without it an agent cannot be told from its owner")
	}
	if raw, err := os.ReadFile("/etc/machine-id"); err != nil || strings.TrimSpace(string(raw)) == "" {
		return errors.New("/etc/machine-id is missing or empty; run systemd-machine-id-setup as root")
	}
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("git is not installed")
	}
	return nil
}

// linger lets the services of this user run with nobody signed in, from the start of the computer.
func linger(ctx context.Context) error {
	me, err := user.Current()
	if err != nil {
		return err
	}
	if !files.IsFile("/var/lib/systemd/linger/" + me.Username) {
		out, err := exec.CommandContext(ctx, "loginctl", "--no-ask-password", "enable-linger").CombinedOutput()
		if err != nil {
			return fmt.Errorf("the service must run with nobody signed in, and only root can allow it here (%s). Run this, then install again:\n  sudo loginctl enable-linger %s", strings.TrimSpace(string(out)), me.Username)
		}
	}
	if !poll(ctx, managerWait, func(context.Context) bool {
		useLoginRuntime()
		_, err := os.Stat(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "bus"))
		return os.Getenv("XDG_RUNTIME_DIR") != "" && err == nil
	}) {
		return errors.New("no session bus in /run/user/" + strconv.Itoa(os.Getuid()) + "; install dbus-user-session (Debian, Ubuntu) and try again")
	}
	return nil
}

// onlyService refuses while a core that systemd does not run holds the state folder.
func (a *app) onlyService(ctx context.Context, s core.Autostart) error {
	_, err := a.ping(ctx)
	if errors.Is(err, errCoreNotRunning) {
		return nil
	}
	if s.Installed() && s.State(ctx) != "inactive" && s.State(ctx) != "failed" {
		return nil
	}
	return errOutside
}

func (a *app) startService(ctx context.Context, s core.Autostart) error {
	err := s.Start(ctx)
	if err == nil {
		if _, ok := a.waitUp(ctx, serviceWait); ok && s.State(ctx) == "active" {
			return nil
		}
		err = errors.New("the core does not answer")
	}
	return fmt.Errorf("%w; see %s and systemctl --user status %s", err, s.Dirs.CoreLog(), s.Name)
}

func (a *app) serverStart(ctx context.Context) error {
	s, err := service()
	if err != nil {
		return err
	}
	if !s.Installed() {
		return errNotInstalled
	}
	if err := a.onlyService(ctx, s); err != nil {
		return err
	}
	if err := a.startService(ctx, s); err != nil {
		return err
	}
	return a.serverStatus(ctx)
}

func (a *app) serverStop(ctx context.Context) error {
	s, err := service()
	if err != nil {
		return err
	}
	if !s.Installed() {
		return errNotInstalled
	}
	if s.Inside() {
		return errInside
	}
	if err := s.Stop(ctx); err != nil {
		return err
	}
	if _, err := a.ping(ctx); err == nil {
		return errOutside
	}
	fmt.Fprintln(a.out, "stopped")
	return nil
}

func (a *app) serviceState(ctx context.Context) string {
	s, err := service()
	if err != nil {
		return err.Error()
	}
	if !s.Installed() {
		return "not installed"
	}
	state := s.State(ctx)
	if state == "" {
		state = "unknown, systemd does not answer"
	}
	if enabled, _ := core.Systemctl(ctx, "is-enabled", s.Name); enabled != "enabled" {
		return state + ", does not start with the computer"
	}
	return state + ", starts with the computer"
}

// secretsKey makes the key that systemd gives the service. A lost key is not
// replaced in silence: the secrets sealed with it would be gone for good.
func secretsKey(s core.Autostart, replace bool) error {
	path := s.SecretsKey()
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() != 32 || info.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("%s is not a private file of 32 bytes", path)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	sealed, _ := os.ReadDir(filepath.Join(s.Dirs.PluginState("secrets"), "sealed"))
	if len(sealed) > 0 && !replace {
		return fmt.Errorf("the key of the stored secrets is missing: bring back %s, or pass --new-secrets-key and set the secrets again", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := paths.CheckPrivate(filepath.Dir(path)); err != nil {
		return err
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	return files.ReplaceSynced(path, key, 0o600)
}

func writeSettings(path string, o installOptions) error {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && !o.setHTTPS && o.zone == "" {
		return nil
	}
	text := string(raw)
	if text == "" {
		text = settingsText
	}
	if o.setHTTPS {
		text = setVar(setVar(text, httpsVar, o.https), proxyVar, o.proxyFor())
	}
	if o.zone != "" {
		text = setVar(text, zoneVar, o.zone)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return files.Replace(path, []byte(text), 0o600)
}

func (o installOptions) proxyFor() string {
	if o.https == "" {
		return ""
	}
	return o.proxy
}

// serverZone is the zone that the service has, so a time in a terminal agrees with the one on the pages.
func serverZone() *time.Location {
	s, err := service()
	if err != nil {
		return time.Local
	}
	raw, _ := os.ReadFile(s.Settings())
	if zone := varOf(string(raw), zoneVar); zone != "" {
		if at, err := time.LoadLocation(zone); err == nil {
			return at
		}
	}
	return time.Local
}

// varOf reads a variable as systemd does: the last line wins, and quotes do not count.
func varOf(text, name string) string {
	var value string
	for line := range strings.Lines(text) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), name+"="); ok {
			value = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return value
}

func hasVar(path, name string) bool {
	raw, err := os.ReadFile(path)
	return err == nil && setVar(string(raw), name, "") != string(raw)
}

// setVar replaces the lines of one variable; an empty value removes it.
func setVar(text, name, value string) string {
	var b strings.Builder
	for line := range strings.Lines(text) {
		if !strings.HasPrefix(strings.TrimSpace(line), name+"=") {
			b.WriteString(line)
		}
	}
	out := b.String()
	if value == "" {
		return out
	}
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out + name + "=" + value + "\n"
}

// releaseRoot is the folder that holds bin/ of this program.
func releaseRoot() (string, error) {
	bin, err := coreBinaryPath()
	if err != nil {
		return "", err
	}
	root := filepath.Dir(filepath.Dir(bin))
	for _, name := range []string{coreBinary, "clubmate", "clubmate-session", filepath.Join("plugins", "remote", "plugin.json")} {
		if !files.IsFile(filepath.Join(root, "bin", name)) {
			return "", fmt.Errorf("%s is not a whole release: bin/%s is missing", root, name)
		}
	}
	return root, nil
}

type release struct{ staged, dir string }

// stageRelease copies the release beside the installed ones while the old service still works.
func stageRelease(root string) (release, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return release{}, err
	}
	name := buildinfo.Version
	if buildinfo.Commit != "" {
		name += "-" + buildinfo.Commit[:min(len(buildinfo.Commit), 12)]
	}
	r := release{dir: filepath.Join(libraryDir(home), "releases", name)}
	if real, err := filepath.EvalSymlinks(r.dir); err == nil && real == root {
		return r, nil
	}
	r.staged = r.dir + ".new"
	if err := os.RemoveAll(r.staged); err != nil {
		return r, err
	}
	if err := os.MkdirAll(r.staged, 0o755); err != nil {
		return r, err
	}
	if err := os.CopyFS(r.staged, os.DirFS(root)); err != nil {
		_ = os.RemoveAll(r.staged)
		return r, fmt.Errorf("copy the release: %w", err)
	}
	return r, nil
}

// switchRelease points current at the new release. The one before stays, to go back to.
func switchRelease(r release) error {
	if r.staged != "" {
		if err := os.RemoveAll(r.dir); err != nil {
			return err
		}
		if err := os.Rename(r.staged, r.dir); err != nil {
			return err
		}
	}
	releases := filepath.Dir(r.dir)
	library := filepath.Dir(releases)
	current := filepath.Join(library, "current")
	before, _ := os.Readlink(current)
	if err := relink(filepath.Join("releases", filepath.Base(r.dir)), current); err != nil {
		return err
	}
	if entries, err := os.ReadDir(releases); err == nil && filepath.Base(before) != filepath.Base(r.dir) {
		for _, e := range entries {
			if e.Name() != filepath.Base(r.dir) && e.Name() != filepath.Base(before) {
				_ = os.RemoveAll(filepath.Join(releases, e.Name()))
			}
		}
	}
	link := filepath.Join(filepath.Dir(filepath.Dir(library)), "bin", "clubmate")
	if info, err := os.Lstat(link); err == nil && info.Mode()&fs.ModeSymlink == 0 {
		return nil // The owner has another program there.
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	return relink(filepath.Join(current, "bin", "clubmate"), link)
}

func relink(target, link string) error {
	next := link + ".new"
	_ = os.Remove(next)
	if err := os.Symlink(target, next); err != nil {
		return err
	}
	return os.Rename(next, link)
}

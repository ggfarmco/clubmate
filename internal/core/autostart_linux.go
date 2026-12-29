package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"clubmate/deploy/linux"
	"clubmate/internal/buildinfo"
)

const (
	autostartExt  = ".service"
	followsAccess = false
)

func autostartName() string {
	if buildinfo.Flavor == "release" {
		return "clubmate"
	}
	return "clubmate-dev"
}

func configHome() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".config"), err
}

func autostartDir() (string, error) {
	dir, err := configHome()
	return filepath.Join(dir, "systemd", "user"), err
}

func (a Autostart) stable() bool { return a.File != "" }

// Settings is the file with the variables of the owner. An update keeps it.
func (a Autostart) Settings() string {
	dir, _ := configHome()
	return filepath.Join(dir, a.Name, "server.env")
}

// SecretsKey is outside the state folder, so a copy of the state cannot read the secrets.
func (a Autostart) SecretsKey() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".clubmate-host-keys", a.Name+"-secrets")
}

func (a Autostart) text() string {
	quoted := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
	}
	plain := func(s string) string { return strings.ReplaceAll(s, "%", "%%") }
	return strings.NewReplacer(
		"@CONFIG@", plain(a.Settings()),
		"@STATE@", quoted("CLUBMATE_STATE_DIR="+a.Dirs.State),
		"@RUNTIME@", quoted("CLUBMATE_RUNTIME_DIR="+a.Dirs.Runtime),
		"@KEY@", plain(a.SecretsKey()),
		"@CORE@", quoted(strings.ReplaceAll(a.Core, "$", "$$")),
		"@LOG@", plain(a.Dirs.CoreLog()),
	).Replace(linux.Unit)
}

// Systemctl talks to the user manager of the owner.
func Systemctl(ctx context.Context, args ...string) (string, error) {
	return manage(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

func (a Autostart) unit() string { return a.Name + autostartExt }

// Start also forgets earlier failures: the owner asks for one more try.
func (a Autostart) Start(ctx context.Context) error {
	_, _ = Systemctl(ctx, "reset-failed", a.unit())
	_, err := Systemctl(ctx, "start", a.unit())
	return err
}

func (a Autostart) Stop(ctx context.Context) error {
	_, err := Systemctl(ctx, "stop", a.unit())
	return err
}

func (a Autostart) Enable(ctx context.Context) error {
	if _, err := Systemctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	_, err := Systemctl(ctx, "enable", a.unit())
	return err
}

// Inside tells that this process belongs to the service, as an agent or a
// terminal of Clubmate does. A stop of the service would end it too.
func (a Autostart) Inside() bool {
	raw, _ := os.ReadFile("/proc/self/cgroup")
	return strings.Contains(strings.TrimSpace(string(raw))+"/", "/"+a.unit()+"/")
}

// State is what systemd says: active, activating, failed or inactive.
func (a Autostart) State(ctx context.Context) string {
	text, _ := Systemctl(ctx, "show", "--property=ActiveState", "--value", a.unit())
	return text
}

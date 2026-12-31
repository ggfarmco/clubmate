package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"clubmate/internal/bus"
	"clubmate/internal/kv"
	"clubmate/internal/paths"
	"clubmate/pkg/files"
)

const (
	// autostartDirEnv lets a test keep the file of the service away from the real one.
	autostartDirEnv = "CLUBMATE_AUTOSTART_DIR"
	serviceTimeout  = 45 * time.Second

	remoteNamespace = "remote"
	remoteEnabled   = "enabled.v3"
	remoteChanged   = "remote.changed"
)

// ErrNoAutostart means that the system never starts the core of these folders by itself.
var ErrNoAutostart = errors.New("the core of these folders has no service")

// Autostart is the system service that runs the core with no app: a systemd
// user unit on Linux, a LaunchAgent on a Mac. The file in File is what turns it on.
type Autostart struct {
	Name string
	File string
	Core string
	Dirs paths.Dirs
}

// NewAutostart names the service of the core binary in exe. Only the usual
// folders have one, so a test instance never gets into the login items.
func NewAutostart(exe string, dirs paths.Dirs) (Autostart, error) {
	usual, err := paths.Defaults()
	if err != nil {
		return Autostart{}, err
	}
	dir, suffix := os.Getenv(autostartDirEnv), ""
	switch {
	case dir != "" && dirs.State != usual.State:
		suffix = fmt.Sprintf("-%x", sha256.Sum256([]byte(dirs.State)))[:9]
	case dirs.State != usual.State:
		return Autostart{}, ErrNoAutostart
	case dir == "":
		if dir, err = autostartDir(); err != nil {
			return Autostart{}, err
		}
	}
	name := autostartName() + suffix
	return Autostart{Name: name, File: filepath.Join(dir, name+autostartExt), Core: exe, Dirs: dirs}, nil
}

func (a Autostart) Installed() bool { return files.IsFile(a.File) }

// Write puts the file in place and reports a change.
func (a Autostart) Write() (bool, error) {
	want := []byte(a.text())
	if have, err := os.ReadFile(a.File); err == nil && bytes.Equal(have, want) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(a.File), 0o755); err != nil {
		return false, err
	}
	return true, files.Replace(a.File, want, 0o600)
}

// Follow keeps the LaunchAgent of this Mac equal to the switch of remote access.
// It only writes the file: the core that runs now goes on, and the next start is the one of launchd.
func (a Autostart) Follow(ctx context.Context, events *bus.Bus, store *kv.Store, logger *slog.Logger) {
	if !followsAccess || !a.stable() {
		return
	}
	sub, err := events.Subscribe(remoteChanged, events.Head())
	if err != nil {
		logger.Error("follow remote access", "err", err)
		return
	}
	defer sub.Close()
	for {
		if err := a.follow(ctx, store); err != nil && ctx.Err() == nil {
			logger.Error("start of the core with no app", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case _, ok := <-sub.C():
			if !ok {
				return
			}
		}
	}
}

func (a Autostart) follow(ctx context.Context, store *kv.Store) error {
	raw, _, err := store.Get(ctx, remoteNamespace, remoteEnabled)
	if err != nil {
		return err
	}
	var on bool
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &on); err != nil {
			return err
		}
	}
	if on {
		_, err = a.Write()
		return err
	}
	if err := os.Remove(a.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func manage(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	text := string(bytes.TrimSpace(out))
	if err != nil {
		return text, fmt.Errorf("%s %s: %w: %s", name, args[0], err, text)
	}
	return text, nil
}

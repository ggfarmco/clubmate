package core

import (
	"context"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"clubmate/deploy/macos"
	"clubmate/internal/buildinfo"
)

const (
	autostartExt  = ".plist"
	followsAccess = true

	launchctl    = "/bin/launchctl"
	unloadChecks = 100
	unloadPoll   = 100 * time.Millisecond
)

func autostartName() string {
	if buildinfo.Flavor == "release" {
		return "com.clubmate.core"
	}
	return "com.clubmate.core.dev"
}

func autostartDir() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents"), err
}

// stable is false for an app that runs from a disk image or from the random folder of a quarantine.
func (a Autostart) stable() bool {
	return a.File != "" && !strings.HasPrefix(a.Core, "/Volumes/") && !strings.Contains(a.Core, "/AppTranslocation/")
}

func (a Autostart) text() string {
	app := "com.clubmate.app"
	if buildinfo.Flavor != "release" {
		app += ".dev"
	}
	more := ""
	if dir := os.Getenv(autostartDirEnv); dir != "" {
		more = "\n    <key>" + autostartDirEnv + "</key><string>" + xmlText(dir) + "</string>"
	}
	return strings.NewReplacer(
		"@LABEL@", a.Name, "@APP@", app, "@CORE@", xmlText(a.Core),
		"@STATE@", xmlText(a.Dirs.State), "@RUNTIME@", xmlText(a.Dirs.Runtime), "@LOG@", xmlText(a.Dirs.CoreLog()), "@MORE@", more,
	).Replace(macos.LaunchAgent)
}

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// Start asks launchd to run the core. The caller has seen that no core
// answers, so a job of another program can go.
func (a Autostart) Start(ctx context.Context) error {
	if !a.stable() {
		return errors.New("move the app to Applications first")
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	job := domain + "/" + a.Name
	if _, err := a.Write(); err != nil {
		return err
	}
	loaded, err := manage(ctx, launchctl, "print", job)
	if err == nil && !strings.Contains(loaded, "program = "+a.Core+"\n") {
		if _, err := manage(ctx, launchctl, "bootout", job); err != nil {
			return err
		}
		for range unloadChecks {
			if _, err = manage(ctx, launchctl, "print", job); err != nil {
				break
			}
			time.Sleep(unloadPoll)
		}
	}
	if err != nil {
		if _, err := manage(ctx, launchctl, "bootstrap", domain, a.File); err != nil {
			return err
		}
	}
	_, err = manage(ctx, launchctl, "kickstart", job)
	return err
}

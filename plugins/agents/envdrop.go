package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/secretsapi"
)

const (
	envDropDirName  = "secret-env"
	envDropNames    = "names.json"
	envDropPlugin   = "clubmate-secret-env"
	envDropPluginID = envDropPlugin + "@inline"
	envDropEvent    = "SessionStart"
	envDropTimeout  = 10
	envDropWait     = 5 * time.Second

	unsetFile = "unset.sh"
	lineFile  = "line.sh"

	zdotdirEnv     = "ZDOTDIR"
	userZdotdirEnv = "CLUBMATE_USER_ZDOTDIR"
)

var (
	shellName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	profileFiles = []string{".zshenv", ".zprofile", ".zshrc", ".zlogin"}
)

type envDrop struct {
	host     *pluginsdk.Host
	stateDir string
	mu       sync.Mutex
	names    atomic.Pointer[[]string]
}

func (e *envDrop) refreshStoredNames() {
	e.mu.Lock()
	defer e.mu.Unlock()
	ctx, cancel := context.WithTimeout(e.host.Own("read the names of the kept keys"), envDropWait)
	defer cancel()
	var kept []secretsapi.KeptNames
	for _, ag := range agent.All() {
		if k, ok := ag.(agent.EnvKeeper); ok {
			kept = append(kept, secretsapi.KeptNames{Agent: ag.Label(), Names: k.KeepEnv()})
		}
	}
	var reply secretsapi.EnvNames
	if err := e.host.RunCommand(ctx, cmdid.SecretsEnvNames, "", secretsapi.EnvNamesArgs{Kept: kept}, &reply); err != nil {
		logError("read the names of the stored secrets", err)
		return
	}
	names := slices.DeleteFunc(reply.Names, func(n string) bool { return !shellName.MatchString(n) })
	e.names.Store(&names)
	logError("write the names of the stored secrets", e.writeStoredNames(names))
}

func (e *envDrop) writeStoredNames(names []string) error {
	root := filepath.Join(e.stateDir, envDropDirName)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	errs := []error{writeJSON(filepath.Join(root, envDropNames), names)}
	for _, ag := range agent.All() {
		if dir := e.envDropDir(ag); dir != "" {
			errs = append(errs, writeEnvDrop(ag, dir, droppedNames(ag, names)))
		}
	}
	return errors.Join(errs...)
}

func (e *envDrop) storedNames() []string {
	if names := e.names.Load(); names != nil {
		return *names
	}
	raw, err := os.ReadFile(filepath.Join(e.stateDir, envDropDirName, envDropNames))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		logError("read the names of the stored secrets", err)
		return nil
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		logError("read the names of the stored secrets", err)
		return nil
	}
	e.names.CompareAndSwap(nil, &names)
	return names
}

func (e *envDrop) droppedFor(ag agent.Agent) []string { return droppedNames(ag, e.storedNames()) }

func droppedNames(ag agent.Agent, names []string) []string {
	k, ok := ag.(agent.EnvKeeper)
	if !ok {
		return names
	}
	keep := k.KeepEnv()
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return secretsapi.Keeps(keep, n) })
}

func (e *envDrop) envDropDir(ag agent.Agent) string {
	switch ag.(type) {
	case agent.EnvFile, agent.ProfileShell:
		return filepath.Join(e.stateDir, envDropDirName, ag.ID())
	}
	return ""
}

func (e *envDrop) readyEnvDrop(ag agent.Agent) string {
	names, dir := e.droppedFor(ag), e.envDropDir(ag)
	if len(names) == 0 || dir == "" {
		return ""
	}
	if _, err := os.Stat(filepath.Join(dir, unsetFile)); err != nil {
		if err := writeEnvDrop(ag, dir, names); err != nil {
			logError("write the env drop of "+ag.ID(), err)
			return ""
		}
	}
	return dir
}

func (e *envDrop) profileEnv(ag agent.Agent) map[string]string {
	if _, ok := ag.(agent.ProfileShell); !ok {
		return nil
	}
	dir := e.readyEnvDrop(ag)
	if dir == "" {
		return nil
	}
	return map[string]string{zdotdirEnv: dir, userZdotdirEnv: userZdotdir()}
}

func userZdotdir() string {
	if dir, ok := os.LookupEnv(userZdotdirEnv); ok {
		return dir
	}
	return os.Getenv(zdotdirEnv)
}

func writeEnvDrop(ag agent.Agent, dir string, names []string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	unset := filepath.Join(dir, unsetFile)
	text := ":\n"
	if len(names) > 0 {
		text = "unset " + strings.Join(names, " ") + " 2>/dev/null || :\n"
	}
	source := "if [ -r " + shellQuote(unset) + " ]; then . " + shellQuote(unset) + "; fi\n"
	var errs []error
	switch ag.(type) {
	case agent.EnvFile:
		line := filepath.Join(dir, lineFile)
		hook := hookCommand{Type: "command", Command: `if [ -n "$CLAUDE_ENV_FILE" ]; then cat ` + shellQuote(line) + ` >> "$CLAUDE_ENV_FILE"; fi`, Timeout: envDropTimeout}
		errs = append(errs,
			files.Save(line, []byte(source)),
			writeJSON(filepath.Join(dir, toolHookManifest), hookManifest{Name: envDropPlugin, Version: "1"}),
			writeJSON(filepath.Join(dir, toolHookHooks), hooksFile{Hooks: map[string][]hookMatcher{envDropEvent: {{Hooks: []hookCommand{hook}}}}}))
	case agent.ProfileShell:
		for _, file := range profileFiles {
			errs = append(errs, files.Save(filepath.Join(dir, file), []byte(profileWrapper(dir, file)+source)))
		}
	}
	return errors.Join(append(errs, files.Save(unset, []byte(text)))...)
}

func profileWrapper(dir, file string) string {
	return strings.NewReplacer("@dir@", shellQuote(dir), "@file@", file).Replace(`if [[ -n "${CLUBMATE_USER_ZDOTDIR-}" ]]; then export ZDOTDIR="$CLUBMATE_USER_ZDOTDIR"; else unset ZDOTDIR; fi
if [[ "${HISTFILE-}" == @dir@/* ]]; then HISTFILE="${ZDOTDIR:-$HOME}/${HISTFILE##*/}"; fi
if [[ -r "${ZDOTDIR:-$HOME}/@file@" ]]; then source "${ZDOTDIR:-$HOME}/@file@"; fi
export CLUBMATE_USER_ZDOTDIR="${ZDOTDIR-}"
export ZDOTDIR=@dir@
`)
}

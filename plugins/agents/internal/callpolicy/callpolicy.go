// Package callpolicy keeps the policy file of each session: which tool calls its hook lets through, asks about or refuses.
package callpolicy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"clubmate/pkg/files"
	"clubmate/plugins/internal/toolgate"
)

const (
	// Dir is the folder in the state of the plugin that has a folder for each session.
	Dir = "callpolicy"
	// HookArg is the first word of the hook program for an agent whose hook decides alone.
	HookArg = "call"

	file = "policy.json"
)

var errSession = errors.New("the name of the session is not usable")

// Policy is what the hook of a session knows without the core.
type Policy struct {
	// AskAll asks about each call, since the gates could not be read.
	AskAll bool `json:"askAll,omitempty"`
	// Deny are the tools that the session never runs.
	Deny []toolgate.Rule `json:"deny,omitempty"`
	// Repo is the repo of the session, and Rules has the gates of each repo that has some.
	Repo  string                     `json:"repo,omitempty"`
	Rules map[string][]toolgate.Rule `json:"rules,omitempty"`
	// Slots says that Resource limits are on.
	Slots bool `json:"slots,omitempty"`
}

// Limits says that a hook has something to hold.
func (p Policy) Limits() bool {
	return p.AskAll || p.Slots || len(p.Deny) > 0 || len(p.Rules) > 0
}

// OnlySlots says that nothing but Resource limits needs the hook.
func (p Policy) OnlySlots() bool {
	return p.Slots && !p.AskAll && len(p.Deny) == 0 && len(p.Rules) == 0
}

// Command is the hook command of an agent. The hook program reads the calls with the adapter that agentID names.
func Command(bin, root, agentID string) string {
	return quoted(bin) + " " + HookArg + " " + quoted(root) + " " + quoted(agentID)
}

func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// DirOf is the folder of a session, or empty for a name that is no file name.
func DirOf(root, session string) string {
	if !toolgate.SafeID(session) {
		return ""
	}
	return filepath.Join(root, session)
}

// Read has no default: a session with no policy that can be read may do nothing.
func Read(dir string) (Policy, error) {
	if dir == "" {
		return Policy{}, errSession
	}
	raw, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return Policy{}, err
	}
	var p *Policy
	if err := json.Unmarshal(raw, &p); err != nil {
		return Policy{}, err
	}
	if p == nil {
		return Policy{}, fmt.Errorf("%s is empty", file)
	}
	return *p, nil
}

// Write puts the policy in place. After a failure no old policy stays, so the hook refuses instead of letting too much through.
func Write(dir string, p Policy) error {
	err := write(dir, p)
	if err != nil && dir != "" {
		err = errors.Join(err, dropped(os.Remove(filepath.Join(dir, file))))
	}
	return err
}

func write(dir string, p Policy) error {
	if dir == "" {
		return errSession
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	for _, sub := range []string{toolgate.MarksDir, toolgate.FindingsDir, toolgate.ToldDir} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return err
		}
	}
	return files.Save(filepath.Join(dir, file), raw)
}

func dropped(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

package proc

import (
	"errors"
	"os"
	"path"
	"strings"
	"time"
)

var errScope = errors.New("cannot establish Linux agent scope")

// AgentDirectory is shared by the launcher and the service. They must run
// directly in the same delegated unit, outside its agents subtree.
func AgentDirectory() (string, error) {
	root, err := membership(os.Getpid())
	if err != nil {
		return "", err
	}
	return path.Join("/sys/fs/cgroup", root, "agents"), nil
}

func membership(pid int) (string, error) {
	b, err := os.ReadFile(file(pid, "cgroup"))
	if err != nil {
		return "", err
	}
	return unified(string(b))
}

func unified(raw string) (string, error) {
	group, ok := strings.CutPrefix(strings.TrimSuffix(raw, "\n"), "0::")
	if !ok || !path.IsAbs(group) || path.Clean(group) != group || strings.ContainsAny(group, "\n\r") || strings.HasSuffix(group, " (deleted)") {
		return "", errScope
	}
	return group, nil
}

// AgentScope returns an empty scope only for a verified outside process.
// Check identity on both sides of the cgroup read, including for CLI peers.
func AgentScope(pid int) (string, time.Time, error) {
	start, err := StartTime(pid)
	if err != nil {
		return "", time.Time{}, err
	}
	dir, err := AgentDirectory()
	if err != nil {
		return "", time.Time{}, err
	}
	group, err := membership(pid)
	if err != nil {
		return "", time.Time{}, err
	}
	if again, err := StartTime(pid); err != nil || !again.Equal(start) {
		return "", time.Time{}, errScope
	}
	scope, err := launchScope(dir, path.Join("/sys/fs/cgroup", group))
	return scope, start, err
}

func launchScope(dir, group string) (string, error) {
	if group == dir {
		return "", errScope
	}
	rel, inside := strings.CutPrefix(group, dir+"/")
	if !inside {
		return "", nil
	}
	launch, _, _ := strings.Cut(rel, "/")
	return path.Join(dir, launch), nil
}

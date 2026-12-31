package launch

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	versionWait = 3 * time.Second
	versionPipe = 500 * time.Millisecond
)

type versions struct {
	mu   sync.Mutex
	read map[string]versionAt
}

type versionAt struct {
	changed time.Time
	line    string
}

func (v *versions) of(ctx context.Context, path string, read func(ctx context.Context, path string) (string, error)) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	v.mu.Lock()
	known, ok := v.read[path]
	v.mu.Unlock()
	if ok && known.changed.Equal(info.ModTime()) {
		return known.line, nil
	}
	line, err := read(ctx, path)
	if err != nil {
		return "", err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.read == nil {
		v.read = map[string]versionAt{}
	}
	v.read[path] = versionAt{changed: info.ModTime(), line: line}
	return line, nil
}

func (Mac) Version(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.SysProcAttr, cmd.WaitDelay = &syscall.SysProcAttr{Setpgid: true}, versionPipe
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	out, err := cmd.Output()
	line, _, _ := strings.Cut(string(out), "\n")
	return line, err
}

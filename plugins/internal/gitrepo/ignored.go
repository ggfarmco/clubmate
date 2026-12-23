package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	ignoredTimeout = 5 * time.Second
	noneIgnored    = 1
)

func Ignored(ctx context.Context, top string, paths []string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, ignoredTimeout)
	defer cancel()
	cmd := command(ctx, top, "check-ignore", "--stdin", "-z")
	cmd.Stdin = bytes.NewReader([]byte(strings.Join(paths, "\x00") + "\x00"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	out, err := cmd.Output()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok && ee.ExitCode() == noneIgnored {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for _, path := range nulList(out) {
		ignored[path] = true
	}
	return ignored, nil
}

package runtime

import (
	"bytes"
	"context"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"clubmate/plugins/agents/internal/procgroups"
	"clubmate/plugins/internal/claudecli"
)

const (
	statusTimeout = 15 * time.Second
	pingTimeout   = time.Minute
	killDelay     = 5 * time.Second
	pingSystem    = "Reply with ok."
	pingPrompt    = "ok"
)

type CLI struct {
	Argv []string
	Env  []string
}

func (c CLI) Status(ctx context.Context) Login {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	out, _ := c.run(ctx, c.auth(ctx, "status", "--json"), nil)
	return ParseLogin(out)
}

func (c CLI) Login(ctx context.Context, groups groups) (string, error) {
	cmd := c.auth(ctx, "login")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_, err := c.run(ctx, cmd, groups)
	return stderr.String(), err
}

func (c CLI) auth(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, c.Argv[0], slices.Concat(c.Argv[1:], []string{"auth"}, args)...)
}

func (c CLI) Ping(ctx context.Context, limits []string) bool {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	cmd := claudecli.Command(ctx, c.Argv, claudecli.Haiku, pingSystem, "--output-format", "json")
	cmd.Stdin = strings.NewReader(pingPrompt)
	out, _ := c.run(ctx, cmd, nil)
	return Proves(out, limits)
}

func (c CLI) run(ctx context.Context, cmd *exec.Cmd, groups groups) ([]byte, error) {
	var out bytes.Buffer
	cmd.Stdout, cmd.Env = &out, c.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = killDelay
	release, err := procgroups.Start(cmd)
	if err != nil {
		return nil, err
	}
	defer func() { go release() }()
	pgid := cmd.Process.Pid
	if groups != nil {
		groups.Add(pgid)
		defer groups.Remove(pgid)
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
	return out.Bytes(), err
}

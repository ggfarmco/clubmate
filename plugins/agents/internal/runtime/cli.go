package runtime

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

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
	cmd := exec.CommandContext(ctx, c.Argv[0], append(slices.Clone(c.Argv[1:]), "auth", "status", "--json")...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return ParseLogin(c.output(ctx, cmd))
}

func (c CLI) Ping(ctx context.Context, limits []string) bool {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	cmd := claudecli.Command(ctx, c.Argv, claudecli.Haiku, pingSystem, "--output-format", "json")
	cmd.Stdin = strings.NewReader(pingPrompt)
	return Proves(c.output(ctx, cmd), limits)
}

func (c CLI) output(ctx context.Context, cmd *exec.Cmd) []byte {
	cmd.Env = c.Env
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = killDelay
	out, _ := cmd.Output()
	if ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return out
}

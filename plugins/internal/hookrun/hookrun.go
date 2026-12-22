package hookrun

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	TailBytes = 4 << 10
	WaitDelay = 5 * time.Second

	TreeLocalLimit = 9 * time.Minute
	envPrefix      = "CLUBMATE_"
)

type Spec struct {
	Dir     string
	Name    string
	Data    []byte
	Env     map[string]string
	Timeout time.Duration

	Stdin     []byte
	DropEnv   []string
	MaxStdout int
}

type Result struct {
	Tail     string
	ExitCode int
	TimedOut bool
	Started  time.Time
	Ended    time.Time
	Stdout   []byte
}

type headBuffer struct {
	mu   sync.Mutex
	most int
	buf  []byte
}

type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func Run(ctx context.Context, s Spec) (Result, error) {
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	var out tailBuffer
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", string(s.Data), s.Name)
	cmd.Dir = s.Dir
	cmd.Env = Env(without(os.Environ(), s.DropEnv), s.Env)
	cmd.Stdout, cmd.Stderr = &out, &out
	head := headBuffer{most: s.MaxStdout}
	if s.MaxStdout > 0 {
		cmd.Stdout = &head
	}
	if s.Stdin != nil {
		cmd.Stdin = bytes.NewReader(s.Stdin)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = WaitDelay
	res := Result{Started: time.Now()}
	if err := cmd.Start(); err != nil {
		return res, err
	}
	err := cmd.Wait()
	res.Ended = time.Now()
	res.Tail, res.Stdout = out.String(), head.bytes()
	res.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
	var exit *exec.ExitError
	switch {
	case err == nil, errors.Is(err, exec.ErrWaitDelay):
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitCode()
	default:
		res.ExitCode = -1
	}
	if (res.TimedOut || ctx.Err() != nil) && res.ExitCode == 0 {
		res.ExitCode = -1
	}
	return res, nil
}

func Env(base []string, extra map[string]string) []string {
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		if !strings.HasPrefix(kv, envPrefix) {
			out = append(out, kv)
		}
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}

func without(env, names []string) []string {
	return slices.DeleteFunc(env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

func (b *headBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p[:min(len(p), b.most-len(b.buf))]...)
	return len(p), nil
}

func (b *headBuffer) bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.buf)
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if extra := len(b.buf) - TailBytes; extra > 0 {
		b.buf = b.buf[extra:]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(strings.ToValidUTF8(string(b.buf), ""))
}

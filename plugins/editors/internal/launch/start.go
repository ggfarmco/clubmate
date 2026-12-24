package launch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	startWait = 10 * time.Second
	lastBytes = 4 << 10
	signalled = 128
)

var ownEnv = []string{"CLUBMATE_", "ELECTRON_"}

func (Mac) Start(ctx context.Context, r Run) (Ended, error) {
	out, err := os.CreateTemp("", "clubmate-editor-*.log")
	if err != nil {
		return Ended{}, err
	}
	defer out.Close()
	defer os.Remove(out.Name())
	cmd := exec.Command(r.Argv[0], r.Argv[1:]...)
	cmd.Dir, cmd.Env = r.Dir, editorEnv(os.Environ())
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return Ended{}, err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	late := time.NewTimer(startWait)
	defer late.Stop()
	select {
	case err := <-ended:
		return endedWith(err, out)
	case <-ctx.Done():
	case <-late.C:
	}
	if r.StopLate {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return Ended{Running: true}, fmt.Errorf("stop %s: %w", r.Argv[0], err)
		}
	}
	return Ended{Running: true}, nil
}

func endedWith(err error, out *os.File) (Ended, error) {
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return Ended{}, err
	}
	if exit == nil {
		return Ended{}, nil
	}
	code := exit.ExitCode()
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		code = signalled + int(status.Signal())
	}
	return Ended{Code: code, Last: lastLine(out)}, nil
}

func lastLine(f *os.File) string {
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	from := max(info.Size()-lastBytes, 0)
	raw, err := io.ReadAll(io.NewSectionReader(f, from, info.Size()-from))
	if err != nil {
		return ""
	}
	lines := strings.FieldsFunc(strings.ToValidUTF8(string(raw), ""), func(r rune) bool { return r == '\n' || r == '\r' })
	for _, line := range slices.Backward(lines) {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func editorEnv(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		return slices.ContainsFunc(ownEnv, func(prefix string) bool { return strings.HasPrefix(kv, prefix) })
	})
}

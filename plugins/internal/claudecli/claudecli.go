package claudecli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	Haiku     = "claude-haiku-5-5"
	waitDelay = 3 * time.Second

	testModeEnv   = "CLUBMATE_TEST_MODE"
	testClaudeEnv = "CLUBMATE_TEST_CLAUDE"

	workDirName = "clubmate-claude-cli"
)

var ErrMissing = errors.New("claude CLI not found")

func Offline() bool {
	return os.Getenv(testModeEnv) == "1" && os.Getenv(testClaudeEnv) != "1" && pluginsdk.Flavor() != "release"
}

func Find() (string, error) {
	if Offline() {
		return "", ErrMissing
	}
	if path, err := exec.LookPath("claude"); err == nil {
		return path, nil
	}
	var paths []string
	if home, err := os.UserHomeDir(); err == nil {
		paths = []string{filepath.Join(home, ".local", "bin", "claude"), filepath.Join(home, ".claude", "local", "claude")}
	}
	for _, path := range append(paths, "/opt/homebrew/bin/claude") {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return path, nil
		}
	}
	return "", ErrMissing
}

func Command(ctx context.Context, cli []string, model, system string, extra ...string) *exec.Cmd {
	args := slices.Concat(cli[1:], []string{"-p", "--model", model, "--tools", "", "--setting-sources", "", "--strict-mcp-config", "--no-session-persistence", "--system-prompt", system}, extra)
	cmd := exec.CommandContext(ctx, cli[0], args...)
	cmd.Dir = workDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = waitDelay
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "CLUBMATE_") || strings.HasPrefix(kv, "CLAUDECODE=")
	})
	return cmd
}

func workDir() string {
	dir := filepath.Join(os.TempDir(), workDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return os.TempDir()
	}
	return dir
}

func Ask(ctx context.Context, model, system, input string) (string, error) {
	claude, err := Find()
	if err != nil {
		return "", err
	}
	cmd := Command(ctx, []string{claude}, model, system, "--output-format", "text")
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("claude: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

func ConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

func ProjectDir(path string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, path)
}

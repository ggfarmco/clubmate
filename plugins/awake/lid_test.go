package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const (
	flagEnv   = "AWAKE_TEST_LID_FLAG"
	holderEnv = "AWAKE_TEST_LID_HOLDER"
	graceEnv  = "AWAKE_TEST_LID_GRACE"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == guardArg {
		c := fileShell(os.Getenv(flagEnv))
		c.grace, _ = time.ParseDuration(os.Getenv(graceEnv))
		runGuard(c, os.Args[2:])
		return
	}
	if os.Getenv(holderEnv) != "" {
		if err := fileShell(os.Getenv(flagEnv)).Hold(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println("held")
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	os.Exit(m.Run())
}

func TestGuardFreesTheLidWhenNoPluginTakesItOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flag")
	killHolder(t, path, "100ms")
	testutil.Eventually(t, func() bool { return readFlag(t, path) == "1\n0\n" }, 10*time.Second)
}

func killHolder(t *testing.T, path, grace string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), flagEnv+"="+path, holderEnv+"=1", graceEnv+"="+grace)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	t.Cleanup(func() { _ = stdin.Close() })
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "held\n", line)
	require.Equal(t, "1\n", readFlag(t, path))
	require.NoError(t, cmd.Process.Kill())
	_ = cmd.Wait()
}

func fileShell(path string) *clamshell {
	write := func(disable bool) error {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		v := "0\n"
		if disable {
			v = "1\n"
		}
		_, err = f.WriteString(v)
		return errors.Join(err, f.Close())
	}
	return &clamshell{write: write, lockPath: path + ".lock"}
}

func readFlag(t *testing.T, path string) string {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	require.NoError(t, err)
	return string(raw)
}

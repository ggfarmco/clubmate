package claudecli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestAskReturnsWhileAChildHoldsStdout(t *testing.T) {
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	script := fmt.Sprintf("#!/bin/sh\n/bin/sleep 20 &\n: > %q\nwait\n", ready)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for {
			if _, err := os.Stat(ready); err == nil {
				cancel()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()

	start := time.Now()
	_, err := Ask(ctx, Haiku, "system", "input")

	require.Error(t, err)
	assert.Less(t, time.Since(start), testutil.Timeout(10*time.Second))
}

func TestFindSkipsHomePathsWithoutHome(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".local", "bin"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".local", "bin", "claude"), []byte("#!/bin/sh\n"), 0o755))
	t.Chdir(dir)
	t.Setenv("HOME", "")
	t.Setenv("PATH", t.TempDir())

	path, err := Find()

	if err == nil {
		assert.True(t, filepath.IsAbs(path), path)
	}
}

func TestCommandRunsInAFolderOfItsOwn(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	cmd := Command(t.Context(), "claude", Haiku, "system")

	assert.Equal(t, filepath.Join(tmp, "clubmate-claude-cli"), cmd.Dir)
	assert.DirExists(t, cmd.Dir)
}

func TestAskStartsNoClaudeInTestMode(t *testing.T) {
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "claude"), []byte(fmt.Sprintf("#!/bin/sh\n: > %q\necho summary\n", ran)), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLUBMATE_TEST_MODE", "1")

	for _, tc := range []struct {
		flavor, testClaude string
		offline            bool
	}{
		{"dev", "", true},
		{"dev", "1", false},
		{"release", "", false},
	} {
		name := tc.flavor + " CLUBMATE_TEST_CLAUDE=" + tc.testClaude
		t.Setenv("CLUBMATE_FLAVOR", tc.flavor)
		t.Setenv("CLUBMATE_TEST_CLAUDE", tc.testClaude)
		os.Remove(ran)

		_, err := Ask(t.Context(), Haiku, "system", "input")

		if tc.offline {
			assert.ErrorIs(t, err, ErrMissing, name)
			assert.NoFileExists(t, ran, name)
			continue
		}
		require.NoError(t, err, name)
		assert.FileExists(t, ran, name)
	}
}

func TestCommandRunsInItsOwnProcessGroupWithAWaitDelay(t *testing.T) {
	cmd := Command(t.Context(), "claude", Haiku, "system")

	require.NotNil(t, cmd.SysProcAttr)
	assert.True(t, cmd.SysProcAttr.Setpgid)
	assert.Positive(t, cmd.WaitDelay)
	assert.NotNil(t, cmd.Cancel)
}

func TestProjectDir(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"/Users/a/my.repo_x", "-Users-a-my-repo-x"},
		{"/Users/me/.config/nvim", "-Users-me--config-nvim"},
		{
			"/private/var/folders/s0/ct9rsqss6dn7wgxm3_15s4ph0000gn/T/bashrule.1iaW",
			"-private-var-folders-s0-ct9rsqss6dn7wgxm3-15s4ph0000gn-T-bashrule-1iaW",
		},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			assert.Equal(t, tt.want, ProjectDir(tt.path))
		})
	}
}

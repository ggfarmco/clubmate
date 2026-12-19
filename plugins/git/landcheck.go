package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/hookrun"
)

const (
	landCheckScript = ".clubmate/land-check.sh"
	landCheckBytes  = 4 << 10
	landCheckLines  = 20
	landCheckKept   = 64
	envLandOld      = "CLUBMATE_LAND_OLD"
	envLandInto     = "CLUBMATE_LAND_INTO"
	envLandTree     = "CLUBMATE_LAND_TREE"
)

var landCheckTimeout = 3 * time.Minute

type landChecks struct {
	mu   sync.Mutex
	done map[string]string
}

type headBuffer struct {
	buf bytes.Buffer
}

func (b *headBuffer) Write(p []byte) (int, error) {
	if room := landCheckBytes - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (a *app) checkLandTree(ctx context.Context, p *landPlan) error {
	if p.tree == "" {
		return nil
	}
	script, err := p.checkScript(ctx)
	if err != nil || script == nil {
		return err
	}
	sum := sha256.Sum256(script)
	key := p.target.Real + "\x00" + p.tree + "\x00" + hex.EncodeToString(sum[:])
	if failure, ok := a.landChecks.get(key); ok {
		return p.checkRefusal(failure)
	}
	failure, timedOut, err := p.runCheck(ctx, script)
	if err != nil {
		return err
	}
	if !timedOut {
		a.landChecks.put(key, failure)
	}
	return p.checkRefusal(failure)
}

func (c *landChecks) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	failure, ok := c.done[key]
	return failure, ok
}

func (c *landChecks) put(key, failure string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done == nil || len(c.done) >= landCheckKept {
		c.done = map[string]string{}
	}
	c.done[key] = failure
}

func (p *landPlan) checkRefusal(failure string) error {
	if failure == "" {
		return nil
	}
	return fmt.Errorf("the merged tree does not compile: %s ran on %s at %s with your change on top and failed. Rebase onto %s, fix the error and call git_land again.\n%s", landCheckScript, p.into, shortRev(p.old), p.into, failure)
}

func shortRev(rev string) string {
	return rev[:min(12, len(rev))]
}

func (p *landPlan) checkScript(ctx context.Context) ([]byte, error) {
	return repoScript(ctx, p.target.Path, p.old, landCheckScript)
}

func repoScript(ctx context.Context, dir, rev, name string) ([]byte, error) {
	entry, err := run(ctx, dir, "ls-tree", rev, "--", name)
	if err != nil {
		return nil, err
	}
	mode, _, _ := strings.Cut(string(entry), " ")
	if mode != "100644" && mode != "100755" {
		return nil, nil
	}
	data, err := run(ctx, dir, "cat-file", "blob", rev+":"+name)
	if err != nil {
		return nil, err
	}
	if len(data) > reviewBytes {
		return nil, fmt.Errorf("%s holds more than %d KiB", name, reviewBytes>>10)
	}
	return data, nil
}

func exportTree(ctx context.Context, dir, tree string) (string, func(), error) {
	root, err := os.MkdirTemp("", "clubmate-land-tree-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(root) }
	src := filepath.Join(root, "tree")
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(root, "index")}
	if out, err := gitrepo.RunEnv(ctx, dir, env, "read-tree", tree); err != nil {
		cleanup()
		return "", nil, gitError(out, err)
	}
	if out, err := gitrepo.RunEnv(ctx, dir, env, "checkout-index", "-a", "--prefix="+src+string(filepath.Separator)); err != nil {
		cleanup()
		return "", nil, gitError(out, err)
	}
	return src, cleanup, nil
}

func (p *landPlan) runCheck(ctx context.Context, script []byte) (string, bool, error) {
	src, cleanup, err := exportTree(ctx, p.target.Path, p.tree)
	if err != nil {
		return "", false, err
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(ctx, landCheckTimeout)
	defer cancel()
	var out headBuffer
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", string(script), landCheckScript)
	cmd.Dir = src
	cmd.Env = append(hookrun.Env(os.Environ(), nil), envLandOld+"="+p.old, envLandInto+"="+p.into, envLandTree+"="+p.tree)
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = hookrun.WaitDelay
	err = cmd.Run()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return "", false, nil
	}
	if parent := ctx.Err(); errors.Is(parent, context.DeadlineExceeded) {
		return fmt.Sprintf("timed out after %s\n%s", landCheckTimeout, firstLines(out.buf.String())), true, nil
	} else if parent != nil {
		return "", false, parent
	}
	return cmp.Or(firstLines(out.buf.String()), err.Error()), false, nil
}

func firstLines(text string) string {
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(text, "")), "\n")
	if len(lines) > landCheckLines {
		lines = append(lines[:landCheckLines], "…")
	}
	return strings.Join(lines, "\n")
}

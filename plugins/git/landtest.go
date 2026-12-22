package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/hookrun"
	"clubmate/plugins/internal/secretsapi"
)

const (
	landTestScript = ".clubmate/land-test.sh"
	secretsPlugin  = "secrets"
	landTestPrefix = "land-test/"
	landTestKeep   = 14 * 24 * time.Hour
	landTestLines  = 30
	landTestTail   = 16 << 10
	landTestFlakes = 256
	envTestBase    = "CLUBMATE_TEST_BASE"
	envTestTree    = "CLUBMATE_TEST_TREE"
	envTestGit     = "CLUBMATE_TEST_GIT"
	noTestRunText  = "no passing test run for this tree: call git_test with path %s%s, then git_land again."
	flakeText      = "the same test failed twice (%s): fix it when your change breaks it; delete it when it is flaky (it passes and fails on the same code). Do not run it again until it passes."
	testPausedText = "nothing was tested: %s runs on this Mac, so new test runs wait until it ends. This is not a test failure: call git_test again, it waits on."
	changedText    = "the worktree changed during the run, so the result says nothing about the tree: call git_test again and do not touch the worktree while it runs."
)

var (
	landTestTimeout = 15 * time.Minute
	failedTest      = regexp.MustCompile(`^\s*--- FAIL: (\S+)`)
)

type testReceipt struct {
	Repo   string    `json:"repo"`
	Tree   string    `json:"tree"`
	Script string    `json:"script"`
	At     time.Time `json:"at"`
}

type testReply struct {
	Ran     bool   `json:"ran"`
	Cached  bool   `json:"cached,omitempty"`
	Tree    string `json:"tree,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	Note    string `json:"note,omitempty"`
}

type openTests struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (o *openTests) start() string {
	id := "tr_" + rand.Text()
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.ids == nil {
		o.ids = map[string]bool{}
	}
	o.ids[id] = true
	return id
}

func (o *openTests) end(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.ids, id)
}

func (o *openTests) list() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Sorted(maps.Keys(o.ids))
}

type testFlakes struct {
	mu    sync.Mutex
	count map[string]int
}

func (t *testFlakes) add(repo, tree string, names []string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.count == nil || len(t.count) >= landTestFlakes {
		t.count = map[string]int{}
	}
	var twice []string
	for _, name := range names {
		key := repo + "\x00" + tree + "\x00" + name
		t.count[key]++
		if t.count[key] >= 2 {
			twice = append(twice, name)
		}
	}
	return twice
}

type testOutput struct {
	mu    sync.Mutex
	tail  []byte
	line  []byte
	names map[string]bool
}

func (o *testOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.tail = append(o.tail, p...)
	if len(o.tail) > 2*landTestTail {
		o.tail = slices.Clone(o.tail[len(o.tail)-landTestTail:])
	}
	o.line = append(o.line, p...)
	for {
		i := bytes.IndexByte(o.line, '\n')
		if i < 0 {
			break
		}
		if m := failedTest.FindSubmatch(o.line[:i]); m != nil {
			if o.names == nil {
				o.names = map[string]bool{}
			}
			o.names[string(m[1])] = true
		}
		o.line = o.line[i+1:]
	}
	if len(o.line) > landTestTail {
		o.line = slices.Clone(o.line[len(o.line)-landTestTail:])
	}
	return len(p), nil
}

func (o *testOutput) failed() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	names := make([]string, 0, len(o.names))
	for name := range o.names {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (o *testOutput) lastLines() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(string(o.tail), "")), "\n")
	if len(lines) > landTestLines {
		lines = append([]string{"…"}, lines[len(lines)-landTestLines:]...)
	}
	return strings.Join(lines, "\n")
}

func scriptSum(script []byte) string {
	sum := sha256.Sum256(script)
	return hex.EncodeToString(sum[:])
}

func receiptKey(repo, tree, script string) string {
	sum := sha256.Sum256([]byte(repo + "\x00" + tree + "\x00" + script))
	return hex.EncodeToString(sum[:])
}

func (a *app) hasReceipt(ctx context.Context, c call, repo, tree, script string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, storageWait)
	defer cancel()
	keys, err := c.h.StorageList(ctx, landTestPrefix)
	if err != nil {
		return false, err
	}
	suffix := "-" + receiptKey(repo, tree, script)
	oldest := time.Now().Add(-landTestKeep).Unix()
	for _, key := range keys {
		name, ok := strings.CutSuffix(strings.TrimPrefix(key, landTestPrefix), suffix)
		if !ok {
			continue
		}
		if at, err := strconv.ParseInt(name, 10, 64); err == nil && at >= oldest {
			return true, nil
		}
	}
	return false, nil
}

func (a *app) putReceipt(ctx context.Context, c call, r testReceipt) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageWait)
	defer cancel()
	if err := c.h.StorageSet(ctx, fmt.Sprintf("%s%d-%s", landTestPrefix, r.At.Unix(), receiptKey(r.Repo, r.Tree, r.Script)), r); err != nil {
		return err
	}
	keys, err := c.h.StorageList(ctx, landTestPrefix)
	if err != nil {
		return err
	}
	oldest := time.Now().Add(-landTestKeep).Unix()
	for _, key := range keys {
		name, _, _ := strings.Cut(strings.TrimPrefix(key, landTestPrefix), "-")
		if at, err := strconv.ParseInt(name, 10, 64); err != nil || at < oldest {
			logError("drop "+key, c.h.StorageDelete(ctx, key))
		}
	}
	return nil
}

func (a *app) checkLandReceipt(ctx context.Context, c call, p *landPlan) error {
	if !c.agent || p.tree == "" {
		return nil
	}
	script, err := repoScript(ctx, p.target.Path, p.old, landTestScript)
	if err != nil || script == nil {
		return err
	}
	ok, err := a.hasReceipt(ctx, c, p.folder.Trees[0].Real, p.src, scriptSum(script))
	if err != nil || ok {
		return err
	}
	via := ""
	if p.source == "" {
		via = " and mode index"
	}
	return fmt.Errorf(noTestRunText, p.own.Path, via)
}

func testRunsCommand(a *app, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.Via != secretsPlugin || cmd.Agent || cmd.Caller != "" {
		return nil, errTestRunsVia
	}
	return map[string][]string{"runs": a.openTests.list()}, nil
}

func testCommand(ctx context.Context, a *app, c call) (any, error) {
	mode := cmp.Or(c.args.Mode, landModeBranch)
	if mode != landModeBranch && mode != landModeIndex {
		return nil, errLandMode
	}
	if !filepath.IsAbs(c.args.Path) {
		return nil, errRelativePath
	}
	f, own, err := folderOf(ctx, c, c.args.Path)
	if err != nil {
		return nil, err
	}
	into, _, target, old, oldTree, err := a.landTarget(ctx, c, f, own, mode)
	if err != nil {
		return nil, err
	}
	script, err := repoScript(ctx, target.Path, old, landTestScript)
	if err != nil {
		return nil, err
	}
	if script == nil {
		return testReply{Note: fmt.Sprintf("%s has no %s: git_land needs no test run.", into, landTestScript)}, nil
	}
	t := testRun{a: a, c: c, repo: f.Trees[0].Real, own: own, script: script, sum: scriptSum(script), old: old, mode: mode}
	switch mode {
	case landModeIndex:
		if own.Real != target.Real {
			return nil, errLandNotTarget
		}
		if t.tree, err = writeTree(ctx, own.Path); err != nil {
			return nil, err
		}
		if t.tree == oldTree {
			return nil, errLandNothing
		}
		t.base = old
	default:
		switch {
		case own.Branch == "":
			return nil, errLandDetached
		case own.Branch == into:
			return nil, errLandOnTarget
		}
		if t.tree, err = revParse(ctx, own.Path, "HEAD^{tree}"); err != nil {
			return nil, err
		}
		head, err := revParse(ctx, own.Path, "HEAD")
		if err != nil {
			return nil, err
		}
		out, err := run(ctx, own.Path, "merge-base", old, head)
		if err != nil {
			return nil, err
		}
		t.base = strings.TrimSpace(string(out))
	}
	return t.once(ctx)
}

type testRun struct {
	a      *app
	c      call
	repo   string
	own    gitrepo.Worktree
	script []byte
	sum    string
	old    string
	base   string
	tree   string
	mode   string
	env    []string
}

func (t *testRun) cached(ctx context.Context) (*testReply, error) {
	ok, err := t.a.hasReceipt(ctx, t.c, t.repo, t.tree, t.sum)
	if err != nil || !ok {
		return nil, err
	}
	return &testReply{Cached: true, Tree: t.tree, Note: "this tree already has a passing test run."}, nil
}

func (t *testRun) once(ctx context.Context) (any, error) {
	if reply, err := t.cached(ctx); err != nil || reply != nil {
		return reply, err
	}
	lock := t.a.testRuns.of(receiptKey(t.repo, t.tree, t.sum))
	lock.Lock()
	defer lock.Unlock()
	if reply, err := t.cached(ctx); err != nil || reply != nil {
		return reply, err
	}
	release, started, err := t.slot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	began := time.Now()
	env, end := t.secretsCaller(ctx)
	defer end()
	t.env = env
	failed, timedOut, err := t.run(ctx, started)
	if err != nil {
		return nil, err
	}
	if failed != nil {
		return nil, t.failure(failed, timedOut)
	}
	if err := t.a.putReceipt(ctx, t.c, testReceipt{Repo: t.repo, Tree: t.tree, Script: t.sum, At: time.Now()}); err != nil {
		return nil, err
	}
	return testReply{Ran: true, Tree: t.tree, Seconds: int(time.Since(began).Seconds())}, nil
}

func (t *testRun) failure(out *testOutput, timedOut bool) error {
	head := fmt.Sprintf("%s failed on tree %s.", landTestScript, shortRev(t.tree))
	if timedOut {
		head = fmt.Sprintf("%s timed out after %s on tree %s.", landTestScript, landTestTimeout, shortRev(t.tree))
	}
	if twice := t.a.testFlakes.add(t.repo, t.tree, out.failed()); len(twice) > 0 {
		head += " " + fmt.Sprintf(flakeText, strings.Join(twice, ", "))
	} else {
		head += " Fix it and call git_test again."
	}
	return errors.New(head + "\n" + out.lastLines())
}

func (t *testRun) slot(ctx context.Context) (func(), func(int), error) {
	var reply struct {
		Request string `json:"request"`
		Paused  string `json:"paused"`
	}
	if err := t.c.h.RunCommand(ctx, cmdid.AgentsTestSlot, t.c.workspaceID, map[string]string{"label": "git_test " + t.own.Path}, &reply); err != nil || reply.Request == "" && reply.Paused == "" {
		logError("test slot", err)
		return func() {}, func(int) {}, nil
	}
	if reply.Paused != "" {
		return nil, nil, fmt.Errorf(testPausedText, reply.Paused)
	}
	started := func(pid int) {
		logError("test slot pid", t.c.h.RunCommand(ctx, cmdid.AgentsTestSlot, t.c.workspaceID, map[string]any{"request": reply.Request, "pid": pid}, nil))
	}
	release := func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageWait)
		defer cancel()
		logError("test slot release", t.c.h.RunCommand(ctx, cmdid.AgentsTestSlot, t.c.workspaceID, map[string]any{"request": reply.Request, "release": true}, nil))
	}
	return release, started, nil
}

func (t *testRun) secretsCaller(ctx context.Context) ([]string, func()) {
	id := t.a.openTests.start()
	env, err := secretsapi.Env(ctx, t.c.h, t.c.workspaceID, secretsapi.TokenArgs{Kind: secretsapi.CallerTest, ID: id, Session: t.c.caller, Unattended: t.c.caller == "" && !t.c.byUser()})
	logError("secrets caller token", err)
	list := make([]string, 0, len(env))
	for name, value := range env {
		list = append(list, name+"="+value)
	}
	return list, func() {
		t.a.openTests.end(id)
		logError("end the secrets caller", secretsapi.End(ctx, t.c.h, t.c.workspaceID, id))
	}
}

func (t *testRun) inPlace(ctx context.Context) bool {
	if t.mode != landModeBranch {
		return false
	}
	out, err := run(ctx, t.own.Path, "status", "--porcelain", "--untracked-files=no")
	return err == nil && len(bytes.TrimSpace(out)) == 0
}

func (t *testRun) unchanged(ctx context.Context) bool {
	tree, err := revParse(ctx, t.own.Path, "HEAD^{tree}")
	return err == nil && tree == t.tree && t.inPlace(ctx)
}

func (t *testRun) run(ctx context.Context, started func(int)) (*testOutput, bool, error) {
	dir := t.own.Path
	inPlace := t.inPlace(ctx)
	if !inPlace {
		src, cleanup, err := exportTree(ctx, t.own.Path, t.tree)
		if err != nil {
			return nil, false, err
		}
		defer cleanup()
		dir = src
	}
	common, err := run(ctx, t.own.Path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, false, err
	}
	env := append(hookrun.Env(os.Environ(), nil), envTestBase+"="+t.base, envTestTree+"="+t.tree, envTestGit+"="+strings.TrimSpace(string(common)))
	env = append(env, t.env...)
	ctx, cancel := context.WithTimeout(ctx, landTestTimeout)
	defer cancel()
	out := &testOutput{}
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", string(t.script), landTestScript)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = hookrun.WaitDelay
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}
	started(cmd.Process.Pid)
	err = cmd.Wait()
	if parent := ctx.Err(); errors.Is(parent, context.DeadlineExceeded) {
		return out, true, nil
	} else if parent != nil {
		return nil, false, parent
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return out, false, nil
	}
	if inPlace && !t.unchanged(context.WithoutCancel(ctx)) {
		return nil, false, errors.New(changedText)
	}
	return nil, false, nil
}

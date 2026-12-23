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
	"slices"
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
	landFailPrefix = "land-fail/"
	testNotePrefix = "[land-test] "
	testNoteRunes  = 80
	testStateWait  = 15 * time.Second
	testReflog     = "200"
	testPassed     = "passed"
	testFailed     = "failed"
	testTimedOut   = "timedOut"
	landTestKeep   = 14 * 24 * time.Hour
	landTestLines  = 30
	landTestTail   = 16 << 10
	envTestBase    = "CLUBMATE_TEST_BASE"
	envTestTree    = "CLUBMATE_TEST_TREE"
	envTestGit     = "CLUBMATE_TEST_GIT"
	noTestRunText  = "no passing test run for this tree: call git_test with path %s%s, then git_land again."
	flakeText      = "the same test failed twice (%s): fix it when your change breaks it; delete it when it is flaky (it passes and fails on the same code). Do not run it again until it passes."
	testPausedText = "nothing was tested: %s runs on this Mac, so new test runs wait until it ends. This is not a test failure: call git_test again, it waits on."
	redChangedText = " The worktree changed during the run, so the failure may come from that change."
	changedText    = "the worktree changed during the run, so the result says nothing about the tree: call git_test again and do not touch the worktree while it runs."
)

var (
	errTestRemoteIndex = errors.New("into origin/… is only for mode branch")

	landTestTimeout = 15 * time.Minute
)

type testReceipt struct {
	Repo      string    `json:"repo"`
	Tree      string    `json:"tree"`
	Script    string    `json:"script"`
	Base      string    `json:"base,omitempty"`
	Copied    bool      `json:"copy,omitempty"`
	Untracked bool      `json:"untracked,omitempty"`
	At        time.Time `json:"at"`
	Note      string    `json:"note,omitempty"`
}

type testState struct {
	Script  bool   `json:"script"`
	Outcome string `json:"outcome,omitempty"`
	Note    string `json:"note,omitempty"`
	Head    string `json:"head,omitempty"`
	Before  bool   `json:"before,omitempty"`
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

type testOutput struct {
	mu   sync.Mutex
	tail []byte
	line []byte
	log  testLog
	said string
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
		o.log.add(string(o.line[:i]))
		if note, ok := bytes.CutPrefix(o.line[:i], []byte(testNotePrefix)); ok {
			o.said = clipNote(string(note))
		}
		o.line = o.line[i+1:]
	}
	if len(o.line) > landTestTail {
		o.line = slices.Clone(o.line[:landTestTail])
	}
	return len(p), nil
}

func (o *testOutput) note() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.said
}

func (o *testOutput) end() (*testLog, string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.line) > 0 {
		o.log.add(string(o.line))
		o.line = nil
	}
	o.log.finish()
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(string(o.tail), "")), "\n")
	if len(lines) > landTestLines {
		lines = append([]string{"…"}, lines[len(lines)-landTestLines:]...)
	}
	return &o.log, strings.Join(lines, "\n")
}

func scriptSum(script []byte) string {
	sum := sha256.Sum256(script)
	return hex.EncodeToString(sum[:])
}

func receiptKey(repo, tree, script string) string {
	sum := sha256.Sum256([]byte(repo + "\x00" + tree + "\x00" + script))
	return hex.EncodeToString(sum[:])
}

func clipNote(text string) string {
	runes := []rune(strings.TrimSpace(strings.ToValidUTF8(text, "")))
	return strings.TrimSpace(string(runes[:min(len(runes), testNoteRunes)]))
}

type testKeys map[string][]string

func (a *app) testKeys(ctx context.Context, c call, prefix string) (testKeys, error) {
	ctx, cancel := context.WithTimeout(ctx, storageWait)
	defer cancel()
	keys, err := c.h.StorageList(ctx, prefix)
	if err != nil {
		return nil, err
	}
	slices.Sort(keys)
	fresh, _ := runKeys(prefix, keys, time.Now())
	out := testKeys{}
	for _, run := range slices.Backward(fresh) {
		out[run.id] = append(out[run.id], run.key)
	}
	return out, nil
}

func (a *app) receiptOf(ctx context.Context, c call, repo, tree, script string) (*testReceipt, error) {
	keys, err := a.testKeys(ctx, c, landTestPrefix)
	if err != nil {
		return nil, err
	}
	return a.readReceipt(ctx, c, keys[receiptKey(repo, tree, script)])
}

func (a *app) readReceipt(ctx context.Context, c call, keys []string) (*testReceipt, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, storageWait)
	defer cancel()
	var r testReceipt
	if _, err := c.h.StorageGet(ctx, keys[0], &r); err != nil {
		return nil, err
	}
	return &r, nil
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
	_, old := runKeys(landTestPrefix, keys, time.Now())
	dropKeys(ctx, c, old)
	return nil
}

func dropKeys(ctx context.Context, c call, keys []string) {
	for _, key := range keys {
		logError("drop "+key, c.h.StorageDelete(ctx, key))
	}
}

func (a *app) checkLandReceipt(ctx context.Context, c call, p *landPlan) error {
	if !c.agent || p.tree == "" {
		return nil
	}
	script, err := repoScript(ctx, p.target.Path, p.old, landTestScript)
	if err != nil || script == nil {
		return err
	}
	p.receipt, err = a.receiptOf(ctx, c, p.folder.Trees[0].Real, p.src, scriptSum(script))
	if err != nil || p.receipt != nil {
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
	into, target, old, oldTree, err := a.testTarget(ctx, c, f, own, mode)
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
		case own.Branch == into, originRemote+"/"+own.Branch == into:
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

func (a *app) testTarget(ctx context.Context, c call, f *folder, own gitrepo.Worktree, mode string) (string, gitrepo.Worktree, string, string, error) {
	into := c.args.Into
	if !strings.HasPrefix(into, originRemote+"/") || hasRef(ctx, own.Path, headsPrefix+into) {
		into, _, target, old, oldTree, err := a.landTarget(ctx, c, f, own, mode)
		return into, target, old, oldTree, err
	}
	if mode == landModeIndex {
		return "", gitrepo.Worktree{}, "", "", errTestRemoteIndex
	}
	old, err := remoteTip(ctx, own.Path, into)
	return into, own, old, "", err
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

type testResult struct {
	failed    *testOutput
	timedOut  bool
	copied    bool
	untracked bool
	changed   bool
	note      string
	at        time.Time
}

func (t *testRun) cached(ctx context.Context) (*testReply, error) {
	r, err := t.a.receiptOf(ctx, t.c, t.repo, t.tree, t.sum)
	if err != nil || r == nil {
		return nil, err
	}
	return &testReply{Cached: true, Tree: t.tree, Note: "this tree already has a passing test run."}, nil
}

func (t *testRun) once(ctx context.Context) (any, error) {
	reply, res, err := t.alone(ctx)
	if err != nil {
		return nil, err
	}
	if reply == nil {
		return nil, t.failure(ctx, res)
	}
	return reply, nil
}

func (t *testRun) alone(ctx context.Context) (*testReply, testResult, error) {
	if reply, err := t.cached(ctx); err != nil || reply != nil {
		return reply, testResult{}, err
	}
	lock := t.a.testRuns.of(receiptKey(t.repo, t.tree, t.sum))
	lock.Lock()
	defer lock.Unlock()
	if reply, err := t.cached(ctx); err != nil || reply != nil {
		return reply, testResult{}, err
	}
	release, started, err := t.slot(ctx)
	if err != nil {
		return nil, testResult{}, err
	}
	defer release()
	began := time.Now()
	env, end := t.secretsCaller(ctx)
	defer end()
	t.env = env
	res, err := t.run(ctx, started)
	res.at = time.Now()
	if err != nil || res.failed != nil {
		return nil, res, err
	}
	receipt := testReceipt{Repo: t.repo, Tree: t.tree, Script: t.sum, Base: t.base, Copied: res.copied, Untracked: res.untracked, At: res.at, Note: res.note}
	if err := t.a.putReceipt(ctx, t.c, receipt); err != nil {
		return nil, res, err
	}
	return &testReply{Ran: true, Tree: t.tree, Seconds: int(time.Since(began).Seconds())}, res, nil
}

func (t *testRun) failure(ctx context.Context, res testResult) error {
	head := fmt.Sprintf("%s failed on tree %s.", landTestScript, shortRev(t.tree))
	if res.timedOut {
		head = fmt.Sprintf("%s timed out after %s on tree %s.", landTestScript, landTestTimeout, shortRev(t.tree))
	}
	log, last := res.failed.end()
	if names := log.summary(); names != "" {
		head += " " + names
	}
	if res.changed {
		head += redChangedText
	}
	twice, flaky := t.history(ctx, log, res)
	if len(twice) > 0 {
		head += " " + fmt.Sprintf(flakeText, limitedNames(twice, 0))
	} else {
		head += " Fix it and call git_test again."
	}
	return errors.New(failureText(head+flakyLines(flaky), log, last, res.timedOut))
}

func (t *testRun) history(ctx context.Context, log *testLog, res testResult) ([]string, []flakyTest) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageWait)
	defer cancel()
	fails, passes, old, err := t.readHistory(ctx, res.at)
	logError("read the test history", err)
	if !res.changed {
		record := failRecord{Repo: t.repo, Tree: t.tree, Script: t.sum, Base: t.base, Copied: res.copied, Untracked: res.untracked, At: res.at, TimedOut: res.timedOut, Note: res.note, Session: t.c.caller, TopTests: log.topTests, Tests: log.tests}
		key := fmt.Sprintf("%s%d-%s-%s", landFailPrefix, res.at.Unix(), receiptKey(t.repo, t.tree, t.sum), rand.Text())
		logError("store the failed test run", t.c.h.StorageSet(ctx, key, record))
	}
	dropKeys(ctx, t.c, old)
	return failedBefore(t.repo, t.tree, log.tests, fails), flakyTests(t.repo, log.tests, fails, passes, res.at)
}

func (t *testRun) readHistory(ctx context.Context, now time.Time) ([]failRecord, []testReceipt, []string, error) {
	failList, err := t.c.h.StorageList(ctx, landFailPrefix)
	if err != nil {
		return nil, nil, nil, err
	}
	passList, err := t.c.h.StorageList(ctx, landTestPrefix)
	if err != nil {
		return nil, nil, nil, err
	}
	allFails, old := runKeys(landFailPrefix, failList, now)
	allPasses, _ := runKeys(landTestPrefix, passList, now)
	failKeys, passKeys := historyKeys(allFails, allPasses, receiptKey(t.repo, t.tree, t.sum))
	fails, err := readAll[failRecord](ctx, t.c, failKeys)
	if err != nil {
		return nil, nil, old, err
	}
	passes, err := readAll[testReceipt](ctx, t.c, passKeys)
	return fails, passes, old, err
}

func readAll[T any](ctx context.Context, c call, keys []string) ([]T, error) {
	list := make([]T, 0, len(keys))
	for _, key := range keys {
		var v T
		found, err := c.h.StorageGet(ctx, key, &v)
		if err != nil {
			return nil, err
		}
		if found {
			list = append(list, v)
		}
	}
	return list, nil
}

func (t *testRun) slot(ctx context.Context) (func(), func(int), error) {
	var reply struct {
		Request string `json:"request"`
		Paused  string `json:"paused"`
	}
	if err := t.c.h.RunCommand(ctx, cmdid.AgentsTestSlot, t.c.workspaceID, map[string]string{"label": "git_test " + t.own.Path, "session": t.c.caller}, &reply); err != nil || reply.Request == "" && reply.Paused == "" {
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

func (t *testRun) worktree(ctx context.Context) (bool, bool) {
	out, err := run(ctx, t.own.Path, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return false, false
	}
	clean, untracked := true, false
	for line := range strings.Lines(string(out)) {
		if strings.HasPrefix(line, "?? ") {
			untracked = true
		} else {
			clean = false
		}
	}
	return clean, untracked
}

func (t *testRun) unchanged(ctx context.Context) (bool, bool) {
	tree, err := revParse(ctx, t.own.Path, "HEAD^{tree}")
	clean, untracked := t.worktree(ctx)
	return err == nil && tree == t.tree && clean, untracked
}

func (t *testRun) run(ctx context.Context, started func(int)) (testResult, error) {
	dir := t.own.Path
	inPlace, untracked := false, false
	if t.mode == landModeBranch {
		inPlace, untracked = t.worktree(ctx)
	}
	res := testResult{copied: !inPlace, untracked: inPlace && untracked}
	if !inPlace {
		src, cleanup, err := exportTree(ctx, t.own.Path, t.tree)
		if err != nil {
			return res, err
		}
		defer cleanup()
		dir = src
	}
	common, err := run(ctx, t.own.Path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return res, err
	}
	env := append(hookrun.Env(os.Environ(), nil), envTestBase+"="+t.base, envTestTree+"="+t.tree, envTestGit+"="+strings.TrimSpace(string(common)))
	env = append(env, t.env...)
	outer := context.WithoutCancel(ctx)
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
		return res, err
	}
	started(cmd.Process.Pid)
	err = cmd.Wait()
	res.note = out.note()
	switch parent := ctx.Err(); {
	case errors.Is(parent, context.DeadlineExceeded):
		res.failed, res.timedOut = out, true
	case parent != nil:
		return res, parent
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		res.failed = out
	}
	if inPlace {
		same, untracked := t.unchanged(outer)
		res.changed, res.untracked = !same, res.untracked || untracked
	}
	if res.changed && res.failed == nil {
		return res, errors.New(changedText)
	}
	return res, nil
}

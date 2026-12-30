package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent/claude"
	"clubmate/plugins/agents/agent/npm"
	"clubmate/plugins/agents/internal/procgroups"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/environ"
)

const (
	setupEnv     = "CLUBMATE_AGENTS_SETUP"
	setupFixEnv  = "CLUBMATE_AGENTS_SETUP_FIX"
	setupFixKey  = "setup/fixes"
	loginCLIEnv  = "CLUBMATE_AGENTS_LOGIN_CLI"
	loginEnv     = "CLUBMATE_AGENTS_LOGIN_EVERY"
	loginEvery   = time.Minute
	retrySuffix  = "-acp.retry"
	retryFirst   = time.Minute
	retryMax     = 6 * time.Hour
	actSetupFix  = "setupFix"
	setupFixNode = "main/setup-fix"
	nodeURL      = "https://nodejs.org/en/download"
	nodeFormula  = "node@22"
	terminalsNew = cmdid.TerminalsNew
	xcodeSelect  = "/usr/bin/xcode-select"
	systemGit    = "/usr/bin/git"

	nodeTitle      = "Agents need Node 22 or later"
	nodeNotFound   = "Node not found"
	nodeAction     = "Install Node…"
	signInTitleRow = "Sign in to Claude"
	signInAction   = "Sign in…"
	gitTitle       = "git is needed for worktrees and checkpoints"
	gitDetail      = "git not found"
	gitAction      = "Install…"
	installNodeTab = "Install Node"
	installGitTab  = "Install git"
)

var (
	brewPaths      = []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"}
	errSetupUser   = errors.New("only the user runs a setup fix")
	errNoHome      = errors.New("no Home workspace to run the fix in")
	errNoFixShown  = errors.New("no setup fix to run")
	errInstallWait = errors.New("the agent install failed; retrying later")
)

type setupChecksCore interface {
	agentsMoved()
	picked(agentID string) bool
	choiceOpen() bool
	userWord(cmd pluginsdk.CommandRun) bool
	signInWaits(agentID string) bool
	claudeUse(ctx context.Context) runtime.ClaudeUse
	loginWorks(agentID string)
}

type setupChecks struct {
	core     setupChecksCore
	stateDir string
	host     *pluginsdk.Host
	groups   *procgroups.Groups
	setup    setupCheck
	runs     coalesce.Keyed
	work     runtime.Work
	claude   claudecli.Finder
	login    *runtime.LoginWatch
}

type setupFound struct {
	Node string `json:"node,omitempty"`
	Git  string `json:"git,omitempty"`
}

type setupFix struct {
	Label string `json:"label"`
	Run   string `json:"run,omitempty"`
	URL   string `json:"url,omitempty"`
	argv  []string
	tab   string
}

type setupState struct {
	checked    bool
	node       string
	nodePath   string
	found      setupFound
	nodeFix    *setupFix
	gitMissing bool
	gitFix     *setupFix
	login      runtime.Login
	cli        []string
}

type setupView struct {
	State  string                `json:"state"`
	Found  setupFound            `json:"found"`
	Fix    *setupFix             `json:"fix,omitempty"`
	Title  string                `json:"title,omitempty"`
	Detail string                `json:"detail,omitempty"`
	Claude agentsapi.SetupClaude `json:"claude"`
}

type setupProbe struct {
	node    func(ctx context.Context) (path, version string)
	brew    func() string
	install func(ctx context.Context, node string) (string, error)
	login   func(ctx context.Context, cli []string) runtime.Login
	git     func(ctx context.Context) (string, bool)
}

type setupCheck struct {
	mu      sync.Mutex
	storeMu sync.Mutex
	state   setupState
	sent    setupView
	fixes   map[string]bool
	probe   *setupProbe
}

func (p setupProbe) run(ctx context.Context, claudeToo bool) setupState {
	st := setupState{checked: true}
	node, version := p.node(ctx)
	st.nodePath, st.found.Node = node, version
	switch {
	case node == "":
		st.node = runtime.SetupNodeMissing
	case npm.Major(version) < claude.MinNode:
		st.node = runtime.SetupNodeOld
	case claudeToo:
		st.cli, st.login = p.claude(ctx, node)
	}
	if st.node != "" {
		st.nodeFix = p.installNode()
	}
	git, ok := p.git(ctx)
	st.found.Git = git
	if !ok {
		st.gitMissing, st.gitFix = true, installGit([]string{xcodeSelect, "--install"})
	}
	return st
}

func (p setupProbe) claude(ctx context.Context, node string) ([]string, runtime.Login) {
	script, err := p.install(ctx, node)
	if err != nil {
		if !errors.Is(err, errInstallWait) {
			fmt.Fprintln(os.Stderr, "agents: preinstall:", err)
		}
		return nil, runtime.Login{}
	}
	cli := []string{node, script, "--cli"}
	return cli, p.login(ctx, cli)
}

func (p setupProbe) installNode() *setupFix {
	if brew := p.brew(); brew != "" {
		return &setupFix{Label: nodeAction, Run: "brew install " + nodeFormula, argv: []string{brew, "install", nodeFormula}, tab: installNodeTab}
	}
	return &setupFix{Label: nodeAction, URL: nodeURL}
}

func installGit(argv []string) *setupFix {
	if goruntime.GOOS != "darwin" {
		return nil
	}
	return &setupFix{Label: gitAction, Run: "xcode-select --install", argv: argv, tab: installGitTab}
}

func (st setupState) view(state string, claudeCLI agentsapi.SetupClaude) setupView {
	v := setupView{State: state, Found: st.found, Claude: claudeCLI}
	switch state {
	case runtime.SetupNodeMissing, runtime.SetupNodeOld:
		v.Title, v.Detail, v.Fix = nodeTitle, nodeNotFound, st.nodeFix
		if state == runtime.SetupNodeOld {
			v.Detail = "found " + shortVersion(st.found.Node)
		}
	case runtime.SetupSignedOut:
		v.Title, v.Fix = signInTitleRow, &setupFix{Label: signInAction, Run: "claude auth login"}
	case runtime.SetupGitMissing:
		v.Title, v.Detail, v.Fix = gitTitle, gitDetail, st.gitFix
	}
	return v
}

func (st setupState) signedOut() bool {
	return st.login.Known && !st.login.In
}

func forcedSetup(p setupProbe, state string) setupState {
	st := setupState{checked: state != runtime.SetupChecking, found: setupFound{Node: "22.11.0", Git: "2.47.1"}, login: runtime.Login{Known: true, In: true}}
	switch state {
	case runtime.SetupNodeMissing:
		st.node, st.found, st.nodeFix = state, setupFound{}, p.installNode()
	case runtime.SetupNodeOld:
		st.node, st.found.Node, st.nodePath, st.nodeFix = state, "18.19.0", "/usr/local/bin/node", p.installNode()
	case runtime.SetupSignedOut:
		st.login, st.cli = runtime.Login{Known: true}, forcedFixArgv()
	case runtime.SetupGitMissing:
		st.gitMissing, st.found.Git, st.gitFix = true, "", installGit(forcedFixArgv())
	}
	if st.nodeFix != nil && st.nodeFix.URL == "" {
		st.nodeFix.argv = forcedFixArgv()
	}
	return st
}

func forcedFixArgv() []string {
	if c := os.Getenv(setupFixEnv); c != "" {
		return []string{"/bin/sh", "-c", c}
	}
	return []string{"/usr/bin/true"}
}

func forcedState() string {
	forced := os.Getenv(setupEnv)
	if path, ok := strings.CutPrefix(forced, "@"); ok {
		data, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	return forced
}

type installRetry struct {
	At     time.Time     `json:"at"`
	Delay  time.Duration `json:"delay"`
	Reason string        `json:"reason,omitempty"`
}

type installBackoff struct {
	path string
	now  func() time.Time
}

func (b installBackoff) load() installRetry {
	var r installRetry
	if data, err := os.ReadFile(b.path); err == nil && json.Unmarshal(data, &r) != nil {
		r = installRetry{}
	}
	return r
}

func (b installBackoff) fail(reason string) {
	delay := min(max(b.load().Delay*4, retryFirst), retryMax)
	data, err := json.Marshal(installRetry{At: b.now().Add(delay), Delay: delay, Reason: reason})
	if err == nil {
		err = files.Save(b.path, data)
	}
	logError("store install retry", err)
}

func (b installBackoff) clear() {
	if err := os.Remove(b.path); !errors.Is(err, os.ErrNotExist) {
		logError("clear install retry", err)
	}
}

func (sc *setupChecks) backoff(agentID string) installBackoff {
	return installBackoff{path: filepath.Join(sc.stateDir, agentID+retrySuffix), now: time.Now}
}

func (sc *setupChecks) realProbe() *setupProbe {
	return &setupProbe{
		node:    lookupNode,
		brew:    findBrew,
		install: sc.preinstall,
		login:   func(ctx context.Context, cli []string) runtime.Login { return loginCLI(cli).Status(ctx) },
		git:     gitVersion,
	}
}

func (sc *setupChecks) preinstall(ctx context.Context, node string) (string, error) {
	b := sc.backoff(claude.ID)
	r := b.load()
	if b.now().Before(r.At) {
		return "", errInstallWait
	}
	note := func(bool) {}
	if r.Delay == 0 {
		note = sc.installingFor(claude.ID)
	}
	ictx, cancel := context.WithTimeout(ctx, npm.InstallTimeout)
	defer cancel()
	script, err := claude.Install(ictx, sc.stateDir, environ.WithPathDir(claude.Env(agentEnv("")), filepath.Dir(node)), note)
	sc.installEnded(claude.ID, err)
	return script, err
}

func (sc *setupChecks) runSetupProbe(ctx context.Context) setupState {
	p := sc.setup.probe
	if p == nil {
		p = sc.realProbe()
	}
	if forced := forcedState(); forced != "" {
		return forcedSetup(*p, forced)
	}
	if os.Getenv(commandEnv) != "" {
		git, ok := p.git(ctx)
		st := setupState{checked: true, found: setupFound{Git: git}}
		if !ok {
			st.gitMissing, st.gitFix = true, installGit(forcedFixArgv())
		}
		return st
	}
	use := runtime.ClaudeUsed
	if !sc.work.Asked(claude.ID) {
		use = sc.core.claudeUse(ctx)
	}
	last := sc.setupState()
	st := p.run(ctx, use == runtime.ClaudeUsed)
	switch use {
	case runtime.ClaudeOther:
		st.cli, st.login = last.cli, last.login
	case runtime.ClaudeUnasked:
		st.login = runtime.Login{Known: true}
	}
	return st
}

func lookupNode(ctx context.Context) (string, string) {
	return npm.Lookup(ctx, claude.MinNode)
}

func findBrew() string {
	if p, err := exec.LookPath("brew"); err == nil {
		return p
	}
	for _, p := range brewPaths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func loginCLI(argv []string) runtime.CLI {
	return runtime.CLI{Argv: argv, Env: environ.WithPathDir(claude.Env(agentEnv("")), filepath.Dir(argv[0]))}
}

func (sc *setupChecks) SignInWaits() bool {
	return sc.core.signInWaits(claude.ID) || sc.setupState().signedOut() && sc.core.picked(claude.ID)
}

func (sc *setupChecks) LoginWorks() {
	sc.core.loginWorks(claude.ID)
}

func gitVersion(ctx context.Context) (string, bool) {
	git, err := exec.LookPath("git")
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if goruntime.GOOS == "darwin" && git == systemGit && exec.CommandContext(ctx, xcodeSelect, "-p").Run() != nil {
		return "", false
	}
	out, err := exec.CommandContext(ctx, git, "--version").Output()
	if err != nil {
		return "", false
	}
	return parseGitVersion(string(out)), true
}

func parseGitVersion(out string) string {
	fields := strings.Fields(out)
	if len(fields) < 3 {
		return ""
	}
	return fields[2]
}

func shortVersion(v string) string {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return v
	}
	return parts[0] + "." + parts[1]
}

func (sc *setupChecks) setupState() setupState {
	sc.setup.mu.Lock()
	defer sc.setup.mu.Unlock()
	return sc.setup.state
}

func (sc *setupChecks) setupFacts() runtime.SetupFacts {
	st := sc.setupState()
	return runtime.SetupFacts{Checked: st.checked, Node: st.node, GitMissing: st.gitMissing, SignedOut: st.signedOut(), Picked: sc.core.picked(claude.ID), ChoiceOpen: sc.core.choiceOpen()}
}

func (sc *setupChecks) setupView() setupView {
	st := sc.setupState()
	return st.view(sc.setupFacts().State(), sc.claudeCLI(st))
}

func (sc *setupChecks) claudeCLI(st setupState) agentsapi.SetupClaude {
	switch {
	case st.signedOut() || sc.core.signInWaits(claude.ID):
		return agentsapi.SetupClaude{Blocked: agentsapi.ClaudeSignIn}
	case st.node != "" || st.checked && len(st.cli) == 0 && sc.work.Facts(claude.ID).InstallFailed != "":
		return agentsapi.SetupClaude{Blocked: agentsapi.ClaudeOther}
	}
	return agentsapi.SetupClaude{CLI: st.cli}
}

func (sc *setupChecks) recheckSetup() <-chan struct{} {
	return sc.runs.Go("probe", func() {
		st := sc.runSetupProbe(sc.host.Own("check the setup"))
		sc.setup.mu.Lock()
		sc.setup.state = st
		sc.setup.mu.Unlock()
		sc.login.Use(sc.watchedCLI(st.cli))
		sc.changed()
	})
}

func (sc *setupChecks) changed() {
	sc.core.agentsMoved()
	sc.runs.Go("publish", sc.publish)
}

func (sc *setupChecks) publish() {
	v := sc.setupView()
	sc.claude.SetOwn(v.Claude.CLI)
	sc.setup.mu.Lock()
	same := reflect.DeepEqual(sc.setup.sent, v)
	sc.setup.mu.Unlock()
	if same {
		return
	}
	event := v
	event.Claude.CLI = nil
	if _, err := sc.host.Publish(sc.host.Own("publish the setup"), agentsapi.TopicSetup, event); err != nil {
		fmt.Fprintln(os.Stderr, "agents: publish setup:", err)
		return
	}
	sc.setup.mu.Lock()
	sc.setup.sent = v
	sc.setup.mu.Unlock()
}

type setupArgs struct {
	Check bool `json:"check"`
}

func (sc *setupChecks) setupCommand(_ context.Context, cmd pluginsdk.CommandRun, args setupArgs) (any, error) {
	if args.Check {
		sc.recheckSetup()
	}
	v := sc.setupView()
	if cmd.Via == pluginsdk.ViaRemote {
		v.Claude.CLI = nil
	}
	return v, nil
}

func (sc *setupChecks) setupFixCommand(ctx context.Context, cmd pluginsdk.CommandRun, _ struct{}) (any, error) {
	if !sc.core.userWord(cmd) {
		return nil, errSetupUser
	}
	return nil, sc.runSetupFix(ctx, cmd.WorkspaceID)
}

func (sc *setupChecks) runSetupFix(ctx context.Context, workspaceID string) error {
	v := sc.setupView()
	if v.State == runtime.SetupSignedOut {
		return sc.signInClaude()
	}
	return sc.runFix(ctx, workspaceID, v.Fix)
}

func (sc *setupChecks) runShownFix(ctx context.Context, workspaceID string) error {
	st := sc.setupState()
	return sc.runFix(ctx, workspaceID, cmp.Or(st.nodeFix, st.gitFix))
}

func (sc *setupChecks) runFix(ctx context.Context, workspaceID string, fix *setupFix) error {
	if fix == nil {
		return errNoFixShown
	}
	if fix.URL != "" {
		return exec.CommandContext(ctx, "/usr/bin/open", fix.URL).Run()
	}
	if workspaceID == "" {
		home, err := sc.homeWorkspace(ctx)
		if err != nil {
			return err
		}
		if err := sc.host.OpenWorkspace(ctx, home); err != nil {
			return err
		}
		workspaceID = home
	}
	var out struct {
		Session string `json:"session"`
	}
	if err := sc.host.RunCommand(ctx, terminalsNew, workspaceID, map[string]any{"command": fix.argv, "title": fix.tab}, &out); err != nil {
		return err
	}
	sc.setup.mu.Lock()
	if sc.setup.fixes == nil {
		sc.setup.fixes = map[string]bool{}
	}
	sc.setup.fixes[out.Session] = true
	sc.setup.mu.Unlock()
	sc.storeSetupFixes(ctx)
	sc.recheckSetup()
	return nil
}

func (sc *setupChecks) storeSetupFixes(ctx context.Context) {
	if sc.host == nil {
		return
	}
	sc.setup.storeMu.Lock()
	defer sc.setup.storeMu.Unlock()
	sc.setup.mu.Lock()
	ids := slices.Sorted(maps.Keys(sc.setup.fixes))
	sc.setup.mu.Unlock()
	if err := sc.host.StorageSet(ctx, setupFixKey, ids); err != nil {
		fmt.Fprintln(os.Stderr, "agents: store setup fixes:", err)
	}
}

func (sc *setupChecks) loadSetupFixes(ctx context.Context) error {
	var ids []string
	if _, err := sc.host.StorageGet(ctx, setupFixKey, &ids); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	sessions, err := sc.host.ListSessions(ctx, "", false)
	if err != nil {
		return err
	}
	running := map[string]bool{}
	for _, s := range sessions {
		if s.State == contract.SessionStateRunning {
			running[s.ID] = true
		}
	}
	sc.setup.mu.Lock()
	sc.setup.fixes = map[string]bool{}
	for _, id := range ids {
		if running[id] {
			sc.setup.fixes[id] = true
		}
	}
	sc.setup.mu.Unlock()
	sc.storeSetupFixes(ctx)
	return nil
}

func (sc *setupChecks) homeWorkspace(ctx context.Context) (string, error) {
	list, err := sc.host.ListWorkspaces(ctx)
	if err != nil {
		return "", err
	}
	for _, w := range list {
		if w.Home {
			return w.ID, nil
		}
	}
	return "", errNoHome
}

func (sc *setupChecks) setupFixExited(ev pluginsdk.Event) {
	var p ptyEvent
	if json.Unmarshal(ev.Payload, &p) != nil {
		return
	}
	sc.setup.mu.Lock()
	ours := sc.setup.fixes[p.ID]
	delete(sc.setup.fixes, p.ID)
	sc.setup.mu.Unlock()
	if ours {
		sc.storeSetupFixes(sc.host.Own("follow a setup fix"))
		sc.recheckSetup()
	}
}

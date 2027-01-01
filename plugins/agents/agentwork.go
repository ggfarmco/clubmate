package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/claude"
	"clubmate/plugins/agents/agent/npm"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/claudecli"
)

const (
	signInTimeoutEnv = "CLUBMATE_AGENTS_SIGNIN_TIMEOUT"
	signInCheckLimit = 2 * time.Minute
	defaultAgentKey  = "agent.default"
)

var (
	errNoInstall = errors.New("this agent has nothing to install")
	errNoLogin   = errors.New("Clubmate can't open this sign-in now. Check again in a minute")
)

func (sc *setupChecks) installingFor(agentID string) func(bool) {
	return func(on bool) {
		sc.work.Installing(agentID, on)
		sc.changed()
	}
}

func (sc *setupChecks) installEnded(agentID string, err error) {
	reason := ""
	if err != nil {
		reason = runtime.InstallReason(err.Error())
		sc.backoff(agentID).fail(reason)
	} else {
		sc.backoff(agentID).clear()
	}
	sc.work.InstallEnded(agentID, reason)
	sc.changed()
}

func (sc *setupChecks) loadInstallFailures() {
	for _, id := range agent.IDs() {
		if reason := sc.backoff(id).load().Reason; reason != "" {
			sc.work.InstallEnded(id, reason)
		}
	}
}

func (sc *setupChecks) launched(agentID string, err error) {
	_, failed := errors.AsType[npm.InstallError](err)
	if !failed && (err != nil || sc.work.Facts(agentID).InstallFailed == "") {
		return
	}
	sc.installEnded(agentID, err)
	if err == nil {
		sc.recheckSetup()
	}
}

func (sc *setupChecks) install(ctx context.Context, agentID string) error {
	ag, ok := agentByID(agentID).(agent.Installer)
	if !ok {
		return errNoInstall
	}
	if !sc.work.InstallOpened(agentID) {
		return nil
	}
	sc.changed()
	ctx = pluginsdk.After(ctx)
	go func() {
		_, err := ag.Install(ctx, agent.InstallInput{StateDir: sc.stateDir, Env: agentEnv(""), Installing: func(bool) {}})
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: install:", err)
		}
		sc.installEnded(agentID, err)
		sc.recheckSetup()
	}()
	return nil
}

// claudeNeeded checks Claude when an earlier check left it out and a role has it now.
func (sc *setupChecks) claudeNeeded() {
	if st := sc.setupState(); st.checked && st.node == "" && len(st.cli) == 0 {
		sc.recheckSetup()
	}
}

func (sc *setupChecks) signInClaude() error {
	cli := sc.signInCLI()
	if len(cli.Argv) == 0 {
		return sc.installThenSignIn()
	}
	if ctx, cancel, ok := sc.openSignIn(claude.ID); ok {
		go sc.runSignIn(ctx, cancel, cli)
	}
	return nil
}

// installThenSignIn is the first press of Sign in on a Mac where Clubmate left Claude alone until now.
func (sc *setupChecks) installThenSignIn() error {
	facts := sc.work.Facts(claude.ID)
	if facts.Installing {
		return nil
	}
	if st := sc.setupState(); sc.work.Asked(claude.ID) && facts.InstallFailed == "" || !st.checked || st.node != "" || claudecli.Offline() || forcedState() != "" {
		return errNoLogin
	}
	sc.work.Ask(claude.ID)
	sc.backoff(claude.ID).clear()
	choosing := sc.core.choiceOpen()
	go func() {
		<-sc.recheckSetup()
		st := sc.setupState()
		dropped := choosing && !sc.core.picked(claude.ID)
		if len(st.cli) == 0 || !st.signedOut() || dropped {
			return
		}
		logError("sign in to Claude after its install", sc.signInClaude())
	}()
	return nil
}

func (sc *setupChecks) openSignIn(agentID string) (context.Context, context.CancelFunc, bool) {
	ctx, cancel := context.WithTimeout(sc.host.Own("sign in to an agent"), envDelay(signInTimeoutEnv, browserSignInTimeout))
	if !sc.work.SignInOpened(agentID, cancel) {
		cancel()
		return nil, nil, false
	}
	sc.changed()
	return ctx, cancel, true
}

func (sc *setupChecks) runSignIn(ctx context.Context, cancel context.CancelFunc, cli runtime.CLI) {
	defer cancel()
	failure := ""
	defer func() {
		sc.work.SignInEnded(claude.ID, failure)
		sc.changed()
	}()
	stderr, err := cli.Login(ctx, sc.groups)
	end := runtime.EndSignIn(ctx.Err(), err)
	end.Output = stderr
	if end.Canceled {
		sc.recheckSetup()
		return
	}
	sc.work.SignInExited(claude.ID)
	sc.changed()
	end.Login, end.Waits = sc.proveSignIn()
	failure = end.Failure()
}

func (sc *setupChecks) proveSignIn() (runtime.Login, bool) {
	ctx, cancel := context.WithTimeout(sc.host.Own("check the sign-in"), signInCheckLimit)
	defer cancel()
	sc.login.Reset()
	awaitRun(ctx, sc.recheckSetup())
	if sc.core.signInWaits(claude.ID) {
		awaitRun(ctx, sc.login.Check())
	}
	return sc.setupState().login, sc.core.signInWaits(claude.ID)
}

func awaitRun(ctx context.Context, done <-chan struct{}) {
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (sc *setupChecks) signedIn(agentID string) {
	if sc.work.SignedIn(agentID) {
		sc.changed()
	}
	if agentID == claude.ID && sc.setupState().signedOut() {
		sc.recheckSetup()
	}
}

func (sc *setupChecks) watchedCLI(argv []string) runtime.CLI {
	if own := os.Getenv(loginCLIEnv); own != "" {
		return loginCLI([]string{own})
	}
	if len(argv) == 0 || claudecli.Offline() || forcedState() != "" {
		return runtime.CLI{}
	}
	return loginCLI(argv)
}

func (sc *setupChecks) signInCLI() runtime.CLI {
	argv := sc.setupState().cli
	if cli := sc.watchedCLI(argv); len(cli.Argv) > 0 || len(argv) == 0 || forcedState() == "" {
		return cli
	}
	return loginCLI(argv)
}

func (a *app) signInAgent(agentID string) error {
	if agentID == claude.ID {
		return a.setupChecks.signInClaude()
	}
	for _, s := range a.allSessions() {
		if id, facts := s.signInFacts(agentID); id == "" || !runtime.Waits(a.asked(id, facts)) {
			continue
		}
		if method := agentByID(agentID).Auth().MethodID; method != "" {
			return a.browserSignIn(s.snapshot(), method)
		}
	}
	a.agentsMoved()
	return nil
}

func (a *app) asked(sid string, facts runtime.Session) runtime.Session {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	_, facts.Asked = a.auth[sid]
	return facts
}

func (a *app) agentsMoved() {
	a.agentsChanged()
	a.kickAll()
}

func (a *app) agentFacts(agentID string, installed, ran bool) runtime.AgentFacts {
	f := a.setupChecks.work.Facts(agentID)
	st := a.setupChecks.setupState()
	_, needsNode := agentByID(agentID).(agent.Installer)
	f.NoNode, f.Installed, f.Ran = needsNode && st.node != "", installed, ran
	f.Waits = a.signInWaits(agentID)
	if agentID == claude.ID {
		f.Checking, f.SignedIn, f.SignedOut = !st.checked, st.login.In, st.signedOut()
	}
	return f
}

func (a *app) pick() string {
	return runtime.Start{Pick: a.storedDefault(a.host.Own("read the default agent"), defaultAgentKey), ByUser: true}.ID(agent.Default(), agent.IDs())
}

func (a *app) picked(agentID string) bool {
	return a.pick() == agentID
}

func (a *app) setPick(ctx context.Context, agentID string) error {
	if _, ok := agent.Get(agentID); !ok {
		return agent.Unknown(agentID)
	}
	if err := a.storeDefault(ctx, defaultAgentKey, agentID); err != nil {
		return err
	}
	a.setupChecks.claudeNeeded()
	a.setupChecks.changed()
	return nil
}

func (a *app) claudeUse(ctx context.Context) runtime.ClaudeUse {
	return rolesPart(a).claudeUse(ctx, runtime.ClaudeFacts{
		ChoiceOpen: a.choiceOpen(), Named: a.storedDefault(ctx, defaultAgentKey) == claude.ID, Installed: a.agentInstalled(claude.ID), HasAccount: claude.HasAccount(),
	})
}

func (a *app) choiceOpen() bool {
	return a.firstSteps.firstRun.get().ChoiceOpen
}

// asksSignIn asks the agent itself if somebody is signed in. A process that already runs can remember an account that is gone, so
// a new one answers. An agent that nobody can ask here counts as signed in.
func (a *app) asksSignIn(ctx context.Context, ag agent.Agent) (bool, error) {
	if ag.ID() == claude.ID {
		return a.setupChecks.claudeSignedIn(ctx, a.envDrop.droppedFor(ag))
	}
	if _, asks := ag.(agent.LimitReader); !asks {
		return true, nil
	}
	if os.Getenv(agent.CommandEnv(ag.ID())) == "" {
		var here bool
		if ag, here = anyRoute(a.stateDir, ag); !here {
			return false, fmt.Errorf("%s has to be installed again", ag.Label())
		}
	}
	conn, done, err := a.sideConn(ctx, ag, a.stateDir, func(bool) {}, nil)
	if err != nil {
		return false, err
	}
	defer done()
	asker, ok := conn.(harness.AccountAsker)
	if !ok {
		return true, nil
	}
	in, err := asker.HasAccount(ctx)
	switch {
	case err != nil:
		return false, err
	case in:
		a.usage.SignedIn(ag.ID())
	default:
		a.usage.FoundSignedOut(ag.ID())
	}
	return in, nil
}

// claudeSignedIn asks the Claude that Clubmate installed, in the environment that its sessions get, so the answer is about the
// account of the next session. It never looks in PATH, so it works on a Linux server too. An answer that differs from the one of the
// last setup check takes its place: nothing else follows the account when Claude is not the main agent, or on Linux.
func (sc *setupChecks) claudeSignedIn(ctx context.Context, drop []string) (bool, error) {
	cli := runtime.CLI{}
	switch own := os.Getenv(loginCLIEnv); {
	case own != "":
		cli = loginCLI([]string{own})
	case os.Getenv(commandEnv) != "" || forcedState() != "":
		return true, nil // a stand-in, with no account
	case !claude.New().Installed(sc.stateDir):
		return false, errors.New("Claude has to be installed again")
	default:
		l, err := claude.New().Install(ctx, agent.InstallInput{StateDir: sc.stateDir, Env: agentEnv("", drop...), Installing: func(bool) {}})
		if err != nil {
			return false, err
		}
		cli = runtime.CLI{Argv: append(l.Argv, "--cli"), Env: l.Env}
	}
	login := cli.Status(ctx)
	if !login.Known {
		return false, errors.New("Claude did not tell its sign-in")
	}
	sc.setup.mu.Lock()
	moved := sc.setup.state.signedOut() == login.In
	if moved {
		sc.setup.state.login = login
	}
	sc.setup.mu.Unlock()
	if moved {
		sc.changed()
	}
	return login.In, nil
}

// knownOut says that the agent had nobody signed in when it was last asked.
func (a *app) knownOut(agentID string) bool {
	return a.usage.SignedOut(agentID) || agentID == claude.ID && a.setupChecks.setupState().signedOut()
}

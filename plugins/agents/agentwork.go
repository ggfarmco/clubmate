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

func (sc *setupChecks) signInClaude() error {
	cli := sc.signInCLI()
	if len(cli.Argv) == 0 {
		return errNoLogin
	}
	if ctx, cancel, ok := sc.openSignIn(claude.ID); ok {
		go sc.runSignIn(ctx, cancel, cli)
	}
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
	return runtime.Start{Pick: a.storedDefault(a.host.Own("read the default agent"), defaultAgentKey), ByUser: true}.ID(agentClaude, agent.IDs())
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
	a.setupChecks.changed()
	return nil
}

func (a *app) choiceOpen() bool {
	return a.firstSteps.firstRun.get().ChoiceOpen
}

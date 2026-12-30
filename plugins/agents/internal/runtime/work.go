package runtime

import (
	"context"
	"errors"
	"sync"
)

type Work struct {
	mu     sync.Mutex
	agents map[string]agentWork
}

type agentWork struct {
	installing    bool
	installFailed string
	phase         SignInPhase
	cancel        context.CancelFunc
	signInFailed  string
	asked         bool
}

func EndSignIn(stopped, err error) SignInEnd {
	return SignInEnd{Canceled: errors.Is(stopped, context.Canceled), Late: errors.Is(stopped, context.DeadlineExceeded), Failed: err != nil}
}

func (w *Work) Facts(agentID string) AgentFacts {
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.agents[agentID]
	return AgentFacts{Installing: a.installing, InstallFailed: a.installFailed, SignIn: a.phase, SignInFailed: a.signInFailed}
}

func (w *Work) Installing(agentID string, on bool) {
	w.change(agentID, func(a *agentWork) {
		a.installing = on
		if on {
			a.installFailed = ""
		}
	})
}

func (w *Work) InstallOpened(agentID string) bool {
	opened := false
	w.change(agentID, func(a *agentWork) {
		opened = !a.installing
		a.installing, a.installFailed, a.asked = true, "", true
	})
	return opened
}

// Asked says if the user asked for the install of an agent.
func (w *Work) Asked(agentID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.agents[agentID].asked
}

func (w *Work) Ask(agentID string) {
	w.change(agentID, func(a *agentWork) { a.asked = true })
}

func (w *Work) InstallEnded(agentID, failure string) {
	w.change(agentID, func(a *agentWork) { a.installing, a.installFailed = false, failure })
}

func (w *Work) SignInOpened(agentID string, cancel context.CancelFunc) bool {
	opened := false
	w.change(agentID, func(a *agentWork) {
		if a.phase != SignInNone {
			return
		}
		opened = true
		a.phase, a.cancel, a.signInFailed = SignInOpen, cancel, ""
	})
	return opened
}

func (w *Work) SignInExited(agentID string) {
	w.change(agentID, func(a *agentWork) { a.phase, a.cancel = SignInChecking, nil })
}

func (w *Work) SignInEnded(agentID, failure string) {
	w.change(agentID, func(a *agentWork) { a.phase, a.cancel, a.signInFailed = SignInNone, nil, failure })
}

func (w *Work) SignedIn(agentID string) bool {
	failed := false
	w.change(agentID, func(a *agentWork) { failed, a.signInFailed = a.signInFailed != "", "" })
	return failed
}

func (w *Work) CancelSignIn(agentID string) {
	w.mu.Lock()
	cancel := w.agents[agentID].cancel
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *Work) Stop() {
	w.mu.Lock()
	var cancels []context.CancelFunc
	for _, a := range w.agents {
		if a.cancel != nil {
			cancels = append(cancels, a.cancel)
		}
	}
	w.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (w *Work) change(agentID string, fn func(*agentWork)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.agents[agentID]
	fn(&a)
	if w.agents == nil {
		w.agents = map[string]agentWork{}
	}
	w.agents[agentID] = a
}

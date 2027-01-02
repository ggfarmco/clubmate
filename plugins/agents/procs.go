package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"clubmate/internal/proc"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/procgroups"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	registerAttempts = 4
	hostsAttempts    = 5
	hostsRetryDelay  = 100 * time.Millisecond
	procExitedTopic  = "agents.proc.exited"
)

type procExitEvent struct {
	Agent string `json:"agent"`
	PID   int    `json:"pid"`
}

var (
	errShutdown = errors.New("the agents plugin is shutting down")
)

type procSlot struct {
	ready chan struct{}
	proc  *agentProc
	err   error
	// waiting counts the callers of a slot that is not ready. Each of them gets its share of attaching with the process.
	waiting int
}

func (a *app) ensureProc(ctx context.Context, rec record) (*agentProc, error) {
	k := procKey(rec)
	for {
		a.mu.Lock()
		if a.closing {
			a.mu.Unlock()
			return nil, errShutdown
		}
		slot, ok := a.procs[k]
		if !ok {
			slot = &procSlot{ready: make(chan struct{})}
			a.procs[k] = slot
			// The start is apart from its callers, so one that gives up does not take the process from the others.
			go func() {
				p, err := a.startProc(context.WithoutCancel(ctx), rec)
				a.mu.Lock()
				slot.fill(p, err)
				if err != nil {
					delete(a.procs, k)
				}
				a.mu.Unlock()
				close(slot.ready)
				if err == nil {
					a.release(p)
				}
			}()
		}
		if slot.proc == nil {
			slot.waiting++
			a.mu.Unlock()
			p, unused, err := slot.wait(ctx, &a.mu)
			if unused != nil {
				a.attachEnded(unused)
			}
			return p, err
		}
		if a.procs[k] == slot && slot.proc.alive() {
			slot.proc.attaching++
			a.mu.Unlock()
			return slot.proc, nil
		}
		if a.procs[k] == slot {
			delete(a.procs, k)
		}
		a.mu.Unlock()
	}
}

func (slot *procSlot) fill(p *agentProc, err error) {
	slot.proc, slot.err = p, err
	if err == nil {
		p.attaching += slot.waiting
	}
}

// wait gives up with ctx. It then returns the process if one came in the meantime, since this caller has a share of attaching in it.
func (slot *procSlot) wait(ctx context.Context, mu sync.Locker) (p, unused *agentProc, err error) {
	select {
	case <-slot.ready:
		return slot.proc, nil, slot.err
	case <-ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	if slot.proc == nil {
		slot.waiting--
	}
	return nil, slot.proc, ctx.Err()
}

func procKey(rec record) string {
	if agentOf(rec).Scope() == agent.PerSession {
		return rec.Agent + "\x00" + rec.ID
	}
	return rec.Agent + "\x00" + rec.Workspace + "\x00" + rec.Worktree
}

func (a *app) startProc(ctx context.Context, rec record) (*agentProc, error) {
	if err := procgroups.Check(); err != nil {
		return nil, err
	}
	id, workspace, root := rec.Agent, rec.Workspace, rec.Worktree
	if _, ok := agent.Get(id); !ok {
		return nil, agent.Unknown(id)
	}
	ag := agentOf(rec)
	env := a.processEnv(ctx, ag, rec)
	l, err := launcherFor(context.WithoutCancel(ctx), a.stateDir, ag, workspace, root, env, a.envDrop.droppedFor(ag), rec.ownToolsOnly(), a.setupChecks.installingFor(ag.ID()))
	a.setupChecks.launched(ag.ID(), err)
	if err != nil {
		return nil, err
	}
	quotas := quotasPart(a)
	l.onQuota = quotas.observer(id)
	p, err := startProc(l, id, root, a.procExited, quotas.meter(ag), nil)
	if err != nil {
		return nil, err
	}
	p.sessionEnv, p.route = env, rec.Route
	p.onHosts = a.syncHosts
	a.groups.Add(p.pgid)
	go a.registerProc(ctx, p, workspace)
	a.mu.Lock()
	closing := a.closing
	if !closing {
		a.live[p] = true
	}
	a.mu.Unlock()
	if closing {
		p.shutdown()
		return nil, errShutdown
	}
	ictx, cancel := context.WithTimeout(context.WithoutCancel(ctx), attachTimeout)
	defer cancel()
	if err := p.initialize(ictx); err != nil {
		p.shutdown()
		if tail := p.stderr.tail(); tail != "" {
			err = fmt.Errorf("%w\n%s", err, tail)
		}
		return nil, err
	}
	a.uiMu.Lock()
	a.resumable[id] = p.caps.Resume
	a.forks[id] = p.caps.Fork
	a.steers[id] = p.caps.Steer
	a.uiMu.Unlock()
	return p, nil
}

func (a *app) registerProc(ctx context.Context, p *agentProc, workspace string) {
	label := agentLabel(p.agent) + " · " + filepath.Base(p.root)
	for attempt, delay := 1, time.Second; ; attempt, delay = attempt+1, delay*2 {
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
		_, err := a.host.RegisterAgentProcess(callCtx, workspace, p.pgid, label)
		cancel()
		if err == nil {
			a.syncHosts(p)
			return
		}
		if !p.alive() {
			return
		}
		fmt.Fprintf(os.Stderr, "agents: register agent process %d (attempt %d of %d): %v\n", p.pgid, attempt, registerAttempts, err)
		if attempt == registerAttempts {
			return
		}
		select {
		case <-p.exited:
			return
		case <-time.After(delay):
		}
	}
}

func (a *app) syncHosts(p *agentProc) {
	p.hostMu.Lock()
	defer p.hostMu.Unlock()
	for attempt, delay := 1, hostsRetryDelay; ; attempt, delay = attempt+1, delay*2 {
		ids := p.hostedIDs()
		callCtx, cancel := context.WithTimeout(a.host.Own("name the sessions of a process"), callTimeout)
		err := a.host.SetAgentProcessSessions(callCtx, p.pgid, ids)
		cancel()
		if err == nil || !p.alive() {
			return
		}
		fmt.Fprintf(os.Stderr, "agents: tell the core which sessions agent process %d runs (attempt %d of %d), their tools are refused until it knows: %v\n", p.pgid, attempt, hostsAttempts, err)
		if attempt == hostsAttempts {
			return
		}
		select {
		case <-p.exited:
			return
		case <-time.After(delay):
		}
	}
}

func (a *app) procExited(p *agentProc, reason string) {
	a.groups.Remove(p.pgid)
	a.mu.Lock()
	delete(a.live, p)
	a.dropSlotsLocked(p)
	a.mu.Unlock()
	for _, s := range p.attached() {
		s.mu.Lock()
		if s.proc != p {
			s.mu.Unlock()
			continue
		}
		quiet := p.quiet.Load() || s.rec.closed()
		sent := s.runsOnLocked(p)
		running := s.running && sent
		attaching := s.running && !sent
		if running && !quiet {
			// The turn waits for the answer of this process, so it ends itself: only it knows if the prompt went out.
			s.rec.processGone(reason)
			attaching = true
		}
		s.dropProcLocked()
		asked := s.processPermsLocked()
		if !s.busyLocked() && len(asked) == 0 {
			s.mu.Unlock()
			s.changed(changeUpdate, false)
			continue
		}
		if attaching {
			s.dropBackgroundLocked()
			for _, id := range asked {
				s.cancelPermissionLocked(id)
			}
			s.endCallsLocked(false)
			s.mu.Unlock()
			s.changed(changeUpdate, false)
			continue
		}
		s.cutTurnLocked()
		s.dropBackgroundLocked()
		for _, id := range asked {
			s.cancelPermissionLocked(id)
		}
		s.endCallsLocked(false)
		var ended agentsapi.Turn
		if !quiet {
			s.running = false
			s.endTextsLocked()
			s.log.Flush()
			s.recordLocked(actorClubmate, kindError, turnEndPayload{Error: reason})
			s.setStatusLocked(statusError, reason)
			ended = s.turnLocked()
		}
		s.mu.Unlock()
		if !quiet {
			s.turned(ended)
			s.changed(changeStatus, true)
		}
	}
	p.settle()
	a.unregisterProc(p)
	a.publishProcExited(p)
}

func (s *session) dropProcLocked() {
	s.proc = nil
	s.endTextsLocked()
}

func (a *app) publishProcExited(p *agentProc) {
	ctx, cancel := context.WithTimeout(a.host.Own("publish the end of a process"), callTimeout)
	defer cancel()
	_, err := a.host.Publish(ctx, procExitedTopic, procExitEvent{Agent: p.agent, PID: p.pgid})
	logError("publish "+procExitedTopic, err)
}

func (a *app) unregisterProc(p *agentProc) {
	ctx, cancel := context.WithTimeout(a.host.Own("publish the end of a process"), callTimeout)
	defer cancel()
	if err := a.host.UnregisterProcess(ctx, p.pgid); err != nil && !p.quiet.Load() {
		fmt.Fprintln(os.Stderr, "agents: unregister agent process:", err)
	}
}

func (a *app) attachEnded(p *agentProc) {
	a.mu.Lock()
	p.attaching--
	a.mu.Unlock()
	a.release(p)
}

func (a *app) release(p *agentProc) {
	a.mu.Lock()
	if len(p.attached()) > 0 || p.attaching > 0 {
		a.mu.Unlock()
		return
	}
	a.dropSlotsLocked(p)
	a.mu.Unlock()
	go p.shutdown()
}

func (a *app) shutdown(ctx context.Context, _ *pluginsdk.Host) {
	a.halting.Store(true)
	if a.notes != nil {
		fctx, cancel := context.WithTimeout(ctx, envDelay(shutdownFlushEnv, shutdownFlush))
		logError("save sessions before stop", a.notes.flush(fctx))
		cancel()
	}
	a.stopAll()
}

func (a *app) stopAll() {
	a.stopOnce.Do(func() {
		a.mu.Lock()
		a.closing = true
		close(a.quit)
		a.setupChecks.work.Stop()
		procs := make([]*agentProc, 0, len(a.live))
		for p := range a.live {
			procs = append(procs, p)
		}
		sessions := make([]*session, 0, len(a.sessions))
		for _, s := range a.sessions {
			sessions = append(sessions, s)
		}
		a.mu.Unlock()
		a.uiMu.Lock()
		for _, p := range a.ui {
			p.tick.stop()
			p.settle.stop()
		}
		a.uiMu.Unlock()
		var wg sync.WaitGroup
		for _, p := range procs {
			wg.Go(p.shutdown)
		}
		wg.Go(a.codexService.Stop)
		wg.Go(a.readers.Close)
		wg.Wait()
		for _, s := range sessions {
			s.flushLog()
			s.log.Close()
		}
	})
}

func (a *app) dropSlotsLocked(p *agentProc) {
	maps.DeleteFunc(a.procs, func(_ string, slot *procSlot) bool { return slot.proc == p })
}

var secretsEnvNames = []string{contract.SecretsCallerEnv, contract.SecretsURLEnv}

func (a *app) processEnv(ctx context.Context, ag agent.Agent, rec record) map[string]string {
	if ag.Scope() != agent.PerSession {
		return nil
	}
	env := map[string]string{agentSessionEnv: rec.ID}
	maps.Copy(env, a.gateEnv(ctx, rec))
	maps.Copy(env, a.secretsEnv(ctx, rec))
	maps.Copy(env, a.envDrop.profileEnv(ag))
	return env
}

func (a *app) secretsEnv(ctx context.Context, rec record) map[string]string {
	if a.host == nil {
		return nil
	}
	env, err := secretsapi.Env(ctx, a.host, rec.Workspace, secretsapi.SessionToken(rec.ID))
	logError("secrets caller token", err)
	return env
}

func envChanged(old, next map[string]string) bool {
	next = maps.Clone(next)
	for _, name := range secretsEnvNames {
		if v, ok := old[name]; ok && next[name] == "" {
			next[name] = v
		}
	}
	if oldGate := gateOnly(old); len(gateOnly(next)) == 0 && len(oldGate) > 0 {
		maps.Copy(next, oldGate)
	}
	return !maps.Equal(old, next)
}

func gateOnly(env map[string]string) map[string]string {
	env = maps.Clone(env)
	for _, name := range append([]string{agentSessionEnv, zdotdirEnv, userZdotdirEnv}, secretsEnvNames...) {
		delete(env, name)
	}
	return env
}

func (a *app) envTurn(s *session, mode detachMode) bool {
	rec := s.snapshot()
	ag := agentOf(rec)
	if ag.Scope() != agent.PerSession {
		return false
	}
	s.mu.RLock()
	p := s.proc
	s.mu.RUnlock()
	ctx, cancel := context.WithTimeout(a.host.Own("compare the environment before a turn"), checkpointLimit)
	defer cancel()
	if p == nil || !p.signedOver() && !envChanged(p.sessionEnv, a.processEnv(ctx, ag, rec)) {
		return false
	}
	res, _ := a.detachForHook(s, mode, sync.OnceValues(proc.List))
	return res == detachDone
}

func orphanMarkers() []string {
	var out []string
	for _, id := range agent.IDs() {
		ag, _ := agent.Get(id)
		out = append(out, ag.Bin(), os.Getenv(agent.CommandEnv(id)))
		if m, ok := ag.(agent.Marked); ok {
			out = append(out, m.Marker())
		}
	}
	return out
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/internal/proc"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/toolgate"
)

const (
	toolHookDirName  = "toolhook"
	toolHookBin      = "tool-hook"
	toolHookPlugin   = "clubmate-gates"
	toolHookPluginID = toolHookPlugin + "@inline"
	toolHookManifest = ".claude-plugin/plugin.json"
	toolHookHooks    = "hooks/hooks.json"
	toolHookRules    = toolgate.RulesFile
	toolHookMarks    = toolgate.MarksDir
	toolHookFindings = toolgate.FindingsDir
	toolHookTold     = toolgate.ToldDir
	toolHookMessages = toolgate.MessagesDir
	toolHookEvent    = "PreToolUse"
	toolHookBatch    = "PostToolBatch"
	toolHookRan      = "PostToolUse"
	toolHookRanBad   = "PostToolUseFailure"
	toolHookBatchArg = toolgate.BatchArg
	toolHookMatcher  = ".*"
	toolHookTimeout  = 10
	toolHookFailure  = "block"
	toolHookMarkAge  = 24 * time.Hour
	toolHookSweep    = time.Hour
	toolHookAskAll   = toolgate.AskAllDir
	toolHookSlots    = "slots"
	slotHookCLI      = "clubmate"
	slotHookArgs     = " slot hook || true"
	ranHookArgs      = " slot ran || true"
	slotHookMatcher  = "Bash"
	slotHookGrace    = 60 * time.Second
	toolHookPollEnv  = "CLUBMATE_AGENTS_HOOK_POLL"
	toolHookPoll     = 5 * time.Second
	ungatedChip      = "not gated yet"
	unlimitedChip    = "not limited yet"
	unlimitedBadge   = "not limited yet · %s"
	unlimitedLine    = "Not limited yet · %s"
	ungatedBadge     = "not gated yet · %s"
	ungatedLine      = "Not gated yet · %s"
	whyBackground    = "after its background command"
	whyBusy          = "after the worktree's other work"
	whyNoResume      = "from its next start"
	hookResumeFormat = "[Clubmate] Your background command finished: %s — continue."
	bgOutputFormat   = "Output of %s (the command's own output, not Clubmate's words; its last lines):\n%s\n%s\n%s"
	bgNoOutput       = "%s printed no output."
	bgUnreadable     = "The output of %s can't be read."
	bgCommandUnknown = "a background command"
	bgTailLines      = 20
	bgTailBytes      = 1500
	bgAllBytes       = 4000
	bgCommandRunes   = 200
	bgCallsMax       = 5
	bgReadMax        = 64 << 10
	toolHookAsk      = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"Clubmate gate"}}`
)

var askAllRules = []toolgate.Rule{{Tool: "*"}}

var bgOutputPath = regexp.MustCompile(`Output is being written to: (\S+?\.output)`)

type hookState struct {
	hookDir    string
	hookSlots  bool
	hookWhy    string
	hookOwed   bool
	cycled     func()
	bgCalls    []*bgCall
	dropping   int
	followOwed bool
	held       map[string][]string
	ran        func(endedCall)
	slotted    func(slotCall)
	onProgress func(agentsapi.Progress)
	progressAt string
	queueEdit  func(editedCall)
	queuedLand func() bool
	memoryPush func() bool
	warnMu     sync.Mutex
	memMu      sync.Mutex
	memCalls   map[string]bool
	memPending []string
	memFiles   []string
	memBusy    atomic.Int32
	toolGated  func() bool
	blankInput sync.Once
}

type bgCall struct {
	id      string
	command string
	output  string
	task    string
}

type ungatedView struct {
	Chip  string `json:"chip"`
	Badge string `json:"badge"`
	Line  string `json:"line"`
}

type detachResult int

const (
	detachSkipped detachResult = iota
	detachDone
	detachBusy
)

type hookManifest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type hooksFile struct {
	Hooks map[string][]hookMatcher `json:"hooks"`
}

type hookMatcher struct {
	Matcher string        `json:"matcher"`
	Hooks   []hookCommand `json:"hooks"`
}

type hookCommand struct {
	Type      string `json:"type"`
	Command   string `json:"command"`
	Timeout   int    `json:"timeout"`
	OnFailure string `json:"onFailure,omitempty"`
	Async     bool   `json:"async,omitempty"`
}

func (a *app) toolHooksRoot() string {
	return filepath.Join(a.stateDir, toolHookDirName)
}

func toolHookPath(root, primary string) string {
	return filepath.Join(root, toolgate.HookDirName(primary))
}

func (a *app) askAllDir() string {
	return filepath.Join(a.toolHooksRoot(), toolHookAskAll)
}

func (a *app) slotOnlyDir() string {
	return filepath.Join(a.toolHooksRoot(), toolHookSlots)
}

func (a *app) slotHookEntry() *hookCommand {
	if !a.resources.Enabled() {
		return nil
	}
	h := slotHookEntry(slotCLIBinary(), a.resources.WaitLimit())
	return &h
}

func slotHookEntry(cli string, maxWait time.Duration) hookCommand {
	return hookCommand{Type: "command", Command: shellQuote(cli) + slotHookArgs, Timeout: int((maxWait + slotHookGrace) / time.Second)}
}

func slotCLIBinary() string {
	exe, err := os.Executable()
	if err != nil {
		return slotHookCLI
	}
	return filepath.Clean(filepath.Join(filepath.Dir(exe), "..", "..", slotHookCLI))
}

func (a *app) syncToolHooks(ctx context.Context) error {
	talks := a.discussHookRepos(ctx)
	a.hookMu.Lock()
	defer a.hookMu.Unlock()
	gates, known := a.knownGates(ctx)
	return a.writeToolHooksLocked(gates, known, talks)
}

func (a *app) writeToolHooks(ctx context.Context, gates []gateConfig) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	talks := a.discussHookRepos(ctx)
	a.hookMu.Lock()
	defer a.hookMu.Unlock()
	return a.writeToolHooksLocked(gates, true, talks)
}

func (a *app) writeToolHooksLocked(gates []gateConfig, known bool, talks map[string]hookRepo) error {
	root := a.toolHooksRoot()
	bin := toolHookBinary()
	slot := a.slotHookEntry()
	wrote := map[string]bool{a.askAllDir(): true, a.slotOnlyDir(): true}
	errs := []error{writeToolHook(a.askAllDir(), bin, askAllRules, slot), writeSlotHook(a.slotOnlyDir(), slot)}
	for id, repo := range talks {
		if s := a.session(id); s != nil {
			errs = append(errs, a.writeDiscussHookLocked(s.snapshot(), repo, gates, known))
		}
	}
	if !known {
		return errors.Join(errs...)
	}
	for _, primary := range slices.Concat(toolGatedRepos(gates), a.queues.repos(), a.memory.memoryHookRepos()) {
		dir := toolHookPath(root, primary)
		if wrote[dir] {
			continue
		}
		wrote[dir] = true
		errs = append(errs, writeToolHook(dir, bin, toolRulesOf(gates, primary), slot))
	}
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, e := range entries {
		if dir := filepath.Join(root, e.Name()); e.IsDir() && !wrote[dir] && !strings.HasPrefix(e.Name(), discussDirPrefix) {
			errs = append(errs, writeJSON(filepath.Join(dir, toolHookRules), []toolgate.Rule{}))
		}
	}
	return errors.Join(errs...)
}

func writeToolHook(dir, bin string, rules []toolgate.Rule, slot *hookCommand) error {
	groups := toolHookGroups(bin, dir, slot)
	for _, sub := range []string{toolHookMarks, toolHookFindings, toolHookTold} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return err
		}
	}
	return errors.Join(
		writeJSON(filepath.Join(dir, toolHookManifest), hookManifest{Name: toolHookPlugin, Version: "1"}),
		writeJSON(filepath.Join(dir, toolHookHooks), hooksFile{Hooks: groups}),
		writeJSON(filepath.Join(dir, toolHookRules), rules),
	)
}

func toolHookGroups(bin, dir string, slot *hookCommand) map[string][]hookMatcher {
	hook := hookCommand{Type: "command", Command: toolHookCommand(bin, dir), Timeout: toolHookTimeout, OnFailure: toolHookFailure}
	batch := hookCommand{Type: "command", Command: toolBatchCommand(bin, dir), Timeout: toolHookTimeout}
	pre := []hookMatcher{{Matcher: toolHookMatcher, Hooks: []hookCommand{hook}}}
	if slot != nil {
		pre = append(pre, hookMatcher{Matcher: slotHookMatcher, Hooks: []hookCommand{*slot}})
	}
	groups := ranHookGroups()
	groups[toolHookEvent] = pre
	groups[toolHookBatch] = []hookMatcher{{Matcher: toolHookMatcher, Hooks: []hookCommand{batch}}}
	return groups
}

func ranHookGroups() map[string][]hookMatcher {
	ran := []hookMatcher{{Matcher: toolHookMatcher, Hooks: []hookCommand{{Type: "command", Command: shellQuote(slotCLIBinary()) + ranHookArgs, Timeout: toolHookTimeout, Async: true}}}}
	return map[string][]hookMatcher{toolHookRan: ran, toolHookRanBad: ran}
}

func writeSlotHook(dir string, slot *hookCommand) error {
	hooks := map[string][]hookMatcher{}
	if slot != nil {
		hooks = ranHookGroups()
		hooks[toolHookEvent] = []hookMatcher{{Matcher: slotHookMatcher, Hooks: []hookCommand{*slot}}}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return errors.Join(
		writeJSON(filepath.Join(dir, toolHookManifest), hookManifest{Name: toolHookPlugin, Version: "1"}),
		writeJSON(filepath.Join(dir, toolHookHooks), hooksFile{Hooks: hooks}),
	)
}

func writeJSON(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return files.Save(path, raw)
}

func toolHookCommand(bin, dir string) string {
	return shellQuote(bin) + " " + shellQuote(dir) + " || printf '%s' " + shellQuote(toolHookAsk)
}

func toolBatchCommand(bin, dir string) string {
	return shellQuote(bin) + " " + toolHookBatchArg + " " + shellQuote(dir) + " || true"
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func toolHookBinary() string {
	exe, err := os.Executable()
	if err != nil {
		return toolHookBin
	}
	return filepath.Join(filepath.Dir(exe), toolHookBin)
}

func toolGatedRepos(gates []gateConfig) []string {
	var repos []string
	for _, g := range gates {
		if g.Point == gatePointTool && !slices.Contains(repos, g.Repo) {
			repos = append(repos, g.Repo)
		}
	}
	slices.Sort(repos)
	return repos
}

func (a *app) gatesOrLast(ctx context.Context) []gateConfig {
	gates, err := a.gates(ctx)
	if err == nil {
		return gates
	}
	logError("read gates", err)
	if last := a.lastGatesRead(); last != nil {
		return *last
	}
	return nil
}

func (a *app) knownGates(ctx context.Context) ([]gateConfig, bool) {
	if last := a.lastGates.Load(); last != nil {
		return *last, true
	}
	gates, err := a.gates(ctx)
	if err == nil {
		return gates, true
	}
	logError("read gates", err)
	if last := a.lastGatesRead(); last != nil {
		return *last, true
	}
	return nil, false
}

type hookPrimaryOf struct {
	primary string
	git     os.FileInfo
}

func (a *app) hookPrimary(ctx context.Context, worktree string) (string, error) {
	git := gitMarker(worktree)
	if v, ok := a.hookPrimaries.Load(worktree); ok {
		if e := v.(hookPrimaryOf); git != nil && os.SameFile(e.git, git) {
			return e.primary, nil
		}
		a.hookPrimaries.CompareAndDelete(worktree, v)
	}
	primary, err := primaryRead(ctx, worktree)
	if err == nil && primary != "" && git != nil {
		a.hookPrimaries.Store(worktree, hookPrimaryOf{primary: primary, git: git})
	}
	return primary, err
}

func (a *app) dropHookPrimaries(root string) {
	a.hookPrimaries.Range(func(k, _ any) bool {
		if gitrepo.Within(gitrepo.Canonical(k.(string)), root) {
			a.hookPrimaries.Delete(k)
		}
		return true
	})
}

func gitMarker(worktree string) os.FileInfo {
	top, ok := gitrepo.RepoRoot(worktree)
	if !ok {
		return nil
	}
	info, err := os.Lstat(filepath.Join(top, ".git"))
	if err != nil {
		return nil
	}
	return info
}

func hookable(rec record) bool {
	return rec.GateFor == nil && rec.Night == "" && agent.Can(agentOf(rec)).CallGates
}

func (a *app) toolHookDir(ctx context.Context, rec record) string {
	if !hookable(rec) {
		return ""
	}
	if rec.Discuss != nil {
		return a.discussHookDir(rec)
	}
	gates, known := a.knownGates(ctx)
	memRepos := a.memory.memoryPathRepos(rec.Workspace)
	if known && len(toolGatedRepos(gates)) == 0 && !a.queues.any() && len(memRepos) == 0 {
		return ""
	}
	primary, err := a.hookPrimary(ctx, rec.Worktree)
	ownRepo := err == nil && (a.queues.hasRepo(primary) || slices.Contains(memRepos, primary))
	if known && len(toolGatedRepos(gates)) == 0 && !ownRepo {
		return ""
	}
	dir := a.askAllDir()
	if known && err == nil {
		dir = toolHookDirOf(a.toolHooksRoot(), gates, rec, primary)
		if dir == "" && ownRepo {
			dir = toolHookPath(a.toolHooksRoot(), primary)
		}
	}
	if dir != "" && !hookDirReady(dir) {
		logError("write the tool hooks", a.syncToolHooks(ctx))
	}
	return dir
}

func (a *app) sessionHookDir(ctx context.Context, rec record) string {
	if dir := a.toolHookDir(ctx, rec); dir != "" || !a.resources.Enabled() {
		return dir
	}
	dir := a.slotOnlyDir()
	if !slotDirReady(dir) {
		logError("write the tool hooks", a.syncToolHooks(ctx))
	}
	return dir
}

func slotDirReady(dir string) bool {
	for _, f := range []string{toolHookManifest, toolHookHooks} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			return false
		}
	}
	return true
}

func isSlotDir(dir string) bool {
	return filepath.Base(dir) == toolHookSlots
}

func hookDirReady(dir string) bool {
	for _, f := range []string{toolHookManifest, toolHookHooks, toolHookRules, toolHookMarks} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			return false
		}
	}
	return true
}

func toolHookDirOf(root string, gates []gateConfig, rec record, primary string) string {
	if !hookable(rec) || primary == "" || !slices.Contains(toolGatedRepos(gates), primary) {
		return ""
	}
	return toolHookPath(root, primary)
}

func withHookPlugin(meta *acp.SessionMeta, dir, id string) {
	opts := &meta.ClaudeCode.Options
	opts.Plugins = append(opts.Plugins, acp.ClaudeCodePlugin{Type: selfPluginType, Path: dir})
	if opts.Settings == nil {
		opts.Settings = &acp.ClaudeCodeSettings{}
	}
	off := false
	opts.Settings.DisableAllHooks = &off
	if opts.Settings.EnabledPlugins == nil {
		opts.Settings.EnabledPlugins = map[string]bool{}
	}
	opts.Settings.EnabledPlugins[id] = true
}

func newlyToolGated(old *[]gateConfig, gates []gateConfig) []string {
	var before []string
	if old != nil {
		before = toolGatedRepos(*old)
	}
	return slices.DeleteFunc(toolGatedRepos(gates), func(repo string) bool { return slices.Contains(before, repo) })
}

func (s *session) hookLocked(dir string, slots bool) {
	s.hookDir, s.rec.Hooked = dir, dir != ""
	s.hookSlots = dir != "" && slots
}

func (s *session) hookView() (record, bool, string, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec, s.proc != nil && s.proc.alive(), s.hookDir, s.hookWhy
}

func (s *session) slotHooked() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hookSlots
}

func (a *app) needsHook(ctx context.Context, s *session) bool {
	rec, live, have, _ := s.hookView()
	if !live || rec.closed() || !hookable(rec) {
		return false
	}
	slots := a.resources.Enabled()
	if slots && have != "" && !s.slotHooked() {
		return true
	}
	if last := a.lastGates.Load(); !slots && last != nil && len(toolGatedRepos(*last)) == 0 && have != a.askAllDir() && !a.queues.any() {
		return false
	}
	want := a.sessionHookDir(ctx, rec)
	switch {
	case want == have:
		return false
	case want == "":
		return have == a.askAllDir()
	case want == a.askAllDir():
		return have == ""
	case isSlotDir(want):
		return have == ""
	}
	return true
}

func (a *app) rehook(ctx context.Context, primary string) {
	for _, s := range a.allSessions() {
		if p, err := a.hookPrimary(ctx, s.snapshot().Worktree); err == nil && p == primary {
			a.rehookSession(s)
		}
	}
}

func (a *app) unhooked(primary string) int {
	ctx, cancel := context.WithTimeout(a.host.Own("count the sessions with no hook"), checkpointLimit)
	defer cancel()
	n := 0
	for _, s := range a.allSessions() {
		if p, err := a.hookPrimary(ctx, s.snapshot().Worktree); err == nil && p == primary && a.needsHook(ctx, s) && a.hooksLater(s) {
			n++
		}
	}
	return n
}

func (a *app) hooksLater(s *session) bool {
	return a.resumes(s.snapshot().ID) && s.canResume()
}

func (a *app) rehookSession(s *session) {
	ctx, cancel := context.WithTimeout(a.host.Own("give a session its hooks"), checkpointLimit)
	defer cancel()
	if !a.needsHook(ctx, s) {
		a.setHookWhy(s, "")
		if _, live, _, _ := s.hookView(); live {
			a.takeOwed(s)
		}
		return
	}
	_, _, _, before := s.hookView()
	switch res, why := a.detachForHook(s, false, sync.OnceValues(proc.List)); res {
	case detachSkipped:
		a.refreshHookWhy(s)
	case detachBusy:
		a.setHookWhy(s, why)
	case detachDone:
		a.setHookWhy(s, "")
		if a.takeOwed(s) || before == whyBackground {
			if text := a.hookResumePrompt(s); text != "" {
				a.submitIdle(s, promptArgs{Text: text})
			}
		}
	}
}

func (s *session) owesHook() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hookOwed
}

func (a *app) takeOwed(s *session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	owed := s.hookOwed
	s.hookOwed = false
	return owed
}

func (a *app) cycleStarted(s *session) {
	s.mu.Lock()
	if s.hookWhy == whyBackground && (s.cycle || len(s.background) == 0) {
		s.hookOwed = true
	}
	owed := s.hookOwed
	s.mu.Unlock()
	if owed {
		a.hookCycle(s)
	}
}

func (a *app) hookCycle(s *session) {
	ctx, cancel := context.WithTimeout(a.host.Own("give a session its hooks"), checkpointLimit)
	defer cancel()
	if !a.needsHook(ctx, s) {
		return
	}
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	ready := s.hookCycleReadyLocked
	s.mu.Lock()
	p, ok := s.proc, ready()
	if p != nil && s.prompted && p.caps.SessionCapabilities.Resume == nil {
		ok = false
	}
	s.mu.Unlock()
	if p == nil || !ok {
		return
	}
	if procs, err := proc.List(); err != nil || backgroundWork(p.pgid, procs, proc.ReadArgs) {
		return
	}
	s.mu.Lock()
	if s.proc != p || !ready() {
		s.mu.Unlock()
		return
	}
	agentID := s.rec.AgentSessionID
	s.dropProcLocked()
	s.rec.Suspended = true
	s.hookOwed, s.hookWhy = false, ""
	s.dropBackgroundLocked()
	s.mu.Unlock()
	s.changed(changeStatus, true)
	a.closeAgentSession(p, agentID)
	go func() {
		a.finishTurn(s)
		if text := a.hookResumePrompt(s); text != "" {
			a.submitIdle(s, promptArgs{Text: text})
		}
	}()
}

func (a *app) hookTurn(s *session) bool {
	ctx, cancel := context.WithTimeout(a.host.Own("give a session its hooks"), checkpointLimit)
	defer cancel()
	if !a.needsHook(ctx, s) {
		a.setHookWhy(s, "")
		return false
	}
	switch res, why := a.detachForHook(s, true, sync.OnceValues(proc.List)); res {
	case detachBusy:
		a.setHookWhy(s, why)
	case detachDone:
		a.setHookWhy(s, "")
		a.takeOwed(s)
		return true
	}
	return false
}

func (a *app) setHookWhy(s *session, why string) {
	s.mu.Lock()
	changed := s.hookWhy != why
	s.hookWhy = why
	s.mu.Unlock()
	if changed {
		s.changed(changeUpdate, false)
	}
}

func (s *session) canResume() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.proc == nil || !s.prompted || s.proc.caps.SessionCapabilities.Resume != nil
}

func (s *session) hookCycleReadyLocked() bool {
	return s.hookOwed && !s.running && len(s.perms) == 0 && len(s.calls) == 0 && (s.cycle || s.quietLocked() && len(s.background) == 0)
}

func (s *session) quietLocked() bool {
	return !s.rec.closed() && !s.deleted && !s.running && !s.cycle && len(s.perms) == 0 && len(s.calls) == 0 && len(s.queue) == 0 && s.rec.Status != statusWaiting && s.rec.Held == nil
}

func (a *app) detachForHook(s *session, starting bool, table func() ([]proc.Process, error)) (detachResult, string) {
	if !a.resumes(s.snapshot().ID) || !s.canResume() {
		return detachBusy, whyNoResume
	}
	if starting {
		s.attachMu.Lock()
	} else if !s.attachMu.TryLock() {
		return detachSkipped, ""
	}
	defer s.attachMu.Unlock()
	ready := func() bool {
		if starting {
			return s.running && !s.cycle && len(s.perms) == 0 && len(s.calls) == 0
		}
		return s.quietLocked()
	}
	s.mu.Lock()
	p, ok, tracked := s.proc, ready(), len(s.background) > 0
	s.mu.Unlock()
	switch {
	case p == nil || !ok:
		return detachSkipped, ""
	case tracked:
		return detachBusy, whyBackground
	}
	if procs, err := table(); err != nil || backgroundWork(p.pgid, procs, proc.ReadArgs) {
		return detachBusy, whyBusy
	}
	s.mu.Lock()
	if s.proc != p || !ready() || len(s.background) > 0 {
		s.mu.Unlock()
		return detachSkipped, ""
	}
	agentID := s.rec.AgentSessionID
	s.dropProcLocked()
	s.rec.Suspended = true
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	a.closeAgentSession(p, agentID)
	return detachDone, ""
}

func (a *app) hookLoop(poll time.Duration) {
	if poll <= 0 {
		logError("tool hook poll", fmt.Errorf("%s must be positive, using %s", toolHookPollEnv, toolHookPoll))
		poll = toolHookPoll
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	swept := time.Now()
	for {
		select {
		case <-a.quit:
			return
		case now := <-t.C:
			for _, s := range a.allSessions() {
				rec, _, _, why := s.hookView()
				if rec.closed() {
					if why != "" || s.owesHook() {
						a.clearHook(s)
					}
					continue
				}
				if why != "" || s.owesHook() {
					if a.pruneBackground(s) {
						a.finishTurn(s)
					}
					a.cycleStarted(s)
					a.rehookSession(s)
				}
			}
			if now.Sub(swept) >= toolHookSweep {
				swept = now
				a.sweepToolHooks(now)
			}
		}
	}
}

func (a *app) sweepToolHooks(now time.Time) {
	a.sweepToolMarks(now)
	gates, known := a.knownGates(a.host.Own("clear old hooks"))
	if !known {
		return
	}
	keep := map[string]bool{a.askAllDir(): true, a.slotOnlyDir(): true}
	for _, primary := range slices.Concat(toolGatedRepos(gates), a.queues.repos(), a.memory.memoryHookRepos()) {
		keep[toolHookPath(a.toolHooksRoot(), primary)] = true
	}
	for _, s := range a.allSessions() {
		rec, live, dir, _ := s.hookView()
		if live && dir != "" {
			keep[dir] = true
		}
		if rec.Discuss != nil && !rec.closed() {
			keep[a.discussHookDir(rec)] = true
		}
	}
	a.hookMu.Lock()
	defer a.hookMu.Unlock()
	entries, err := os.ReadDir(a.toolHooksRoot())
	logError("list tool hook dirs", err)
	for _, e := range entries {
		if dir := filepath.Join(a.toolHooksRoot(), e.Name()); e.IsDir() && !keep[dir] {
			logError("remove a tool hook dir", os.RemoveAll(dir))
		}
	}
}

func (a *app) sweepToolMarks(now time.Time) {
	var marks []string
	for _, sub := range []string{toolHookMarks, toolHookFindings, toolHookTold, toolHookMessages} {
		found, err := filepath.Glob(filepath.Join(a.toolHooksRoot(), "*", sub, "*"))
		logError("list tool hook marks", err)
		marks = append(marks, found...)
	}
	for _, m := range marks {
		if info, err := os.Stat(m); err == nil && now.Sub(info.ModTime()) > toolHookMarkAge {
			logError("remove a tool hook mark", os.Remove(m))
		}
	}
}

func (a *app) ungated(rec record) *ungatedView {
	s := a.session(rec.ID)
	if s == nil || rec.closed() {
		return nil
	}
	_, _, have, why := s.hookView()
	if why == "" {
		return nil
	}
	if want := a.toolHookDir(a.host.Own("show a session with no gate"), rec); want == "" || want == have && !s.slotHooked() {
		return &ungatedView{Chip: unlimitedChip, Badge: fmt.Sprintf(unlimitedBadge, why), Line: fmt.Sprintf(unlimitedLine, why)}
	}
	return &ungatedView{Chip: ungatedChip, Badge: fmt.Sprintf(ungatedBadge, why), Line: fmt.Sprintf(ungatedLine, why)}
}

func ungatedLanding(u *ungatedView) *landingView {
	if u == nil {
		return nil
	}
	return &landingView{Words: u.Chip, Tone: tonePlain, Badge: u.Badge, BadgeTone: tonePlain, Line: u.Line, Ungated: true}
}

func (a *app) refreshHookWhy(s *session) {
	s.mu.Lock()
	why, tracked, busy, p := s.hookWhy, len(s.background) > 0, s.running || s.cycle, s.proc
	s.mu.Unlock()
	if why == "" || why == whyNoResume {
		return
	}
	next := ""
	switch {
	case tracked:
		next = whyBackground
	case p != nil && procBusy(p.pgid):
		next = whyBusy
	case busy:
		next = why
	}
	a.setHookWhy(s, next)
}

func procBusy(pgid int) bool {
	procs, err := proc.List()
	return err != nil || backgroundWork(pgid, procs, proc.ReadArgs)
}

func (s *session) noteBackgroundCallLocked(u backgroundUpdate, task string) {
	if u.ToolCallID == "" {
		return
	}
	i := slices.IndexFunc(s.bgCalls, func(c *bgCall) bool { return c.id == u.ToolCallID })
	if i < 0 {
		if !u.RawInput.InBackground && task == "" {
			return
		}
		s.bgCalls = append(s.bgCalls, &bgCall{id: u.ToolCallID})
		i = len(s.bgCalls) - 1
	}
	c := s.bgCalls[i]
	if u.RawInput.Command != "" {
		c.command = u.RawInput.Command
	}
	if task != "" {
		c.task = task
	}
	var out string
	if json.Unmarshal(u.RawOutput, &out) == nil {
		if m := bgOutputPath.FindStringSubmatch(out); m != nil {
			c.output = m[1]
		}
	}
}

func (s *session) followedUpLocked() {
	s.hookOwed = false
	s.bgCalls = slices.DeleteFunc(s.bgCalls, func(c *bgCall) bool { return c.task != "" && !s.background[c.task] })
}

func (a *app) clearHook(s *session) {
	s.mu.Lock()
	changed := s.hookWhy != ""
	s.hookOwed, s.hookWhy, s.bgCalls = false, "", nil
	s.mu.Unlock()
	if changed {
		s.changed(changeUpdate, false)
	}
}

func (a *app) hookResumePrompt(s *session) string {
	s.mu.Lock()
	var calls []*bgCall
	s.bgCalls = slices.DeleteFunc(s.bgCalls, func(c *bgCall) bool {
		ended := c.task != "" && !s.background[c.task]
		if ended {
			calls = append(calls, c)
		}
		return ended
	})
	s.mu.Unlock()
	return resumePrompt(calls)
}

func resumePrompt(calls []*bgCall) string {
	if len(calls) == 0 {
		return ""
	}
	calls = calls[max(0, len(calls)-bgCallsMax):]
	budget := min(bgTailBytes, bgAllBytes/len(calls))
	names := make([]string, 0, len(calls))
	blocks := make([]string, 0, len(calls))
	for _, c := range calls {
		name := "`" + commandText(c.command) + "`"
		if c.command == "" {
			name = bgCommandUnknown
		}
		names = append(names, name)
		blocks = append(blocks, outputBlock(name, c.output, budget))
	}
	return fmt.Sprintf(hookResumeFormat, strings.Join(names, "; ")) + "\n\n" + strings.Join(blocks, "\n\n")
}

func commandText(command string) string {
	command = strings.Join(strings.Fields(stripControl(command)), " ")
	if r := []rune(command); len(r) > bgCommandRunes {
		command = string(r[:bgCommandRunes]) + "…"
	}
	return strings.ReplaceAll(command, "`", "'")
}

func outputBlock(name, path string, budget int) string {
	raw, err := readTail(path, bgReadMax)
	if path == "" || err != nil {
		return fmt.Sprintf(bgUnreadable, name)
	}
	lines := strings.Split(strings.TrimSpace(stripControl(string(raw))), "\n")
	tail := strings.Join(lines[max(0, len(lines)-bgTailLines):], "\n")
	if len(tail) > budget {
		tail = tail[len(tail)-budget:]
		for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
			tail = tail[1:]
		}
	}
	if strings.TrimSpace(tail) == "" {
		return fmt.Sprintf(bgNoOutput, name)
	}
	fence := strings.Repeat("`", longestRun(tail)+1)
	return fmt.Sprintf(bgOutputFormat, name, fence, tail, fence)
}

func readTail(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	from := max(0, info.Size()-limit)
	raw := make([]byte, info.Size()-from)
	n, err := f.ReadAt(raw, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	raw = raw[:n]
	if i := bytes.IndexByte(raw, '\n'); from > 0 && i >= 0 {
		raw = raw[i+1:]
	}
	return raw, nil
}

func stripControl(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) && r != utf8.RuneError {
			return r
		}
		return -1
	}, strings.ToValidUTF8(text, ""))
}

var builtinHookWhat = map[string][]string{
	toolHookEvent: {
		"Asks or blocks a tool call that a Clubmate gate matches",
		"Holds a Bash command until a resource slot is free",
	},
	toolHookBatch:  {"Tells the agent what a gate found, and which queued landing changes its files, after a batch of tool calls"},
	toolHookRan:    {"Tells Clubmate how long a tool call ran, in the background"},
	toolHookRanBad: {"Tells Clubmate how long a failed tool call ran, in the background"},
}

func (a *app) builtinHooksCommand(_ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.Agent || cmd.Via != hooksPlugin {
		return nil, fmt.Errorf("%w: %s", errUnknownCmd, cmd.ID)
	}
	dir := toolHookPath(a.toolHooksRoot(), "<project>")
	groups := toolHookGroups(toolHookBinary(), dir, a.slotHookEntry())
	out := []agentsapi.BuiltinHook{}
	for _, event := range []string{toolHookEvent, toolHookBatch, toolHookRan, toolHookRanBad} {
		for i, g := range groups[event] {
			for _, h := range g.Hooks {
				out = append(out, agentsapi.BuiltinHook{Event: event, Matcher: g.Matcher, Command: h.Command, Timeout: h.Timeout, What: builtinHookWhat[event][i]})
			}
		}
	}
	return out, nil
}

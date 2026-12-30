package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/internal/proc"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/resources"
	"clubmate/plugins/agents/internal/turntimes"
)

const (
	slotPollEnv      = "CLUBMATE_AGENTS_SLOT_POLL"
	slotSilentEnv    = "CLUBMATE_AGENTS_SLOT_SILENT"
	slotTickEnv      = "CLUBMATE_AGENTS_SLOT_TICK"
	slotMaxWaitEnv   = "CLUBMATE_AGENTS_SLOT_MAXWAIT"
	slotDefaultEnv   = "CLUBMATE_AGENTS_SLOTS_DEFAULT"
	slotDefaultOff   = "off"
	slotPollFor      = 20 * time.Second
	slotSilentFor    = 45 * time.Second
	slotTickEvery    = 2 * time.Second
	slotStoreWait    = 10 * time.Second
	slotCommandRunes = 120

	slotWaitLine   = "Waits for %s slot"
	slotRowWord    = "%s slot"
	slotNextInLine = "next in line"
	slotAhead      = "%d ahead"
	slotNotRun     = "not run · no %s slot in %s"
	slotWaitGlyph  = "hourglass"
	slotWordRunes  = 9
	slotPauseRunes = 60
	slotWaited     = "waited %s of %d"
	errSlotIDLong  = "An Id has at most 9 characters: a–z, 0–9 or -. Rename it to 9 characters or fewer."
)

var errSlotPause = errors.New("a pause needs a label and the pid of a running process")

type slotWaitView = resources.WaitView

type slotHoldView = resources.HoldView

type slotAcquireArgs struct {
	Session string `json:"session"`
	Call    string `json:"call"`
	Command string `json:"command"`
	Cwd     string `json:"cwd"`
	Request string `json:"request"`
}

type slotReleaseArgs struct {
	ID string `json:"id"`
}

type slotPauseArgs struct {
	Label string `json:"label"`
	PID   int    `json:"pid"`
}

type slotConfigArgs struct {
	Enabled *bool              `json:"enabled"`
	MaxWait *resources.Seconds `json:"maxWait"`
	Kinds   *[]resources.Kind  `json:"kinds"`
	Reset   string             `json:"reset"`
}

func (a *app) loadSlots(ctx context.Context) {
	a.resources.Load(ctx, resources.Setup{
		Store:    a.host,
		Sessions: slotSessions{a},
		Enabled:  os.Getenv(slotDefaultEnv) != slotDefaultOff,
		Poll:     envDelay(slotPollEnv, slotPollFor),
		Silent:   envDelay(slotSilentEnv, slotSilentFor),
		Tick:     envDelay(slotTickEnv, slotTickEvery),
		Limit:    envDelay(slotMaxWaitEnv, 0),
		Changed:  a.slotsChanged,
		Moved:    func() { a.refreshSettings(a.host.Own("redraw the slots")) },
		Left:     a.noteSlotWait,
		Report:   logError,
	})
}

func (a *app) noteSlotWait(session, call string, from, to time.Time) {
	if s := a.session(session); s != nil {
		s.noteWait(call, turntimes.WaitSlot, from, to)
	}
}

type slotSessions struct{ a *app }

func (ss slotSessions) Attached(id string) time.Time {
	s := ss.a.session(id)
	if s == nil {
		return time.Time{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.attached
}

func (ss slotSessions) Live(id string, agent time.Time) bool {
	s := ss.a.session(id)
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.proc != nil && !s.rec.closed() && (agent.IsZero() || agent.Equal(s.attached))
}

func (ss slotSessions) Holds(id string, since time.Time, task string) bool {
	s := ss.a.session(id)
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch {
	case s.rec.closed() || s.deleted || s.proc == nil || since.Before(s.attached):
		return false
	case task != "":
		return s.background[task]
	}
	return s.workingLocked()
}

func (ss slotSessions) Title(id string) (string, string, bool) {
	s := ss.a.session(id)
	if s == nil {
		return "", "", false
	}
	rec := s.snapshot()
	return rec.Title, rec.Workspace, true
}

func (ss slotSessions) Waited(id string, d time.Duration) {
	s := ss.a.session(id)
	if s == nil {
		return
	}
	s.mu.Lock()
	s.rec.SlotSeconds += d.Seconds()
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ss.a.host.Own("save the wait for a slot"), slotStoreWait)
	defer cancel()
	ss.a.notes.persist(ctx, s)
}

func (a *app) setSlotConfig(ctx context.Context, cfg resources.Config) error {
	hooksStale, turnedOn, err := a.resources.SetConfig(ctx, cfg)
	if err != nil {
		return err
	}
	if hooksStale {
		logError("write the tool hooks", a.syncToolHooks(ctx))
	}
	if turnedOn {
		go a.rehookAll()
	}
	a.slotsChanged()
	return nil
}

func (a *app) rehookAll() {
	for _, s := range a.allSessions() {
		a.rehookSession(s)
	}
}

func (a *app) trackHolderPIDs() {
	var open []resources.Holder
	claimed := map[int]bool{}
	pidOf := map[string]resources.Holder{}
	for _, h := range a.resources.Holders() {
		switch {
		case h.PID != 0:
			claimed[h.PID] = true
			pidOf[h.Request] = h
		case !h.Step && h.Call != "" && h.Command != "":
			open = append(open, h)
		}
	}
	if len(open) == 0 {
		return
	}
	var procs []proc.Process
	listed := false
	found := map[string]resources.Holder{}
	for _, h := range open {
		if f, ok := pidOf[h.Request]; ok {
			found[h.Request] = f
			continue
		}
		s := a.session(h.Session)
		if s == nil {
			continue
		}
		s.mu.RLock()
		p, agentID := s.proc, s.rec.AgentSessionID
		s.mu.RUnlock()
		if p == nil {
			continue
		}
		if !listed {
			var err error
			if procs, err = proc.List(); err != nil {
				return
			}
			listed = true
		}
		root, known := sessionRoot(p.pgid, agentID, len(p.attached()) == 1, procs, proc.ReadArgs)
		if !known {
			continue
		}
		pid, ok := holderShell(root, h, procs, claimed, proc.ReadArgs)
		if !ok {
			continue
		}
		start, err := proc.StartTime(pid)
		if err != nil {
			continue
		}
		claimed[pid] = true
		h.PID, h.PIDStart = pid, start
		found[h.Request] = h
		pidOf[h.Request] = h
	}
	if len(found) > 0 {
		a.resources.SetPIDs(found)
	}
}

func holderShell(root int, h resources.Holder, procs []proc.Process, claimed map[int]bool, args func(int) []string) (int, bool) {
	full, clipped := strings.CutSuffix(h.Command, "…")
	text := plainCommand(full)
	if text == "" {
		return 0, false
	}
	kids := childrenOf(procs)
	pid, ok := 0, false
	var walk func(parent int)
	walk = func(parent int) {
		for _, c := range kids[parent] {
			if ok {
				return
			}
			if isShell(c.Comm) && !claimed[c.PID] && !c.StartTime.Before(cmp.Or(h.Asked, h.Since)) && runsCommand(plainCommand(strings.Join(args(c.PID), " ")), text, clipped) {
				pid, ok = c.PID, true
				return
			}
			walk(c.PID)
		}
	}
	walk(root)
	return pid, ok
}

func (a *app) slotsChanged() {
	a.refreshSettings(a.host.Own("redraw the slots"))
	seen := map[string]bool{}
	for _, s := range a.allSessions() {
		if ws := s.snapshot().Workspace; !seen[ws] {
			seen[ws] = true
			a.kick(ws)
		}
	}
}

func (a *app) slotAcquireCommand(ctx context.Context, cmd pluginsdk.CommandRun, args slotAcquireArgs) (any, error) {
	session := cmp.Or(cmd.Caller, args.Session)
	if session == "" || a.session(session) == nil {
		return resources.Answer{State: resources.StateNone}, nil
	}
	w := resources.Waiter{ID: args.Request, Session: session, Call: args.Call, Command: clipRunes(oneLine(args.Command), slotCommandRunes), Target: resources.SimTarget(args.Command)}
	return a.resources.Acquire(ctx, w, nil), nil
}

type slotCall struct {
	call  string
	task  string
	ended bool
}

func slotCallOf(kind string, payload json.RawMessage) *slotCall {
	if kind != harness.UpdateToolCall && kind != harness.UpdateToolCallUpdate {
		return nil
	}
	var u struct {
		backgroundUpdate
		Status string `json:"status"`
	}
	if json.Unmarshal(payload, &u) != nil || u.ToolCallID == "" {
		return nil
	}
	var res struct {
		BackgroundTaskID string `json:"backgroundTaskId"`
	}
	_ = json.Unmarshal(u.Meta.ClaudeCode.ToolResponse, &res)
	c := &slotCall{call: u.ToolCallID, task: res.BackgroundTaskID, ended: u.Status == toolCompleted || u.Status == toolFailed}
	if c.task == "" && !c.ended {
		return nil
	}
	return c
}

func (a *app) slotLanding(rec record) *landingView {
	w, _ := a.resources.View(rec.ID)
	if w == nil {
		return nil
	}
	rest := nonEmpty(slotPlace(w.Place), w.Why)
	segments := append([]string{fmt.Sprintf(slotWaitLine, w.Kind)}, rest...)
	mac := append(append([]string{w.Words}, rest...), elapsed(time.Since(w.Since)))
	since := w.Since
	return &landingView{Words: slotRowWordOf(w.Kind), Badge: w.Words, Line: strings.Join(segments, " · "), Segments: segments, Since: &since, Glyph: slotWaitGlyph, MacLine: strings.Join(mac, " · "), MacSegments: mac}
}

func slotRowWordOf(kind string) string {
	if word := fmt.Sprintf(slotRowWord, kind); utf8.RuneCountInString(word) <= slotWordRunes {
		return word
	}
	return kind
}

func slotPlace(place int) string {
	switch {
	case place < 1:
		return ""
	case place == 1:
		return slotNextInLine
	}
	return fmt.Sprintf(slotAhead, place-1)
}

func (a *app) slotWaits(session string, w *slotWaitView) bool {
	s := a.session(session)
	if w == nil || len(w.Calls) == 0 || s == nil {
		return false
	}
	open := s.openCalls()
	return len(open) > 0 && !slices.ContainsFunc(open, func(id string) bool { return !slices.Contains(w.Calls, id) })
}

func slotKey(w *slotWaitView, call string, now time.Time) string {
	if w == nil || !slices.Contains(w.Calls, call) {
		return ""
	}
	key := w.Kind + "/" + strconv.Itoa(w.Place) + "/" + elapsed(now.Sub(w.Since))
	if h := w.Held; h != nil {
		key += "/" + h.Session + "/" + h.Title + "/" + elapsed(now.Sub(h.Since))
	}
	return key
}

func slotStamp(w *slotWaitView, now time.Time) []string {
	if w == nil {
		return nil
	}
	var out []string
	for _, call := range slices.Sorted(slices.Values(w.Calls)) {
		out = append(out, call, slotKey(w, call, now))
	}
	return out
}

func slotOnly(w *slotWaitView, _ *slotHoldView) *slotWaitView {
	return w
}

func slotBlock(en *entry, w *slotWaitView, workspace string, now time.Time) *callBlock {
	if en.Kind != entryTool {
		return nil
	}
	if w != nil && slices.Contains(w.Calls, en.ID) {
		place := slotPlace(w.Place)
		b := &callBlock{State: callStateSlot, Word: w.Words, Icon: slotWaitGlyph, Line: strings.Join(nonEmpty(fmt.Sprintf(slotWaitLine, w.Kind), place), blockSep)}
		if place != "" {
			place = strings.ToUpper(place[:1]) + place[1:]
		}
		b.Wait = strings.Join(nonEmpty(place, fmt.Sprintf(slotWaited, elapsed(now.Sub(w.Since)), int(w.MaxWait/time.Minute))), blockSep)
		if h := w.Held; h != nil {
			b.Held = &callBlockHeld{Title: h.Title, Rest: strings.Join(nonEmpty(h.Command, elapsed(now.Sub(h.Since))), blockSep)}
			if h.Session != "" && h.Workspace == workspace {
				b.Held.Session = h.Session
			}
		}
		return b
	}
	var status string
	if json.Unmarshal(en.Tool["status"], &status) != nil || status != "failed" {
		return nil
	}
	f, _, _ := parseTool(en.Tool)
	for _, c := range f.Content {
		if kind, waited, ok := resources.Denied(c.Content.Text); ok {
			word := fmt.Sprintf(slotNotRun, kind, waited)
			return &callBlock{State: callStateNotRun, Word: word, Line: strings.ToUpper(word[:1]) + word[1:]}
		}
	}
	return nil
}

func slotCard(n sdui.Node, en *entry, w *slotWaitView, workspace string, now time.Time) sdui.Node {
	b := slotBlock(en, w, workspace, now)
	if b == nil {
		return n
	}
	n.Props["statusWord"], n.Props["statusLine"] = b.Word, b.Line
	if b.Icon != "" {
		n.Props["statusIcon"] = b.Icon
	}
	if b.Wait != "" {
		n.Props["slotWait"] = b.Wait
	}
	if h := b.Held; h != nil {
		held := map[string]any{"title": h.Title, "rest": h.Rest}
		if h.Session != "" {
			held["session"] = h.Session
			n = onEvent(n, sdui.OnSelect, sdui.Event(actOpenSlotHolder))
		}
		n.Props["slotHeld"] = held
	}
	return n
}

func (a *app) slotsCommand(_ context.Context, _ pluginsdk.CommandRun, _ struct{}) (any, error) {
	return a.resources.Snapshot(), nil
}

func (a *app) slotReleaseCommand(ctx context.Context, cmd pluginsdk.CommandRun, args slotReleaseArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errUserOnly
	}
	return nil, a.resources.Release(ctx, args.ID)
}

func (a *app) slotPauseCommand(ctx context.Context, cmd pluginsdk.CommandRun, args slotPauseArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errUserOnly
	}
	label := clipRunes(oneLine(args.Label), slotPauseRunes)
	if label == "" || args.PID <= 1 {
		return nil, errSlotPause
	}
	start, err := proc.StartTime(args.PID)
	if err != nil {
		return nil, errSlotPause
	}
	a.resources.Pause(ctx, label, args.PID, start)
	return nil, nil
}

func (a *app) slotConfigCommand(ctx context.Context, cmd pluginsdk.CommandRun, args slotConfigArgs) (any, error) {
	if args.Enabled == nil && args.MaxWait == nil && args.Kinds == nil && args.Reset == "" {
		return a.resources.Config(), nil
	}
	if !a.userWord(cmd) {
		return nil, errUserOnly
	}
	cfg := a.resources.Config()
	if args.Enabled != nil {
		cfg.Enabled = *args.Enabled
	}
	if args.MaxWait != nil {
		cfg.MaxWait = *args.MaxWait
	}
	if args.Kinds != nil {
		cfg.Kinds = *args.Kinds
	}
	if args.Reset != "" {
		reset, err := resources.Reset(cfg, args.Reset)
		if err != nil {
			return nil, err
		}
		cfg = reset
	}
	if err := a.setSlotConfig(ctx, cfg); err != nil {
		return nil, err
	}
	return a.resources.Config(), nil
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

var errAskPlugin = errors.New("only the factory plugin may run this command")

func askCaller(cmd pluginsdk.CommandRun) error {
	if !byFactory(cmd) || cmd.Caller != "" {
		return errAskPlugin
	}
	return nil
}

func (a *app) pluginAskCommand(ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.PluginAskArgs) (any, error) {
	if err := askCaller(cmd); err != nil {
		return nil, err
	}
	if err := checkAsk(args); err != nil {
		return nil, err
	}
	params, err := askParams(args)
	if err != nil {
		return nil, err
	}
	s := a.handedTo(a.session(args.Session))
	if s == nil || s.snapshot().Workspace != cmd.WorkspaceID {
		return agentsapi.PluginAskReply{State: agentsapi.AskRefused, Why: askNoSession}, nil
	}
	a.masks.Wait()
	title, _ := a.masks.Text(args.Title)
	ask := pluginAsk{Request: args.Request, Plugin: cmd.Via, Kind: args.Kind, Title: title, At: time.Now().UTC()}
	reply, entry, replaced := s.openPluginAsk(ask, params, a.askFactsOf(s.snapshot()))
	if entry == "" {
		return reply, nil
	}
	a.asksClosed(ctx, s, replaced)
	a.notes.requested(s, entryPermission, entry)
	return reply, nil
}

func (a *app) pluginAskWithdrawCommand(ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.PluginAskWithdraw) (any, error) {
	if err := askCaller(cmd); err != nil {
		return nil, err
	}
	s := a.handedTo(a.session(args.Session))
	if s == nil || s.snapshot().Workspace != cmd.WorkspaceID {
		return nil, nil
	}
	if closed, found := s.dropPluginAsk(cmd.Via, args.Request); found {
		a.asksSaved(ctx, s, closed)
	}
	return nil, nil
}

func (a *app) askFactsOf(rec record) askFacts {
	f := askFacts{Child: rec.ParentSession != "", Service: rec.restricted() || rec.GateFor != nil || rec.isAside()}
	for _, r := range a.secretAsks.above(rec, true) {
		f.Job = f.Job || a.secretAsks.jobOf(r) != ""
		f.Card = f.Card || r.Card != nil
	}
	return f
}

func (a *app) answerPluginAsk(ctx context.Context, s *session, entry, option string) (bool, error) {
	ask, found, err := s.answerPluginAsk(ctx, entry, option)
	if !found || err != nil {
		return found, err
	}
	a.asksSaved(ctx, s, []string{entry})
	a.publishAsk(ctx, s.snapshot(), ask)
	return true, nil
}

func (a *app) asksSaved(ctx context.Context, s *session, closed []string) {
	s.log.Flush()
	a.saveNow(ctx, s)
	for _, entry := range closed {
		a.notes.resolved(s, entryPermission, entry)
	}
}

func (a *app) asksClosed(ctx context.Context, s *session, gone []pluginAsk) {
	entries := make([]string, 0, len(gone))
	for _, ask := range gone {
		entries = append(entries, ask.Entry)
	}
	a.asksSaved(ctx, s, entries)
	for _, ask := range gone {
		a.publishAsk(ctx, s.snapshot(), ask)
	}
}

func (a *app) publishAsk(ctx context.Context, rec record, ask pluginAsk) {
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	_, err := a.host.Publish(callCtx, agentsapi.TopicPluginAnswer, agentsapi.PluginAnswer{Workspace: rec.Workspace, Session: rec.ID, Agent: rec.Agent, Request: ask.Request, Option: ask.Answer})
	logError("publish "+agentsapi.TopicPluginAnswer, err)
}

func (a *app) moveAsks(ctx context.Context, from, to *session) {
	moved, entries := from.yieldAsks()
	if len(moved) == 0 {
		return
	}
	opened := to.takeAsks(moved)
	a.asksSaved(ctx, to, nil)
	a.asksSaved(ctx, from, entries)
	for _, entry := range opened {
		a.notes.requested(to, entryPermission, entry)
	}
}

func (s *session) openPluginAsk(ask pluginAsk, params json.RawMessage, facts askFacts) (reply agentsapi.PluginAskReply, entry string, replaced []pluginAsk) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if known, ok := s.rec.askByRequest(ask.Plugin, ask.Request); ok {
		return s.rec.askReply(known), "", nil
	}
	facts.Closed, facts.Declined = s.rec.closed(), slices.Contains(s.rec.AskDeclined, ask.sort())
	if why := askRefusal(facts); why != "" {
		return agentsapi.PluginAskReply{State: agentsapi.AskRefused, Why: why}, "", nil
	}
	for _, old := range s.rec.openAsks() {
		if old.sort() == ask.sort() {
			replaced = append(replaced, s.endAskLocked(old))
		}
	}
	ask = s.recordAskLocked(ask, params)
	return s.rec.askReply(ask), ask.Entry, replaced
}

func (s *session) recordAskLocked(ask pluginAsk, params json.RawMessage) pluginAsk {
	s.loadLocked()
	ask.Entry = entryPermission + "-" + strconv.Itoa(s.nextID+1)
	s.recordLocked(s.actor(), kindPermission, permissionPayload{ID: ask.Entry, RequestID: ask.Request, Ask: ask.sort(), Params: params})
	s.rec.PluginAsks = withAsk(s.rec.PluginAsks, ask)
	return ask
}

func (s *session) cancelAskLocked(ask pluginAsk) {
	s.recordLocked(actorClubmate, kindAnswer, answerPayload{Request: ask.Entry, Outcome: harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}})
}

func (s *session) dropPluginAsk(plugin, request string) (closed []string, found bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ask, ok := s.rec.askByRequest(plugin, request)
	if !ok {
		return nil, false
	}
	if _, open := s.rec.openAsk(ask.Entry); open {
		s.cancelAskLocked(ask)
		closed = []string{ask.Entry}
	}
	s.rec.PluginAsks = withoutAsk(s.rec.PluginAsks, ask)
	return closed, true
}

func (s *session) answerPluginAsk(ctx context.Context, entry, option string) (ask pluginAsk, found bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ask, found = s.rec.openAsk(entry)
	if !found {
		return ask, false, nil
	}
	// The plugin then acts by itself, so a change of a board would skip the right of the person who answers.
	if !ownerAnswers(pluginsdk.SubjectFrom(ctx)) {
		return ask, true, errAskOwner
	}
	s.loadLocked()
	i, ok := s.index[key(entryPermission, entry)]
	if !ok {
		return ask, true, errUnknownRequest
	}
	options := s.entries[i].Options
	if !slices.ContainsFunc(options, func(o harness.PermissionOption) bool { return o.OptionID == option }) {
		return ask, true, errUnknownOption
	}
	ask.Answer = option
	s.recordLocked(actorUser, kindAnswer, answerPayload{Request: entry, Outcome: harness.PermissionOutcome{Outcome: harness.OutcomeSelected, OptionID: option}})
	s.rec.PluginAsks = withAsk(s.rec.PluginAsks, ask)
	if rejects(options, option) && !slices.Contains(s.rec.AskDeclined, ask.sort()) {
		s.rec.AskDeclined = append(slices.Clone(s.rec.AskDeclined), ask.sort())
	}
	return ask, true, nil
}

func (s *session) endPluginAsks() []pluginAsk {
	s.mu.Lock()
	defer s.mu.Unlock()
	var gone []pluginAsk
	for _, ask := range s.rec.PluginAsks {
		if !ask.open() {
			continue
		}
		gone = append(gone, s.endAskLocked(ask))
	}
	return gone
}

func (s *session) endAskLocked(ask pluginAsk) pluginAsk {
	ask.Gone = true
	s.cancelAskLocked(ask)
	s.rec.PluginAsks = withAsk(s.rec.PluginAsks, ask)
	return ask
}

func (s *session) yieldAsks() (moved []movedAsk, closed []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rec.PluginAsks) == 0 {
		return nil, nil
	}
	s.loadLocked()
	for _, ask := range s.rec.PluginAsks {
		i, ok := s.index[key(entryPermission, ask.Entry)]
		m := movedAsk{ask: ask}
		m.ask.Gone = ask.Gone || ask.open() && !ok
		if m.ask.open() {
			params, err := json.Marshal(harness.PermissionRequest{ToolCall: s.entries[i].ToolCall, Options: s.entries[i].Options})
			logError("move a plugin ask", err)
			m.params = params
			s.cancelAskLocked(ask)
			closed = append(closed, ask.Entry)
		}
		moved = append(moved, m)
	}
	s.rec.PluginAsks = nil
	return moved, closed
}

func (s *session) takeAsks(moved []movedAsk) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var opened []string
	for _, m := range moved {
		if _, known := s.rec.askByRequest(m.ask.Plugin, m.ask.Request); known {
			continue
		}
		if m.params == nil {
			s.rec.PluginAsks = withAsk(s.rec.PluginAsks, m.ask)
			continue
		}
		opened = append(opened, s.recordAskLocked(m.ask, m.params).Entry)
	}
	return opened
}

func (a *app) userWrote(cmd pluginsdk.CommandRun) bool {
	return a.userWord(cmd) && cmd.Via != voicePlugin
}

func (s *session) userSpoke() {
	s.mu.Lock()
	had := len(s.rec.AskDeclined) > 0
	s.rec.AskDeclined = nil
	s.mu.Unlock()
	if had {
		s.changed(changeUpdate, true)
	}
}

func askOptions(en *entry) []sdui.PermissionOption {
	out := make([]sdui.PermissionOption, 0, len(en.Options))
	for i, o := range en.Options {
		out = append(out, sdui.PermissionOption{ID: o.OptionID, Label: o.Name, Kind: o.Kind, Shortcut: "opt+" + strconv.Itoa(i+1)})
	}
	return out
}

package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/hub"
)

const (
	hubMissedMax = 50
	hubPriorMax  = 20
)

var (
	errHubNotMember = errors.New("only an open agent session can use the hub (not the user, an aside, a night session, a gate reviewer, a graph node or a session started with its own system prompt, start mode or disallowed tools)")
	errHubTooLong   = fmt.Errorf("a hub message is at most %d characters", hub.TextLimit)
	errHubEmpty     = errors.New("a hub message needs text")
)

type hubPostArgs struct {
	Channel string `json:"channel"`
	Text    string `json:"text"`
}

type hubReadArgs struct {
	Channel string `json:"channel"`
	Since   *int64 `json:"since"`
	Limit   int    `json:"limit"`
}

type hubMembersArgs struct {
	Channel string `json:"channel"`
}

type hubPostResult struct {
	ID       int64    `json:"id"`
	Channel  string   `json:"channel"`
	Woke     []string `json:"woke"`
	Deferred []string `json:"deferred,omitempty"`
}

type hubMemberRow struct {
	Session string `json:"session"`
	Title   string `json:"title"`
	Status  string `json:"status"`
}

func (r record) hubMember() bool {
	return !r.closed() && !r.isAside() && r.GateFor == nil && r.Run == nil && r.Card == nil && !r.restricted()
}

func hubMemberOf(rec record) hub.Member {
	return hub.Member{ID: rec.ID, Title: rec.Title, Status: rec.Status, Root: rec.Root, CreatedAt: rec.CreatedAt, CanJoin: rec.hubMember()}
}

func hubMembersOf(recs []record) []hub.Member {
	out := make([]hub.Member, len(recs))
	for i, rec := range recs {
		out[i] = hubMemberOf(rec)
	}
	return out
}

func (a *app) hubCaller(cmd pluginsdk.CommandRun) (record, error) {
	s := a.session(cmd.Caller)
	if s == nil {
		return record{}, errHubNotMember
	}
	rec := s.snapshot()
	if rec.Workspace != cmd.WorkspaceID || !rec.hubMember() {
		return record{}, errHubNotMember
	}
	return rec, nil
}

func (a *app) hubPostCommand(ctx context.Context, cmd pluginsdk.CommandRun, args hubPostArgs) (any, error) {
	from, err := a.hubCaller(cmd)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(args.Text)
	switch {
	case text == "":
		return nil, errHubEmpty
	case utf8.RuneCountInString(text) > hub.TextLimit:
		return nil, errHubTooLong
	}
	text = a.maskHubText(cmd.Caller, text)
	channel, err := hub.ChannelOf(hubMemberOf(from), args.Channel)
	if err != nil {
		return nil, err
	}
	mentions, err := hub.Mentions(hubMembersOf(recordValues(a.roster.refs(a, cmd.WorkspaceID))), from.ID, channel, text)
	if err != nil {
		return nil, err
	}
	open := func() []hub.Member { return hubMembersOf(a.openRecordsIn(cmd.WorkspaceID)) }
	draft := hub.Draft{Channel: channel, From: from.ID, FromTitle: from.Title, Text: text, Mentions: mentions}
	msg, deferred, err := a.hubLog.Post(ctx, cmd.WorkspaceID, draft, open)
	if err != nil {
		return nil, err
	}
	res := hubPostResult{ID: msg.ID, Channel: channel, Woke: slices.Clone(msg.Woke), Deferred: deferred}
	if failed := a.hubWake(ctx, cmd.WorkspaceID, msg); len(failed) > 0 {
		res.Woke = slices.DeleteFunc(res.Woke, func(id string) bool { return slices.Contains(failed, id) })
		res.Deferred = append(res.Deferred, failed...)
		logError("hub: drop failed wakes", a.hubLog.DropWakes(ctx, cmd.WorkspaceID, msg.ID, failed, open))
		for _, target := range failed {
			a.hubMiss(ctx, target, msg.ID)
		}
	}
	a.writeHubFeed(ctx, cmd.WorkspaceID, channel)
	return res, nil
}

func (a *app) hubWake(ctx context.Context, workspaceID string, msg hub.Entry) []string {
	var failed []string
	text := hub.WakeText(msg)
	for _, target := range msg.Woke {
		if err := a.prompt(ctx, workspaceID, promptArgs{Session: target, Text: text, From: msg.From}); err != nil {
			logError("hub: wake", err)
			failed = append(failed, target)
		}
	}
	return failed
}

func (a *app) hubReadCommand(ctx context.Context, cmd pluginsdk.CommandRun, args hubReadArgs) (any, error) {
	rec, err := a.hubCaller(cmd)
	if err != nil {
		return nil, err
	}
	channel, err := hub.ChannelOf(hubMemberOf(rec), args.Channel)
	if err != nil {
		return nil, err
	}
	out, err := a.hubLog.Read(ctx, cmd.WorkspaceID, channel, args.Since, args.Limit)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *app) hubMembersCommand(_ context.Context, cmd pluginsdk.CommandRun, args hubMembersArgs) (any, error) {
	rec, err := a.hubCaller(cmd)
	if err != nil {
		return nil, err
	}
	channel, err := hub.ChannelOf(hubMemberOf(rec), args.Channel)
	if err != nil {
		return nil, err
	}
	out := []hubMemberRow{}
	for _, r := range hub.Members(hubMembersOf(a.openRecordsIn(cmd.WorkspaceID)), channel) {
		out = append(out, hubMemberRow{Session: r.ID, Title: r.Title, Status: r.Status})
	}
	return out, nil
}

func (a *app) hubMiss(ctx context.Context, target string, id int64) {
	s := a.handedTo(a.session(target))
	if s == nil || s.snapshot().closed() {
		return
	}
	s.mu.Lock()
	missed := append(slices.Clone(s.rec.HubMissed), id)
	s.rec.HubMissed = missed[max(0, len(missed)-hubMissedMax):]
	s.mu.Unlock()
	a.notes.persist(ctx, s)
}

func hubPriorOf(old record) []string {
	prior := append(slices.Clone(old.HubPrior), old.ID)
	return prior[max(0, len(prior)-hubPriorMax):]
}

func hubBlock(ctx context.Context, log *hub.Log, rec record) (string, hub.Told) {
	if !rec.hubMember() {
		return "", hub.Told{}
	}
	text, told, err := log.Block(ctx, rec.Workspace, hub.Reader{Member: hubMemberOf(rec), Seen: rec.HubSeen, Missed: rec.HubMissed, Prior: rec.HubPrior})
	logError("hub: read for block", err)
	return text, told
}

func (a *app) markHubSeen(ctx context.Context, s *session, told hub.Told) {
	if len(told.Seen) == 0 && len(told.Done) == 0 {
		return
	}
	s.mu.Lock()
	next := maps.Clone(s.rec.HubSeen)
	if next == nil {
		next = map[string]int64{}
	}
	for ch, id := range told.Seen {
		next[ch] = max(next[ch], id)
	}
	s.rec.HubSeen = next
	s.rec.HubMissed = slices.DeleteFunc(slices.Clone(s.rec.HubMissed), func(id int64) bool { return slices.Contains(told.Done, id) })
	s.mu.Unlock()
	a.notes.persist(ctx, s)
}

func (a *app) writeHubFeed(ctx context.Context, workspaceID, channel string) {
	_, home, err := a.workspaceHome(ctx, workspaceID)
	if errors.Is(err, errNoFolder) {
		return
	}
	if err != nil {
		logError("hub: feed home", err)
		return
	}
	a.hubFeed.Write(ctx, workspaceID, home, channel, func(root string) string {
		if s := a.session(root); s != nil {
			return s.snapshot().Title
		}
		return ""
	})
}

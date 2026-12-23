package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/hub"
	"clubmate/plugins/internal/secretsapi"
)

const acrossAlwaysLabel = "Always allow"

var acrossLabels = map[string]string{secretOnce: secretOnceLabel, secretSession: acrossAlwaysLabel, secretDeny: secretDenyLabel}

func (a *app) sendAcrossCommand(ctx context.Context, cmd pluginsdk.CommandRun, args hub.SendArgs) (any, error) {
	from, err := a.hubCaller(cmd)
	if err != nil {
		return nil, err
	}
	text, err := hub.CheckSend(args)
	if err != nil {
		return nil, err
	}
	to, err := a.acrossTarget(from.Workspace, args.Session)
	if err != nil {
		return nil, err
	}
	allowed, err := a.grants.Allows(ctx, from.Workspace, to.Workspace)
	if err != nil {
		return nil, err
	}
	text = a.maskHubText(from.ID, text)
	if allowed {
		if err := a.deliverAcross(ctx, from, to, text); err != nil {
			return nil, err
		}
		return hub.Sent(), nil
	}
	if a.secretAsks.lineageOf(from).Job != "" || slices.ContainsFunc(a.secretAsks.above(from, true), func(r record) bool { return r.Workspace != from.Workspace }) {
		return nil, hub.ErrUnattended
	}
	ask := hub.Ask{ID: hub.AskPrefix + rand.Text(), Workspace: to.Workspace, Session: to.ID, Title: cmp.Or(to.Title, "New session"), Place: hub.PlaceName(ctx, a.host, to.Workspace), Text: text, At: time.Now().UTC()}
	if err := a.openAcross(ctx, a.session(from.ID), ask, hub.PlaceName(ctx, a.host, from.Workspace)); err != nil {
		return nil, err
	}
	return hub.Pending(), nil
}

func (a *app) acrossTarget(home, id string) (record, error) {
	s := a.session(id)
	if s == nil {
		return record{}, hub.ErrTarget
	}
	rec := s.snapshot()
	return rec, hub.Refused(home, rec.Workspace, rec.hubMember() && !gone(rec) && !s.worktreeGone())
}

func (a *app) deliverAcross(ctx context.Context, from, to record, text string) error {
	message := hub.Message(from.Title, from.ID, hub.PlaceName(ctx, a.host, from.Workspace), text)
	if err := a.prompt(to.Workspace, promptArgs{Session: to.ID, Text: message, From: from.ID}); err != nil {
		logError("across: deliver", err)
		return hub.ErrUndelivered
	}
	return nil
}

func (a *app) openAcross(ctx context.Context, s *session, ask hub.Ask, fromName string) error {
	params := userAskParams(secretCall{ToolCallID: ask.ID, Title: hub.CardTitle, Kind: "other", RawInput: map[string]string{"command": ask.Text, "session": ask.Title, "workspace": ask.Place, "from": fromName}}, acrossAlwaysLabel)
	if s == nil {
		return errClosed
	}
	s.mu.Lock()
	s.loadLocked()
	switch {
	case s.rec.closed():
		s.mu.Unlock()
		return errClosed
	case slices.ContainsFunc(s.rec.HubAsks, func(o hub.Ask) bool { return o.Session == ask.Session }):
		s.mu.Unlock()
		return hub.ErrWaits
	}
	s.rec.HubAsks = append(slices.Clip(s.rec.HubAsks), ask)
	perm := userAskPermission(&secretAsk{request: ask.ID, across: true}, ask.At)
	entryID := s.openPermissionLocked(perm, params)
	waiting := s.turnLocked()
	s.mu.Unlock()
	a.notes.persist(ctx, s)
	s.permissionOpened(entryID, waiting)
	go a.awaitAcross(s, entryID, perm)
	return nil
}

func (a *app) awaitAcross(s *session, entryID string, perm *pendingPermission) {
	out := <-perm.reply
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	s.mu.Lock()
	request, answer := perm.secret.request, perm.secret.answer
	asks := s.rec.HubAsks
	s.mu.Unlock()
	note := ""
	if i := slices.IndexFunc(asks, func(o hub.Ask) bool { return o.ID == request }); i >= 0 && answer != "" {
		note = a.answerAcross(ctx, s.snapshot(), asks[i], answer)
	}
	s.mu.Lock()
	s.rec.HubAsks = slices.DeleteFunc(slices.Clone(s.rec.HubAsks), func(o hub.Ask) bool { return o.ID == request })
	s.mu.Unlock()
	a.notes.persist(ctx, s)
	if note != "" {
		if err := a.submit(s, &promptArgs{Text: note}); err != nil && !errors.Is(err, errClosed) {
			logError("across: tell the answer", err)
		}
	}
	s.closePermission(entryID, out)
}

func (a *app) answerAcross(ctx context.Context, from record, ask hub.Ask, answer string) string {
	if answer == secretsapi.AnswerDeny {
		return hub.DeniedNote(ask)
	}
	var notKept error
	if answer == secretsapi.AnswerSession {
		notKept = a.grants.Allow(ctx, hub.Grant{From: from.Workspace, FromName: hub.PlaceName(ctx, a.host, from.Workspace), To: ask.Workspace, ToName: ask.Place, At: time.Now().UTC()})
		logError("across: store the permission", notKept)
	}
	to, err := a.acrossTarget(from.Workspace, ask.Session)
	if err == nil {
		err = a.deliverAcross(ctx, from, to, ask.Text)
	}
	return hub.AllowedNote(ask, err == nil, notKept == nil)
}

func (a *app) restoreAcross(s *session) (waitsAlone bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if !s.loaded {
		return false
	}
	var open []hub.Ask
	for _, ask := range s.rec.HubAsks {
		i := slices.IndexFunc(s.entries, func(en *entry) bool {
			return en.Kind == entryPermission && en.Secret == ask.ID && en.Outcome == nil
		})
		if i < 0 {
			continue
		}
		perm := userAskPermission(&secretAsk{request: ask.ID, across: true}, ask.At)
		perm.told = true
		s.perms[s.entries[i].ID] = perm
		open = append(open, ask)
		go a.awaitAcross(s, s.entries[i].ID, perm)
	}
	s.rec.HubAsks = open
	if len(open) == 0 {
		return false
	}
	s.permAskedLocked()
	s.rec.secretCards = s.secretCardsLocked()
	return s.restoreWaitingLocked()
}

func (a *app) acrossGrantsCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !a.userWord(cmd) {
		return nil, hub.ErrUser
	}
	return a.grants.List(ctx)
}

func (a *app) acrossRevokeCommand(ctx context.Context, cmd pluginsdk.CommandRun, args hub.RevokeArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, hub.ErrUser
	}
	return nil, a.grants.Revoke(ctx, args)
}

func acrossCard(c *permissionContent, en *entry, f toolFields, agentName string) {
	session, _ := f.RawInput["session"].(string)
	place, _ := f.RawInput["workspace"].(string)
	from, _ := f.RawInput["from"].(string)
	words := hub.CardWords(agentName, session, place, from)
	c.Title, c.Text, c.Caption, c.Secret = words.Title, words.Text, words.Caption, true
	c.Options = userAskOptions(en, acrossLabels, words.ConfirmTitle, words.ConfirmText)
}

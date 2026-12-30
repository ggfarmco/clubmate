package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/hub"
)

const (
	acrossAlwaysLabel = "Always allow"
	acrossMoreKey     = "more"
)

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
	if args.Session == "" {
		list, err := a.host.ListWorkspaces(ctx)
		if err != nil {
			return nil, err
		}
		places := make([]hub.Place, len(list))
		for i, w := range list {
			places[i] = hub.Place{ID: w.ID, Name: cmp.Or(w.Name, w.ID)}
		}
		place, err := hub.FindPlace(places, from.Workspace, args.To)
		if err != nil {
			return nil, err
		}
		if a.secretAsks.unattended(from) {
			return nil, hub.ErrNoPick
		}
		takes := func(rec record) bool {
			_, err := a.acrossTarget(from.Workspace, rec.ID)
			return err == nil
		}
		ask, params, err := pickAsk(place, a.openRecordsIn(place.ID), takes, a.maskHubText(from.ID, text))
		if err != nil {
			return nil, err
		}
		return a.openAcross(ctx, a.session(from.ID), ask, params)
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
	if a.secretAsks.unattended(from) {
		return nil, hub.ErrUnattended
	}
	ask := hub.Ask{ID: hub.AskPrefix + rand.Text(), Workspace: to.Workspace, Session: to.ID, Title: cmp.Or(to.Title, "New session"), Place: hub.PlaceName(ctx, a.host, to.Workspace), Text: text, At: time.Now().UTC()}
	call := acrossCall(ask, map[string]string{"session": ask.Title, "from": hub.PlaceName(ctx, a.host, from.Workspace)})
	return a.openAcross(ctx, a.session(from.ID), ask, userAskParams(call, acrossAlwaysLabel))
}

func (sk *secretAsks) unattended(from record) bool {
	return sk.lineageOf(from).Job != "" || slices.ContainsFunc(sk.above(from, true), func(r record) bool { return r.Workspace != from.Workspace })
}

func pickAsk(place hub.Place, recs []record, takes func(record) bool, text string) (hub.Ask, json.RawMessage, error) {
	slices.SortStableFunc(recs, func(x, y record) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
	var open []hub.Choice
	for _, rec := range recs {
		if takes(rec) {
			open = append(open, hub.Choice{Session: rec.ID, Title: cmp.Or(rec.Title, "New session")})
		}
	}
	shown, more := hub.Shown(open)
	if len(shown) == 0 {
		return hub.Ask{}, nil, hub.ErrNoneOpen
	}
	ask := hub.Ask{ID: hub.AskPrefix + rand.Text(), Workspace: place.ID, Place: place.Name, Text: text, At: time.Now().UTC(), Choices: shown}
	input := map[string]string{}
	if more > 0 {
		input[acrossMoreKey] = strconv.Itoa(more)
	}
	options := make([]harness.PermissionOption, len(shown))
	for i, label := range hub.Labels(shown) {
		options[i] = harness.PermissionOption{OptionID: shown[i].Session, Name: label, Kind: secretOnce}
	}
	return ask, optionParams(acrossCall(ask, input), options), nil
}

func acrossCall(ask hub.Ask, input map[string]string) secretCall {
	input["command"], input["workspace"] = ask.Text, ask.Place
	return secretCall{ToolCallID: ask.ID, Title: hub.CardTitle, Kind: "other", RawInput: input}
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
	if err := a.prompt(ctx, to.Workspace, promptArgs{Session: to.ID, Text: message, From: from.ID}); err != nil {
		logError("across: deliver", err)
		return hub.ErrUndelivered
	}
	return nil
}

func (a *app) openAcross(ctx context.Context, s *session, ask hub.Ask, params json.RawMessage) (any, error) {
	if s == nil {
		return nil, errClosed
	}
	s.mu.Lock()
	s.loadLocked()
	switch {
	case s.rec.closed():
		s.mu.Unlock()
		return nil, errClosed
	case slices.ContainsFunc(s.rec.HubAsks, ask.SameTarget):
		s.mu.Unlock()
		return nil, hub.ErrWaits
	}
	s.rec.HubAsks = append(slices.Clip(s.rec.HubAsks), ask)
	perm := userAskPermission(&secretAsk{request: ask.ID, across: true}, ask.At)
	entryID := s.openPermissionLocked(perm, params)
	waiting := s.turnLocked()
	s.mu.Unlock()
	a.notes.persist(ctx, s)
	s.permissionOpened(entryID, waiting)
	go a.awaitAcross(s, entryID, perm)
	return hub.Pending(), nil
}

func (a *app) awaitAcross(s *session, entryID string, perm *pendingPermission) {
	out := <-perm.reply
	ctx, cancel := context.WithTimeout(a.host.Own("wait for the answer to a message across workspaces"), callTimeout)
	defer cancel()
	s.mu.Lock()
	request, asks := perm.secret.request, s.rec.HubAsks
	s.mu.Unlock()
	note := ""
	if i := slices.IndexFunc(asks, func(o hub.Ask) bool { return o.ID == request }); i >= 0 && out.Outcome == harness.OutcomeSelected {
		note = a.answerAcross(ctx, s.snapshot(), asks[i], out.OptionID)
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

func (a *app) answerAcross(ctx context.Context, from record, ask hub.Ask, option string) string {
	if option == secretDeny {
		return hub.DeniedNote(ask)
	}
	var notKept error
	if option == secretSession {
		notKept = a.grants.Allow(ctx, hub.Grant{From: from.Workspace, FromName: hub.PlaceName(ctx, a.host, from.Workspace), To: ask.Workspace, ToName: ask.Place, At: time.Now().UTC()})
		logError("across: store the permission", notKept)
	}
	ask = ask.Picked(option)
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
	if session == "" {
		pickCard(c, en, f, agentName)
		return
	}
	place, _ := f.RawInput["workspace"].(string)
	from, _ := f.RawInput["from"].(string)
	words := hub.CardWords(agentName, session, place, from)
	c.Title, c.Text, c.Caption, c.Secret = words.Title, words.Text, words.Caption, true
	c.Options = userAskOptions(en, acrossLabels, words.ConfirmTitle, words.ConfirmText)
}

func pickCard(c *permissionContent, en *entry, f toolFields, agentName string) {
	place, _ := f.RawInput["workspace"].(string)
	more, _ := f.RawInput[acrossMoreKey].(string)
	words := hub.PickWords(agentName, place, more)
	c.Title, c.Text, c.Caption, c.Secret = words.Title, words.Text, words.Caption, true
	c.Options = make([]sdui.PermissionOption, 0, len(en.Options))
	for i, o := range en.Options {
		option := sdui.PermissionOption{ID: o.OptionID, Label: o.Name, Shortcut: "opt+" + strconv.Itoa(i+1)}
		if o.OptionID == secretDeny {
			option.Kind = secretDeny
		}
		c.Options = append(c.Options, option)
	}
}

func isPick(en *entry) bool {
	return hub.IsAsk(en.Secret) && slices.ContainsFunc(en.Options, func(o harness.PermissionOption) bool { return acrossLabels[o.OptionID] == "" })
}

func foldPicks(c *permissionContent) {
	folded := len(c.Options) - 2
	if folded < 1 {
		return
	}
	for i := 1; i <= folded; i++ {
		c.Options[i].Menu, c.Options[i].Shortcut = true, ""
	}
	c.Options[folded+1].Shortcut = "opt+2"
	c.Caption = hub.FoldedCaption(c.Caption, folded)
}

func hidePicks(entries []*entry) {
	for _, en := range entries {
		if en.Kind == entryPermission && isPick(en) {
			en.Options = nil
		}
	}
}

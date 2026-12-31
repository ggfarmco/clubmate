package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/automation"
)

const (
	actionPrompt = "prompt"
	actionNew    = "new"
	actionNotify = "notify"
	actionOther  = "other"

	triggerPrefix  = "tr_"
	hookNamePrefix = "hook: "
	creatorSelf    = automation.PluginCreatorPrefix + "hooks"
	sessionField   = "{{payload.session}}"
	maxActionText  = 8000
)

var errActionText = fmt.Errorf("an action needs its text, at most %d characters", maxActionText)

type trigger struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	On        string          `json:"on"`
	Command   string          `json:"command"`
	Args      json.RawMessage `json:"args"`
	Enabled   bool            `json:"enabled"`
	CreatedBy string          `json:"createdBy"`
}

type triggerList struct {
	Triggers []trigger `json:"triggers"`
}

type actionArgs struct {
	Session string `json:"session"`
	Text    string `json:"text"`
	Prompt  string `json:"prompt"`
	Message string `json:"message"`
}

func (t trigger) ours() bool {
	return t.CreatedBy == creatorSelf
}

func (t trigger) hookEvent() (clubEvent, bool) {
	return clubEventByTopic(t.On)
}

func (t trigger) shown() bool {
	_, ok := t.hookEvent()
	return ok && (t.ours() || strings.HasPrefix(t.Name, hookNamePrefix))
}

func (t trigger) action() (kind, text, session string) {
	var args actionArgs
	_ = json.Unmarshal(t.Args, &args)
	switch t.Command {
	case cmdid.AgentsPrompt:
		if args.Session != sessionField {
			session = args.Session
		}
		return actionPrompt, args.Text, session
	case cmdid.AgentsNew:
		return actionNew, args.Prompt, ""
	case "notify.post":
		return actionNotify, args.Message, ""
	}
	return actionOther, t.Command, ""
}

type actionSpec struct {
	name    string
	command string
	args    string
}

func buildAction(ev clubEvent, action, text, session string) (actionSpec, error) {
	if text == "" || len(text) > maxActionText {
		return actionSpec{}, errActionText
	}
	if ev.Topic == "" {
		return actionSpec{}, fmt.Errorf("event: %s takes only a script of this Mac, not an action", ev.ID)
	}
	spec := actionSpec{name: fmt.Sprintf("%s%s · %s", hookNamePrefix, ev.ID, action)}
	var args map[string]string
	switch action {
	case actionPrompt:
		session = strings.TrimSpace(session)
		hasSession := ev.ID == eventSession || ev.ID == eventTurn
		switch {
		case session == "" && hasSession:
			session = sessionField
		case session == "":
			return actionSpec{}, fmt.Errorf("session: the %s event names no session, so say which agent session to prompt", ev.ID)
		case strings.ContainsAny(session, " \t\n"):
			return actionSpec{}, errors.New("session: an agent session id")
		}
		spec.command = cmdid.AgentsPrompt
		args = map[string]string{"session": session, "text": text}
	case actionNew:
		spec.command = cmdid.AgentsNew
		args = map[string]string{"prompt": text}
	case actionNotify:
		spec.command = "notify.post"
		args = map[string]string{"title": ev.Name, "message": text}
	default:
		return actionSpec{}, fmt.Errorf("action: %q is not prompt, new or notify", action)
	}
	raw, err := json.Marshal(args)
	spec.args = string(raw)
	return spec, err
}

func (a *app) triggers(ctx context.Context, workspace string) ([]trigger, error) {
	ctx, cancel := within(ctx, callWait)
	defer cancel()
	var out triggerList
	if err := a.h.RunCommand(ctx, cmdid.TriggersList, workspace, struct{}{}, &out); err != nil {
		return nil, err
	}
	return out.Triggers, nil
}

func (a *app) ownTrigger(ctx context.Context, workspace, id, seen string) (trigger, error) {
	all, err := a.triggers(ctx, workspace)
	if err != nil {
		return trigger{}, fmt.Errorf("triggers: %w", err)
	}
	for _, t := range all {
		if t.ID == id {
			if !t.ours() {
				return trigger{}, fmt.Errorf("trigger %s was not made on the Hooks screen; ask an agent to change it", id)
			}
			return t, checkSeen(t.row(), seen)
		}
	}
	return trigger{}, errHookGone
}

type triggerArgs struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	On      string `json:"on,omitempty"`
	Command string `json:"command,omitempty"`
	Args    string `json:"args,omitempty"`
	Owner   string `json:"owner,omitempty"`
}

func (a *app) saveAction(ctx context.Context, workspace string, row saveRow, replace, seen string) (string, error) {
	ev, ok := clubEventByID(row.Event)
	if !ok {
		return "", fmt.Errorf("event %q is not a Clubmate hook event", row.Event)
	}
	spec, err := buildAction(ev, row.Action, row.Text, row.Session)
	if err != nil {
		return "", err
	}
	if replace != "" {
		t, err := a.ownTrigger(ctx, workspace, replace, seen)
		if err != nil {
			return "", err
		}
		if !t.row().Editable {
			return "", errNotEditable
		}
	}
	ctx, cancel := within(ctx, callWait)
	defer cancel()
	var out trigger
	if replace != "" {
		args := triggerArgs{ID: replace, Name: spec.name, On: ev.Topic, Command: spec.command, Args: spec.args}
		err = a.h.RunCommand(ctx, cmdid.TriggersUpdate, workspace, args, &out)
	} else {
		args := triggerArgs{Name: spec.name, On: ev.Topic, Command: spec.command, Args: spec.args, Owner: automation.OwnerNone}
		err = a.h.RunCommand(ctx, cmdid.TriggersAdd, workspace, args, &out)
	}
	if err != nil {
		return "", fmt.Errorf("triggers: %w", err)
	}
	return out.ID, nil
}

func (a *app) toggleAction(ctx context.Context, workspace string, args idArgs) (bool, error) {
	t, err := a.ownTrigger(ctx, workspace, args.ID, args.Seen)
	if err != nil {
		return false, err
	}
	command := cmdid.TriggersPause
	if !t.Enabled {
		command = cmdid.TriggersResume
	}
	ctx, cancel := within(ctx, callWait)
	defer cancel()
	if err := a.h.RunCommand(ctx, command, workspace, triggerArgs{ID: args.ID}, nil); err != nil {
		return false, fmt.Errorf("triggers: %w", err)
	}
	return !t.Enabled, nil
}

func (a *app) deleteAction(ctx context.Context, workspace string, args idArgs) error {
	if _, err := a.ownTrigger(ctx, workspace, args.ID, args.Seen); err != nil {
		return err
	}
	ctx, cancel := within(ctx, callWait)
	defer cancel()
	if err := a.h.RunCommand(ctx, cmdid.TriggersDelete, workspace, triggerArgs{ID: args.ID}, nil); err != nil {
		return fmt.Errorf("triggers: %w", err)
	}
	return nil
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/automation"
)

const (
	pushRuleTimeout  = 10 * time.Second
	pushTriggerOwner = automation.PluginCreatorPrefix + "remote"
)

var errPushRuleWorkspace = errors.New("name the workspace of the Push to phone rule")

type pushRuleArgs struct {
	On *bool `json:"on"`
}

type pushRuleReply struct {
	On      bool `json:"on"`
	Missing bool `json:"missing"`
}

type pushTrigger struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	CreatedBy string `json:"createdBy"`
}

type triggerID struct {
	ID string `json:"id"`
}

func (a *app) pushRule(ctx context.Context, workspace string, args pushRuleArgs) (pushRuleReply, error) {
	if workspace == "" {
		return pushRuleReply{}, errPushRuleWorkspace
	}
	if args.On == nil {
		return a.readPushRule(ctx, workspace)
	}
	a.seedMu.Lock()
	defer a.seedMu.Unlock()
	return a.setPushRule(ctx, workspace, *args.On)
}

func (a *app) readPushRule(ctx context.Context, workspace string) (pushRuleReply, error) {
	list, id, err := a.pushTriggers(ctx, workspace)
	if err != nil {
		return pushRuleReply{}, err
	}
	i := findPushTrigger(list, id)
	if i < 0 {
		return pushRuleReply{Missing: true}, nil
	}
	return pushRuleReply{On: list[i].Enabled}, nil
}

func (a *app) setPushRule(ctx context.Context, workspace string, on bool) (pushRuleReply, error) {
	list, id, err := a.pushTriggers(ctx, workspace)
	if err != nil {
		return pushRuleReply{}, err
	}
	i := findPushTrigger(list, id)
	if i < 0 {
		if !on {
			return pushRuleReply{Missing: true}, nil
		}
		return pushRuleReply{On: true}, a.addPushTrigger(ctx, workspace)
	}
	if list[i].ID != id {
		if err := a.store.StorageSet(ctx, pushTriggerKey+workspace, list[i].ID); err != nil {
			return pushRuleReply{}, err
		}
	}
	if list[i].Enabled == on {
		return pushRuleReply{On: on}, nil
	}
	command := cmdid.TriggersPause
	if on {
		command = cmdid.TriggersResume
	}
	_, err = a.runTriggers(ctx, command, workspace, triggerID{ID: list[i].ID})
	return pushRuleReply{On: on}, err
}

func findPushTrigger(list []pushTrigger, marked string) int {
	if i := slices.IndexFunc(list, func(t pushTrigger) bool { return t.ID == marked }); i >= 0 {
		return i
	}
	return slices.IndexFunc(list, func(t pushTrigger) bool { return t.CreatedBy == pushTriggerOwner && t.Name == pushTriggerName })
}

func (a *app) pushTriggers(ctx context.Context, workspace string) ([]pushTrigger, string, error) {
	var id string
	if _, err := a.store.StorageGet(ctx, pushTriggerKey+workspace, &id); err != nil {
		return nil, "", err
	}
	out, err := a.runTriggers(ctx, cmdid.TriggersList, workspace, struct{}{})
	if err != nil {
		return nil, "", err
	}
	var reply struct {
		Triggers []pushTrigger `json:"triggers"`
	}
	if err := json.Unmarshal(out, &reply); err != nil {
		return nil, "", fmt.Errorf("%s in %s: %w", cmdid.TriggersList, workspace, err)
	}
	return reply.Triggers, id, nil
}

func (a *app) runTriggers(ctx context.Context, command, workspace string, args any) (json.RawMessage, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, pushRuleTimeout)
	defer cancel()
	out, err := a.srv.backend.Run(ctx, command, workspace, raw)
	if err != nil {
		return nil, fmt.Errorf("%s in %s: %w", command, workspace, err)
	}
	return out, nil
}

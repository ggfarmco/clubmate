package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/hooks/claudehooks"
)

const (
	sourceMac       = "mac"
	sourceRepo      = "repo"
	sourceWorkspace = "workspace"
	kindCopy        = "copy"
	kindScript      = "script"
	kindAction      = "action"
	offPrefix       = "off/"
	offIDPrefix     = "off_"
	macIDPrefix     = "mac:"
	repoIDPrefix    = "repo:"
	includeFile     = ".clubmate/worktree-include"
	includeEvent    = eventCreated
	builtinPrefix   = "builtin:"
	maxText         = 64 << 10
)

type Row struct {
	ID         string   `json:"id"`
	Source     string   `json:"source"`
	Path       string   `json:"path,omitempty"`
	Editable   bool     `json:"editable"`
	Manageable bool     `json:"manageable"`
	On         bool     `json:"on"`
	Kind       string   `json:"kind"`
	Matcher    string   `json:"matcher,omitempty"`
	Text       string   `json:"text"`
	Timeout    int      `json:"timeout,omitempty"`
	SameAs     string   `json:"sameAs,omitempty"`
	What       string   `json:"what,omitempty"`
	NeedsTrust bool     `json:"needsTrust,omitempty"`
	Legacy     bool     `json:"legacy,omitempty"`
	Action     string   `json:"action,omitempty"`
	Session    string   `json:"session,omitempty"`
	LastRun    *lastRun `json:"lastRun,omitempty"`
	Trigger    string   `json:"trigger,omitempty"`
}

type EventRow struct {
	Group        string `json:"group"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Topic        string `json:"topic,omitempty"`
	TakesMatcher bool   `json:"takesMatcher"`
	MatcherHint  string `json:"matcherHint,omitempty"`
	Hooks        []Row  `json:"hooks"`
}

type TrustRow struct {
	Repo    string   `json:"repo"`
	Changed []string `json:"changed"`
	Mac     bool     `json:"mac,omitempty"`
}

type ListReply struct {
	Project    string     `json:"project"`
	Projects   []string   `json:"projects"`
	Events     []EventRow `json:"events"`
	NeedsTrust []TrustRow `json:"needsTrust"`
	Disabled   []string   `json:"disabled"`
	Errors     []string   `json:"errors"`
}

type listArgs struct {
	Project string `json:"project"`
}

type gitScript struct {
	Event   string   `json:"event"`
	Path    string   `json:"path"`
	Legacy  bool     `json:"legacy"`
	Trusted bool     `json:"trusted"`
	LastRun *lastRun `json:"lastRun"`
}

type gitState struct {
	Repo       string      `json:"repo"`
	NeedsTrust bool        `json:"needsTrust"`
	Changed    []string    `json:"changed"`
	Scripts    []gitScript `json:"scripts"`
}

type builtinHook struct {
	Event   string `json:"event"`
	Matcher string `json:"matcher"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
	What    string `json:"what"`
}

func decode(cmd pluginsdk.CommandRun, v any) error {
	if len(cmd.Args) == 0 || string(cmd.Args) == "null" {
		return nil
	}
	if err := json.Unmarshal(cmd.Args, v); err != nil {
		return fmt.Errorf("invalid_params: %w", err)
	}
	return nil
}

func (a *app) projects(ctx context.Context, workspace string) ([]string, error) {
	ws, err := a.h.GetWorkspace(ctx, workspace)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, f := range ws.Folders {
		if !f.Missing {
			out = append(out, f.Path)
		}
	}
	return out, nil
}

func (a *app) pickProject(ctx context.Context, workspace, want string) (string, []string, error) {
	projects, err := a.projects(ctx, workspace)
	if err != nil {
		return "", nil, err
	}
	switch {
	case want == "" && len(projects) > 0:
		return projects[0], projects, nil
	case want == "":
		return "", projects, nil
	case slices.Contains(projects, want):
		return want, projects, nil
	}
	return "", nil, fmt.Errorf("project: %s is not a folder of this workspace", want)
}

func (a *app) paths(project string) claudehooks.Paths {
	cfg := claudehooks.ConfigDir()
	return claudehooks.Paths{ConfigDir: cfg, Project: project, Managed: a.managed, Plugins: claudehooks.PluginDirs(cfg)}
}

func (a *app) list(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var args listArgs
	if err := decode(cmd, &args); err != nil {
		return nil, err
	}
	project, projects, err := a.pickProject(ctx, cmd.WorkspaceID, args.Project)
	if err != nil {
		return nil, err
	}
	reply := ListReply{Project: project, Projects: projects, NeedsTrust: []TrustRow{}, Disabled: []string{}, Errors: []string{}}
	byEvent := map[string][]Row{}
	add := func(event string, row Row) { byEvent[event] = append(byEvent[event], row) }
	reply.Errors = append(reply.Errors, a.agentRows(ctx, project, add, &reply)...)
	a.builtinRows(ctx, cmd.WorkspaceID, add, &reply)
	a.repoRows(ctx, cmd.WorkspaceID, project, projects, add, &reply)
	a.localRows(ctx, cmd.WorkspaceID, add, &reply)
	a.actionRows(ctx, cmd.WorkspaceID, add, &reply)
	reply.Events = eventRows(byEvent)
	return reply, nil
}

func eventRows(byEvent map[string][]Row) []EventRow {
	var out []EventRow
	seen := map[string]bool{}
	claude := func(name string) {
		seen[name] = true
		out = append(out, EventRow{Group: groupClaude, ID: name, Name: name, TakesMatcher: claudehooks.TakesMatcher(name),
			MatcherHint: claudehooks.MatcherHint(name), Hooks: rowsOf(byEvent[name])})
	}
	for _, name := range claudehooks.Events {
		claude(name)
	}
	var extra []string
	for name := range byEvent {
		if !seen[name] && !isClubEvent(name) {
			extra = append(extra, name)
		}
	}
	slices.Sort(extra)
	for _, name := range extra {
		claude(name)
	}
	for _, ev := range clubEvents {
		out = append(out, EventRow{Group: groupClubmate, ID: ev.ID, Name: ev.Name, Topic: ev.Topic, Hooks: rowsOf(byEvent[ev.ID])})
	}
	return out
}

func isClubEvent(id string) bool {
	_, ok := clubEventByID(id)
	return ok
}

func rowsOf(rows []Row) []Row {
	if rows == nil {
		return []Row{}
	}
	return rows
}

func manageable(src claudehooks.Source) bool {
	return src == claudehooks.SourceUser || src == claudehooks.SourceProject || src == claudehooks.SourceLocal
}

func (a *app) agentRows(ctx context.Context, project string, add func(string, Row), reply *ListReply) []string {
	paths := a.paths(project)
	res, err := claudehooks.Load(paths)
	var errs []string
	if err != nil {
		errs = strings.Split(err.Error(), "\n")
	}
	for _, h := range res.Hooks {
		add(h.Event, Row{ID: h.ID, Source: string(h.Source), Path: h.Path, Editable: h.Editable, Manageable: manageable(h.Source),
			On: true, Kind: h.Kind, Matcher: h.Matcher, Text: h.Text, Timeout: h.Timeout, SameAs: string(h.SameAs)})
	}
	for src, off := range res.Disabled {
		if off {
			reply.Disabled = append(reply.Disabled, string(src))
		}
	}
	slices.Sort(reply.Disabled)
	return append(errs, a.offRows(ctx, paths, project, add)...)
}

func (a *app) offRows(ctx context.Context, paths claudehooks.Paths, project string, add func(string, Row)) []string {
	ctx, cancel := within(ctx, callWait)
	defer cancel()
	keys, err := a.h.StorageList(ctx, offPrefix)
	if err != nil {
		return []string{"off hooks: " + err.Error()}
	}
	owned := map[string]claudehooks.Source{}
	if paths.ConfigDir != "" {
		owned[claudehooks.UserPath(paths.ConfigDir)] = claudehooks.SourceUser
	}
	if project != "" {
		owned[claudehooks.ProjectPath(project, claudehooks.SourceProject)] = claudehooks.SourceProject
		owned[claudehooks.ProjectPath(project, claudehooks.SourceLocal)] = claudehooks.SourceLocal
	}
	var errs []string
	slices.Sort(keys)
	for _, key := range keys {
		var st claudehooks.Stored
		found, err := a.h.StorageGet(ctx, key, &st)
		if err != nil {
			errs = append(errs, "off hook "+key+": "+err.Error())
			continue
		}
		src, ok := owned[st.Path]
		if !found || !ok {
			continue
		}
		add(st.Event, offRow(strings.TrimPrefix(key, offPrefix), src, st))
	}
	return errs
}

type rawHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Prompt  string `json:"prompt"`
	URL     string `json:"url"`
	Server  string `json:"server"`
	Tool    string `json:"tool"`
	Timeout int    `json:"timeout"`
}

func offRow(id string, src claudehooks.Source, st claudehooks.Stored) Row {
	var r rawHook
	text := st.Text
	if text == "" {
		text = string(st.Raw)
	}
	_ = json.Unmarshal([]byte(text), &r)
	row := Row{ID: id, Source: string(src), Path: st.Path, Manageable: true, Kind: r.Type, Matcher: st.Matcher, Timeout: r.Timeout}
	switch r.Type {
	case claudehooks.KindPrompt, claudehooks.KindAgent:
		row.Text = r.Prompt
	case claudehooks.KindHTTP:
		row.Text = r.URL
	case claudehooks.KindMCPTool:
		row.Text = r.Server + "/" + r.Tool
	default:
		row.Text = r.Command
	}
	return row
}

func (a *app) builtinRows(ctx context.Context, workspace string, add func(string, Row), reply *ListReply) {
	ctx, cancel := within(ctx, callWait)
	defer cancel()
	var hooks []builtinHook
	if err := a.h.RunCommand(ctx, cmdBuiltin, workspace, struct{}{}, &hooks); err != nil {
		reply.Errors = append(reply.Errors, "Clubmate's own hooks: "+err.Error())
		return
	}
	for i, h := range hooks {
		add(h.Event, Row{ID: fmt.Sprintf("%s%d", builtinPrefix, i), Source: string(claudehooks.SourceClubmate), On: true,
			Kind: claudehooks.KindCommand, Matcher: h.Matcher, Text: h.Command, Timeout: h.Timeout, What: h.What})
	}
}

func (a *app) repoRows(ctx context.Context, workspace, project string, projects []string, add func(string, Row), reply *ListReply) {
	seen := map[string]bool{}
	for _, repo := range projects {
		st, err := a.gitState(ctx, workspace, repo)
		if err != nil {
			if msg := "git: " + err.Error(); !seen[msg] {
				seen[msg] = true
				reply.Errors = append(reply.Errors, msg)
			}
			continue
		}
		if st.NeedsTrust {
			reply.NeedsTrust = append(reply.NeedsTrust, TrustRow{Repo: repo, Changed: nonNil(st.Changed)})
		}
		if repo != project {
			continue
		}
		for _, s := range st.Scripts {
			path := filepath.Join(project, s.Path)
			add(s.Event, Row{ID: repoIDPrefix + s.Event, Source: sourceRepo, Path: path, On: true, Kind: kindScript,
				Text: fileText(path), NeedsTrust: !s.Trusted, Legacy: s.Legacy, LastRun: s.LastRun})
		}
		if path := filepath.Join(project, includeFile); fileText(path) != "" {
			add(includeEvent, Row{ID: repoIDPrefix + "copy", Source: sourceRepo, Path: path, On: true, Kind: kindCopy, Text: fileText(path)})
		}
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (a *app) gitState(ctx context.Context, workspace, repo string) (gitState, error) {
	ctx, cancel := within(ctx, callWait)
	defer cancel()
	var st gitState
	err := a.h.RunCommand(ctx, cmdHooksState, workspace, map[string]string{"repo": repo}, &st)
	return st, err
}

func fileText(path string) string {
	data, err := readAtMost(path, maxText)
	if err != nil || len(data) > maxText {
		return ""
	}
	return string(data)
}

func (a *app) localRows(ctx context.Context, workspace string, add func(string, Row), reply *ListReply) {
	var changed []string
	for _, ev := range clubEvents {
		st, found, err := a.localState(ctx, workspace, ev.ID)
		if err != nil {
			reply.Errors = append(reply.Errors, "this Mac's "+ev.ID+" script: "+err.Error())
			continue
		}
		if !found {
			continue
		}
		path, _ := a.localFile(workspace, ev.ID)
		text := st.rec.Script
		if !st.missing && st.changed {
			text = string(st.data)
		}
		row := Row{ID: macIDPrefix + ev.ID, Source: sourceMac, Path: path, Editable: true, Manageable: true, On: !st.rec.Off,
			Kind: kindScript, Text: text, NeedsTrust: st.changed}
		var last lastRun
		if ok, err := a.h.StorageGet(ctx, runKey(workspace, ev.ID), &last); err == nil && ok {
			row.LastRun = &last
		}
		if st.changed {
			changed = append(changed, ev.ID)
		}
		add(ev.ID, row)
	}
	if len(changed) > 0 {
		reply.NeedsTrust = append(reply.NeedsTrust, TrustRow{Changed: changed, Mac: true})
	}
}

func (a *app) actionRows(ctx context.Context, workspace string, add func(string, Row), reply *ListReply) {
	all, err := a.triggers(ctx, workspace)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			reply.Errors = append(reply.Errors, "actions: "+err.Error())
		}
		return
	}
	for _, t := range all {
		if !t.shown() {
			continue
		}
		ev, _ := t.hookEvent()
		kind, text, session := t.action()
		add(ev.ID, Row{ID: t.ID, Source: sourceWorkspace, Editable: t.ours() && kind != actionOther, Manageable: t.ours(), On: t.Enabled,
			Kind: kindAction, Text: text, Action: kind, Session: session, Trigger: t.ID})
	}
}

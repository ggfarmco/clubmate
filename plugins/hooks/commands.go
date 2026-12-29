package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/hooks/claudehooks"
	"clubmate/plugins/internal/claudecli"
	"clubmate/plugins/internal/gitrepo"
)

type saveRow struct {
	Source  string `json:"source"`
	Event   string `json:"event"`
	Matcher string `json:"matcher"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Timeout int    `json:"timeout"`
	Action  string `json:"action"`
	Session string `json:"session"`
}

type saveArgs struct {
	saveRow
	Project string `json:"project"`
	Replace string `json:"replace"`
	Seen    string `json:"seen"`
}

type idArgs struct {
	Project string `json:"project"`
	ID      string `json:"id"`
	Seen    string `json:"seen"`
}

type allowArgs struct {
	Project string `json:"project"`
	Event   string `json:"event"`
}

type saveReply struct {
	ID   string `json:"id,omitempty"`
	Path string `json:"path,omitempty"`
}

type toggleReply struct {
	ID string `json:"id"`
	On bool   `json:"on"`
}

type allowReply struct {
	Allowed bool `json:"allowed"`
}

func logError(what string, err error) {
	pluginsdk.LogError("hooks", what, err)
}

func (a *app) editableSource(ctx context.Context, workspace, source, project string) (string, error) {
	switch claudehooks.Source(source) {
	case claudehooks.SourceUser:
		cfg := claudecli.ConfigDir()
		if cfg == "" {
			return "", errors.New("the Claude Code config folder is unknown")
		}
		return claudehooks.UserPath(cfg), nil
	case claudehooks.SourceProject, claudehooks.SourceLocal:
		if project == "" {
			return "", errors.New("project: name the folder whose settings to write")
		}
		picked, _, err := a.pickProject(ctx, workspace, project)
		if err != nil {
			return "", err
		}
		path := claudehooks.ProjectPath(picked, claudehooks.Source(source))
		return path, insideProject(picked, path)
	}
	return "", fmt.Errorf("source %q: hooks are saved in user, project or local settings, a script of this Mac (mac) or an action (workspace)", source)
}

func (a *app) save(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := userOnly(cmd); err != nil {
		return nil, err
	}
	var args saveArgs
	if err := decode(cmd, &args); err != nil {
		return nil, err
	}
	row, ws := args.saveRow, cmd.WorkspaceID
	switch row.Source {
	case sourceMac:
		return a.saveMac(ctx, ws, args)
	case sourceWorkspace:
		id, err := a.saveAction(ctx, ws, row, args.Replace, args.Seen)
		return saveReply{ID: id}, err
	}
	if strings.HasPrefix(args.Replace, offIDPrefix) {
		return nil, errors.New("a hook that is off cannot be edited: turn it on first")
	}
	if !claudeEvent(row.Event) {
		return nil, fmt.Errorf("event %q is not a Claude Code hook event", row.Event)
	}
	path, err := a.editableSource(ctx, ws, row.Source, args.Project)
	if err != nil {
		return nil, err
	}
	hook := claudehooks.Hook{Event: row.Event, Matcher: row.Matcher, Kind: row.Kind, Text: row.Text, Timeout: row.Timeout}
	a.mu.Lock()
	defer a.mu.Unlock()
	if args.Replace != "" {
		found, err := a.locate(ctx, ws, idArgs{Project: args.Project, ID: args.Replace, Seen: args.Seen})
		if err != nil {
			return nil, err
		}
		if found.path != path {
			return nil, fmt.Errorf("source: the hook is in %s", found.path)
		}
	}
	if err := claudehooks.Save(path, hook, args.Replace); err != nil {
		return nil, gone(err)
	}
	return saveReply{Path: path}, nil
}

func (a *app) saveMac(ctx context.Context, workspace string, args saveArgs) (any, error) {
	event := args.Event
	if _, err := a.localFile(workspace, event); err != nil {
		return nil, err
	}
	if err := checkScript(args.Text); err != nil {
		return nil, err
	}
	if args.Replace != "" && args.Replace != macIDPrefix+event {
		return nil, fmt.Errorf("replace: a script of this Mac has the id %s%s", macIDPrefix, event)
	}
	path, _ := a.localFile(workspace, event)
	a.mu.Lock()
	defer a.mu.Unlock()
	st, found, err := a.localState(ctx, workspace, event)
	switch {
	case err != nil:
		return nil, err
	case found && args.Replace == "":
		return nil, fmt.Errorf("this Mac already has a script on %s: edit that one", event)
	case !found && args.Replace != "":
		return nil, errHookGone
	case found:
		if err := checkSeen(macRow(event, path, st), args.Seen); err != nil {
			return nil, err
		}
	}
	if err := a.saveLocal(ctx, workspace, event, args.Text, st.rec.Off); err != nil {
		return nil, err
	}
	return saveReply{ID: macIDPrefix + event, Path: path}, nil
}

func insideProject(project, path string) error {
	if !gitrepo.Within(gitrepo.Canonical(path), gitrepo.Canonical(project)) {
		return fmt.Errorf("%s leads outside the project folder: change it by hand", path)
	}
	return nil
}

type located struct {
	path string
	hook claudehooks.Hook
}

func gone(err error) error {
	if errors.Is(err, claudehooks.ErrNotFound) {
		return pluginsdk.WithReason(contract.ReasonGone, err)
	}
	return err
}

func (a *app) locate(ctx context.Context, workspace string, args idArgs) (located, error) {
	picked, _, err := a.pickProject(ctx, workspace, args.Project)
	if err != nil {
		return located{}, err
	}
	res, loadErr := claudehooks.Load(a.paths(picked))
	for _, h := range res.Hooks {
		if h.ID == args.ID && manageable(h.Source) {
			if h.Source == claudehooks.SourceProject || h.Source == claudehooks.SourceLocal {
				if err := insideProject(picked, h.Path); err != nil {
					return located{}, err
				}
			}
			if checkSeen(settingsRow(h), args.Seen) != nil {
				return located{}, errHookMoved
			}
			return located{path: h.Path, hook: h}, nil
		}
	}
	if loadErr != nil {
		return located{}, gone(fmt.Errorf("%w (%v)", claudehooks.ErrNotFound, loadErr))
	}
	return located{}, gone(claudehooks.ErrNotFound)
}

var errRepoRow = errors.New("scripts in the repo are files in git: change them there")

func checkID(id string) error {
	switch {
	case id == "":
		return errors.New("id: required")
	case strings.HasPrefix(id, repoIDPrefix), strings.HasPrefix(id, builtinPrefix):
		return errRepoRow
	}
	return nil
}

func (a *app) remove(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := userOnly(cmd); err != nil {
		return nil, err
	}
	var args idArgs
	if err := decode(cmd, &args); err != nil {
		return nil, err
	}
	if err := checkID(args.ID); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	switch {
	case strings.HasPrefix(args.ID, triggerPrefix):
		return nil, a.deleteAction(ctx, ws, args)
	case strings.HasPrefix(args.ID, macIDPrefix):
		a.mu.Lock()
		defer a.mu.Unlock()
		event := strings.TrimPrefix(args.ID, macIDPrefix)
		if _, err := a.localNow(ctx, ws, event, args.Seen); err != nil {
			return nil, err
		}
		return nil, a.deleteLocal(ctx, ws, event)
	case strings.HasPrefix(args.ID, offIDPrefix):
		a.mu.Lock()
		defer a.mu.Unlock()
		if _, err := a.storedOff(ctx, args.ID); err != nil {
			return nil, err
		}
		return nil, a.h.StorageDelete(ctx, offPrefix+args.ID)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	found, err := a.locate(ctx, ws, args)
	if err != nil {
		return nil, err
	}
	return nil, gone(claudehooks.Delete(found.path, args.ID))
}

func offID(st claudehooks.Stored) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%s\x00%d", st.Path, st.Event, st.Matcher, st.Text, time.Now().UnixNano()))
	return offIDPrefix + hex.EncodeToString(sum[:8])
}

func (a *app) toggle(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := userOnly(cmd); err != nil {
		return nil, err
	}
	var args idArgs
	if err := decode(cmd, &args); err != nil {
		return nil, err
	}
	if err := checkID(args.ID); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	switch {
	case strings.HasPrefix(args.ID, triggerPrefix):
		on, err := a.toggleAction(ctx, ws, args)
		return toggleReply{ID: args.ID, On: on}, err
	case strings.HasPrefix(args.ID, macIDPrefix):
		on, err := a.toggleLocal(ctx, ws, strings.TrimPrefix(args.ID, macIDPrefix), args.Seen)
		return toggleReply{ID: args.ID, On: on}, err
	case strings.HasPrefix(args.ID, offIDPrefix):
		return a.turnOn(ctx, args.ID)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	found, err := a.locate(ctx, ws, args)
	if err != nil {
		return nil, err
	}
	st, err := claudehooks.TurnOff(found.path, args.ID)
	if err != nil {
		return nil, gone(err)
	}
	id := offID(st)
	if err := a.h.StorageSet(ctx, offPrefix+id, st); err != nil {
		if back := claudehooks.TurnOn(st); back != nil {
			return nil, errors.Join(err, back)
		}
		return nil, err
	}
	return toggleReply{ID: id, On: false}, nil
}

func (a *app) storedOff(ctx context.Context, id string) (claudehooks.Stored, error) {
	var st claudehooks.Stored
	found, err := a.h.StorageGet(ctx, offPrefix+id, &st)
	if err == nil && !found {
		err = pluginsdk.WithReason(contract.ReasonGone, errors.New("this hook is not off any more"))
	}
	return st, err
}

func (a *app) turnOn(ctx context.Context, id string) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.storedOff(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := claudehooks.TurnOn(st); err != nil {
		return nil, err
	}
	if err := a.h.StorageDelete(ctx, offPrefix+id); err != nil {
		return nil, err
	}
	return toggleReply{ID: id, On: true}, nil
}

func (a *app) localNow(ctx context.Context, workspace, event, seen string) (localRecord, error) {
	path, err := a.localFile(workspace, event)
	if err != nil {
		return localRecord{}, err
	}
	st, found, err := a.localState(ctx, workspace, event)
	switch {
	case err != nil:
		return localRecord{}, err
	case !found:
		return localRecord{}, errHookGone
	}
	return st.rec, checkSeen(macRow(event, path, st), seen)
}

func (a *app) toggleLocal(ctx context.Context, workspace, event, seen string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rec, err := a.localNow(ctx, workspace, event, seen)
	if err != nil {
		return false, err
	}
	rec.Off = !rec.Off
	if err := a.h.StorageSet(ctx, localKey(workspace, event), rec); err != nil {
		return false, err
	}
	return !rec.Off, nil
}

func (a *app) allow(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := userOnly(cmd); err != nil {
		return nil, err
	}
	var args allowArgs
	if err := decode(cmd, &args); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	if args.Event != "" {
		if args.Project != "" {
			return nil, errors.New("give project for the scripts of a repo or event for a script of this Mac, not both")
		}
		allowed, err := a.allowLocal(ctx, ws, args.Event)
		return allowReply{Allowed: allowed}, err
	}
	project, projects, err := a.pickProject(ctx, ws, args.Project)
	switch {
	case err != nil:
		return nil, err
	case args.Project == "" || project == "" || !slices.Contains(projects, project):
		return nil, errors.New("project: required, a folder of this workspace")
	}
	var out allowReply
	if err := a.h.RunCommand(ctx, cmdHooksAllow, ws, map[string]string{"repo": project}, &out); err != nil {
		return nil, fmt.Errorf("git: %w", err)
	}
	return out, nil
}

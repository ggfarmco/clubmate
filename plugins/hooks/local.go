package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/hookrun"
)

const (
	localFolder    = "local"
	localPrefix    = "local/"
	runsPrefix     = "runs/"
	notifiedPrefix = "notified/"
	maxScript      = 48 << 10
	envPrefix      = "CLUBMATE_HOOK_"
	statusOK       = "ok"
	statusFailed   = "failed"
	statusTimedOut = "timed out"
	statusSkipped  = "skipped"
	skippedChanged = "the script changed on disk since it was saved on the Hooks screen; allow it there"
	skippedBusy    = "the previous run of this script in this folder still runs"
	notifyKind     = "info"
	changedTitle   = "Hook script skipped"
	deniedText     = "denied by user"
)

var (
	errScriptSize = fmt.Errorf("a script holds 1 to %d bytes of text", maxScript)
	errBadWork    = errors.New("workspace id: no path separators")
)

type localRecord struct {
	Script  string    `json:"script"`
	SHA256  string    `json:"sha256"`
	SavedAt time.Time `json:"savedAt"`
	Off     bool      `json:"off,omitempty"`
}

type lastRun struct {
	At     time.Time `json:"at"`
	Status string    `json:"status"`
	Tail   string    `json:"tail,omitempty"`
}

type localArgs struct {
	Workspace string            `json:"workspace"`
	Event     string            `json:"event"`
	Dir       string            `json:"dir"`
	Env       map[string]string `json:"env"`
}

type localResult struct {
	Ran    int    `json:"ran"`
	Failed string `json:"failed"`
}

type notifyRequest struct {
	WorkspaceID string `json:"workspaceId"`
	Title       string `json:"title"`
	Message     string `json:"message"`
	Kind        string `json:"kind"`
	Quiet       bool   `json:"quiet,omitempty"`
}

func localKey(workspace, event string) string {
	return localPrefix + workspace + "/" + event
}

func runKey(workspace, event string) string {
	return runsPrefix + workspace + "/" + event
}

func (a *app) localFile(workspace, event string) (string, error) {
	if workspace == "" || strings.ContainsAny(workspace, `/\`) || workspace == "." || workspace == ".." {
		return "", errBadWork
	}
	if _, ok := clubEventByID(event); !ok {
		return "", fmt.Errorf("event %q is not a Clubmate hook event", event)
	}
	return filepath.Join(a.stateDir, localFolder, workspace, event+".sh"), nil
}

func sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func readAtMost(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(n)+1))
}

func (a *app) readRecord(ctx context.Context, workspace, event string) (localRecord, bool, error) {
	var rec localRecord
	found, err := a.h.StorageGet(ctx, localKey(workspace, event), &rec)
	return rec, found && err == nil, err
}

type localState struct {
	rec     localRecord
	data    []byte
	changed bool
	missing bool
}

func (a *app) localState(ctx context.Context, workspace, event string) (localState, bool, error) {
	path, err := a.localFile(workspace, event)
	if err != nil {
		return localState{}, false, err
	}
	var st localState
	for range 2 {
		rec, found, err := a.readRecord(ctx, workspace, event)
		if err != nil || !found {
			return localState{}, false, err
		}
		st = localState{rec: rec}
		data, err := readAtMost(path, maxScript)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			st.missing, st.changed = true, true
		case err != nil:
			return localState{}, false, err
		default:
			st.data = data
			st.changed = len(data) > maxScript || sum(data) != rec.SHA256
		}
		if !st.changed {
			break
		}
	}
	return st, true, nil
}

func checkScript(text string) error {
	if text == "" || len(text) > maxScript || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return errScriptSize
	}
	return nil
}

func (a *app) saveLocal(ctx context.Context, workspace, event, text string, off bool) error {
	path, err := a.localFile(workspace, event)
	if err != nil {
		return err
	}
	if err := checkScript(text); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := writeFile(path, []byte(text)); err != nil {
		return err
	}
	rec := localRecord{Script: text, SHA256: sum([]byte(text)), SavedAt: time.Now().UTC(), Off: off}
	return a.h.StorageSet(ctx, localKey(workspace, event), rec)
}

func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".script-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (a *app) deleteLocal(ctx context.Context, workspace, event string) error {
	path, err := a.localFile(workspace, event)
	if err != nil {
		return err
	}
	if err := a.h.StorageDelete(ctx, localKey(workspace, event)); err != nil {
		return err
	}
	if err := a.h.StorageDelete(ctx, notifiedPrefix+workspace+"/"+event); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (a *app) runLocal(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.Via != gitPlugin || cmd.Agent || cmd.Caller != "" {
		return nil, errGitOnly
	}
	var args localArgs
	if err := decode(cmd, &args); err != nil {
		return nil, err
	}
	workspace := cmd.WorkspaceID
	if args.Workspace != "" && args.Workspace != workspace {
		return nil, errors.New("workspace: differs from the call's workspace")
	}
	if _, err := a.localFile(workspace, args.Event); err != nil {
		return nil, err
	}
	if ev, _ := clubEventByID(args.Event); ev.secret {
		return nil, errSecretEvent
	}
	if !filepath.IsAbs(args.Dir) {
		return nil, errors.New("dir: an absolute folder path is required")
	}
	st, found, err := a.localState(ctx, workspace, args.Event)
	if err != nil {
		return nil, err
	}
	if !found || st.rec.Off {
		return localResult{}, nil
	}
	if info, err := os.Stat(args.Dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("dir: %s is not a folder", args.Dir)
	}
	if st.changed {
		a.skipChanged(ctx, workspace, args.Event, st)
		return localResult{}, nil
	}
	key := workspace + "/" + args.Event + "/" + args.Dir
	if !a.claim(key) {
		a.storeRun(ctx, workspace, args.Event, lastRun{At: time.Now().UTC(), Status: statusSkipped, Tail: skippedBusy})
		return localResult{}, nil
	}
	defer a.release(key)
	return a.execLocal(ctx, workspace, args, st.data), nil
}

func (a *app) execLocal(ctx context.Context, workspace string, args localArgs, data []byte) localResult {
	env := map[string]string{}
	for k, v := range args.Env {
		if strings.HasPrefix(k, envPrefix) {
			env[k] = v
		}
	}
	name := args.Event + ".sh"
	res, err := hookrun.Run(ctx, hookrun.Spec{Dir: args.Dir, Name: name, Data: data, Env: env, Timeout: localTimeout})
	last := lastRun{At: time.Now().UTC(), Status: statusOK, Tail: res.Tail}
	out := localResult{Ran: 1}
	switch {
	case err != nil:
		last.Status, last.Tail = statusFailed, err.Error()
		out.Failed = fmt.Sprintf("%s (this Mac) failed: %s", name, err)
	case res.TimedOut:
		last.Status = statusTimedOut
		out.Failed = failedText(name, "timed out", res.Tail)
	case res.ExitCode != 0:
		last.Status = statusFailed
		out.Failed = failedText(name, fmt.Sprintf("exit status %d", res.ExitCode), res.Tail)
	}
	a.storeRun(ctx, workspace, args.Event, last)
	return out
}

func failedText(name, cause, tail string) string {
	if tail == "" {
		return fmt.Sprintf("%s (this Mac) failed: %s", name, cause)
	}
	return fmt.Sprintf("%s (this Mac) failed: %s: %s", name, cause, tail)
}

func (a *app) storeRun(ctx context.Context, workspace, event string, last lastRun) {
	ctx, cancel := detached(ctx)
	defer cancel()
	if err := a.h.StorageSet(ctx, runKey(workspace, event), last); err != nil {
		logError("store run "+event, err)
	}
}

func (a *app) skipChanged(ctx context.Context, workspace, event string, st localState) {
	a.storeRun(ctx, workspace, event, lastRun{At: time.Now().UTC(), Status: statusSkipped, Tail: skippedChanged})
	ctx, cancel := detached(ctx)
	defer cancel()
	mark := "missing"
	if !st.missing {
		mark = sum(st.data)
	}
	key := notifiedPrefix + workspace + "/" + event
	var seen string
	if found, err := a.h.StorageGet(ctx, key, &seen); err != nil || found && seen == mark {
		logError("read "+key, err)
		return
	}
	req := notifyRequest{
		WorkspaceID: workspace, Title: changedTitle, Kind: notifyKind, Quiet: true,
		Message: fmt.Sprintf("The %s script of this Mac did not run: it changed on disk and needs trust. Allow it on the Hooks screen.", event),
	}
	if err := a.h.Call(ctx, "notify.post", req, nil); err != nil {
		logError("notify", err)
		return
	}
	logError("store "+key, a.h.StorageSet(ctx, key, mark))
}

func (a *app) allowLocal(ctx context.Context, workspace, event string) (bool, error) {
	st, found, err := a.localState(ctx, workspace, event)
	if err != nil {
		return false, err
	}
	switch {
	case !found:
		return false, fmt.Errorf("no script of this Mac on %s", event)
	case st.missing:
		return false, fmt.Errorf("the %s script file is gone from disk; save it again", event)
	case !st.changed:
		return true, nil
	}
	if err := checkScript(string(st.data)); err != nil {
		return false, err
	}
	args := map[string]string{
		"event":  event,
		"sha256": sum(st.data),
		"size":   fmt.Sprintf("%d bytes, %d lines", len(st.data), strings.Count(string(st.data), "\n")),
		"runs":   "on this Mac, for every project of the workspace",
	}
	if err := a.h.Approve(ctx, workspace, "Run the "+event+" script of this Mac", cmdAllow, args, string(st.data)); err != nil {
		if strings.Contains(err.Error(), deniedText) {
			return false, nil
		}
		return false, err
	}
	rec := localRecord{Script: string(st.data), SHA256: sum(st.data), SavedAt: time.Now().UTC(), Off: st.rec.Off}
	return true, a.h.StorageSet(ctx, localKey(workspace, event), rec)
}

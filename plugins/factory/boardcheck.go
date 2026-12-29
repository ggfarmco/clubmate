package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	authorUnknown Address = "unknown"

	addrPlugin    = "plugin"
	sessionPrefix = addrSession + ":"
	editTime      = "2 Jan 15:04"
)

var (
	errEditMissing    = errors.New("invalid_params: give edit, the number that factory_board returns for this board: read the board with factory_board, then write")
	errWithdrawOthers = errors.New("only the user can withdraw it")
	errNoPendingYet   = errors.New("this board has no pending change")
)

type editConflict struct {
	Read, Now int
	By        *Editor
}

func (e *editConflict) Error() string {
	return e.text("")
}

func (e *editConflict) text(who string) string {
	if who == "" {
		who = "someone"
		if e.By != nil {
			who = string(e.By.By)
		}
	}
	at := ""
	if e.By != nil && !e.By.At.IsZero() {
		at = " at " + e.By.At.In(time.Local).Format(editTime)
	}
	return fmt.Sprintf("this board changed since edit %d: %s changed it%s; it is at edit %d now", e.Read, who, at, e.Now)
}

type staleEdit string

func (e staleEdit) Error() string { return string(e) }

type foreignPending struct {
	By Address
}

func (e *foreignPending) Error() string {
	return fmt.Sprintf("the pending change also holds edits of %s: %v", e.By, errWithdrawOthers)
}

func agentCall(cmd pluginsdk.CommandRun) bool {
	switch cmd.Via {
	case "", pluginsdk.ViaRemote, pluginsdk.ViaCore:
		return cmd.Caller != "" || cmd.Agent
	}
	return false
}

func (a *app) editorOf(ctx context.Context, cmd pluginsdk.CommandRun) Editor {
	by := Editor{By: actorOf(ctx), At: a.now()}
	switch {
	case agentCall(cmd) && cmd.Caller != "":
		by.By = Address(sessionPrefix + cmd.Caller)
	case agentCall(cmd):
		by.By = Address(sessionPrefix + addrAgent)
	case !isUser(cmd):
		by.By = Address(addrPlugin + ":" + cmd.Via)
	}
	return by
}

func checkEdit(b Board, cmd pluginsdk.CommandRun, edit *int) error {
	if edit == nil {
		if agentCall(cmd) {
			return errEditMissing
		}
		return nil
	}
	return sameEdit(b, *edit)
}

func sameEdit(b Board, edit int) error {
	if edit == b.Edit {
		return nil
	}
	return &editConflict{Read: edit, Now: b.Edit, By: b.Edited}
}

func (a *app) editError(ctx context.Context, cmd pluginsdk.CommandRun, err error) error {
	if conflict, ok := errors.AsType[*editConflict](err); ok {
		text := conflict.text(a.editorName(ctx, cmd, conflict.By))
		if agentCall(cmd) {
			text += ". Read it with factory_board and try again"
		}
		return staleEdit(text)
	}
	if foreign, ok := errors.AsType[*foreignPending](err); ok {
		return fmt.Errorf("the pending change also holds edits of %s: %w", a.editorName(ctx, cmd, &Editor{By: foreign.By}), errWithdrawOthers)
	}
	return err
}

func (a *app) editorName(ctx context.Context, cmd pluginsdk.CommandRun, by *Editor) string {
	switch {
	case by == nil:
		return ""
	case by.By == authorUnknown:
		return "an earlier author"
	case by.By == actorOf(ctx) && isUser(cmd):
		return "you"
	case by.By == userLocal:
		return "the user"
	case isHuman(by.By):
		return a.humanName(cmd.WorkspaceID, by.By)
	}
	session, ok := strings.CutPrefix(string(by.By), sessionPrefix)
	switch {
	case !ok:
		return string(by.By)
	case session == cmd.Caller:
		return "this session"
	case session == addrAgent:
		return "an agent"
	}
	title := ""
	if a.titles != nil {
		title = a.titles.sessionTitle(ctx, cmd.WorkspaceID, session)
	}
	if title == "" {
		return "session " + session
	}
	return fmt.Sprintf("session “%s” (%s)", title, session)
}

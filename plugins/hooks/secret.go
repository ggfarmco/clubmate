package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitapi"
	"clubmate/plugins/internal/hookrun"
	"clubmate/plugins/internal/secretsapi"
)

const (
	secretsPlugin = "secrets"
	secretTimeout = 5 * time.Second
	maxDecision   = 64 << 10
	changedCause  = "it changed on disk and needs trust. Allow it on the Hooks screen"
)

var (
	errSecretsOnly = errors.New("hooks.run-secret is only for the secrets plugin")
	errSecretEvent = errors.New("event: only the secrets plugin runs a script of this event")
	errOtherEvent  = errors.New("event: not an event of a secret")
)

func (a *app) runSecret(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.Via != secretsPlugin || cmd.Agent || cmd.Caller != "" {
		return nil, errSecretsOnly
	}
	var args secretsapi.HookRun
	if err := decode(cmd, &args); err != nil {
		return nil, err
	}
	path, err := a.localFile(args.Workspace, args.Event)
	if err != nil {
		return nil, err
	}
	if ev, _ := clubEventByID(args.Event); !ev.secret {
		return nil, errOtherEvent
	}
	st, found, err := a.localState(ctx, args.Workspace, args.Event)
	if err != nil {
		return nil, err
	}
	switch {
	case !found || st.rec.Off:
		return secretsapi.HookRan{}, nil
	case st.changed && args.Event == eventSecretAsked:
		a.storeRun(ctx, args.Workspace, args.Event, gitapi.HookRun{At: time.Now().UTC(), Status: statusSkipped, Tail: skippedChanged})
		return secretsapi.HookRan{Failed: changedCause, Hash: sum(st.data)}, nil
	case st.changed:
		a.skipChanged(ctx, args.Workspace, args.Event, st)
		return secretsapi.HookRan{}, nil
	}
	return a.execSecret(ctx, filepath.Dir(path), args, st), nil
}

func (a *app) execSecret(ctx context.Context, dir string, args secretsapi.HookRun, st localState) secretsapi.HookRan {
	res, err := hookrun.Run(ctx, hookrun.Spec{
		Dir: dir, Name: args.Event + ".sh", Data: st.data, Timeout: secretTimeout,
		Stdin: []byte(args.Input), DropEnv: args.DropEnv, MaxStdout: maxDecision,
	})
	last := gitapi.HookRun{At: time.Now().UTC(), Status: statusOK, Tail: res.Tail}
	out := secretsapi.HookRan{Ran: true, Output: string(res.Stdout), Hash: st.rec.SHA256}
	switch {
	case err != nil:
		last.Status, last.Tail, out.Failed = statusFailed, err.Error(), "it did not start"
	case res.TimedOut:
		last.Status, out.Failed = statusTimedOut, fmt.Sprintf("it took more than %d seconds", secretTimeout/time.Second)
	case res.ExitCode != 0:
		last.Status, out.Failed = statusFailed, fmt.Sprintf("it ended with exit status %d", res.ExitCode)
	}
	a.storeRun(ctx, args.Workspace, args.Event, last)
	return out
}

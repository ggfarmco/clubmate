package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"clubmate/pkg/docext"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/gitrepo"
)

const restoreLimit = 5 * time.Second

var errRestoreCaller = errors.New("only Clubmate itself restores a document, for a person who takes a change back")

func (d *docs) restoreCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	// A call of an agent that goes through the agents plugin comes with the name of the plugin and no session. Only its subject tells.
	if cmd.Via != agentsPlugin || cmd.Agent || cmd.Caller != "" || !pluginsdk.IsPerson(ctx) {
		return nil, errRestoreCaller
	}
	var args docsapi.RestoreArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	return d.restore(ctx, cmd.WorkspaceID, args)
}

func (d *docs) restore(ctx context.Context, workspaceID string, args docsapi.RestoreArgs) (docsapi.RestoreReply, error) {
	ctx, cancel := context.WithTimeout(ctx, restoreLimit)
	defer cancel()
	ws, scope, err := d.exact(ctx, workspaceID, args.Path)
	if err != nil {
		return docsapi.RestoreReply{}, err
	}
	reply, err := overwrite(ctx, args, func(path string) bool { return scope(path) && d.reviewed(ctx, ws, path) })
	if reply.Restored {
		d.restored(d.h.Own("show a document that went back"), ws.ID, gitrepo.Canonical(filepath.Clean(args.Path)), []byte(args.Text))
	}
	return reply, err
}

// overwrite writes a text only over the version that the caller knows. Another process can still write between the last look and the rename:
// there is no lock that an editor would respect.
func overwrite(ctx context.Context, args docsapi.RestoreArgs, allow func(string) bool) (docsapi.RestoreReply, error) {
	if len(args.Text) > docext.MaxBytes {
		return docsapi.RestoreReply{}, errTooLarge
	}
	abs, src, err := load(args.Path, allow)
	if err != nil {
		return docsapi.RestoreReply{}, err
	}
	if sum := sumOf(src); sum != args.From {
		return docsapi.RestoreReply{Sum: sum}, nil
	}
	mode, err := writable(abs)
	if err != nil {
		return docsapi.RestoreReply{}, err
	}
	if err := ctx.Err(); err != nil {
		return docsapi.RestoreReply{}, err
	}
	if _, src, err = load(abs, func(path string) bool { return path == abs }); err != nil {
		return docsapi.RestoreReply{}, err
	}
	if sum := sumOf(src); sum != args.From {
		return docsapi.RestoreReply{Sum: sum}, nil
	}
	if err := files.Replace(abs, []byte(args.Text), mode); err != nil {
		return docsapi.RestoreReply{}, err
	}
	return docsapi.RestoreReply{Restored: true, Sum: sumOf([]byte(args.Text))}, nil
}

// writable asks the file and not its folder: a rename would also replace a file that nobody may write.
func writable(path string) (os.FileMode, error) {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return info.Mode().Perm(), nil
}

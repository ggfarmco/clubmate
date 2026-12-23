package main

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"slices"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/imaging"
)

var errImageUnnamed = errors.New("no agent message of this session names that image")

type imageArgs struct {
	Session string `json:"session"`
	Path    string `json:"path"`
	Side    int    `json:"side,omitempty"`
}

func resolveImage(target, root string) (string, bool) {
	path, anchor, ok := resolveTarget(target, root)
	if !ok || anchor != "" {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !imaging.Is(resolved) || !files.IsFile(resolved) {
		return "", false
	}
	return path, true
}

func (a *app) imageCommand(_ context.Context, cmd pluginsdk.CommandRun, args imageArgs) (any, error) {
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if !ownsShot(shotsPath(a.stateDir, args.Session), args.Path) && !s.namesImage(args.Path) {
		return nil, errImageUnnamed
	}
	if args.Side <= 0 {
		return imaging.Read(args.Path)
	}
	return a.thumbs.Image(args.Path, args.Side)
}

func attachedImage(path string) (attachment, error) {
	data, mime, err := imaging.Prepare(path)
	if err != nil {
		return attachment{}, err
	}
	return attachment{Kind: "image", Path: path, Source: path, Name: filepath.Base(path), MimeType: mime, Data: base64.StdEncoding.EncodeToString(data)}, nil
}

func (s *session) namesImage(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for _, en := range s.entries {
		if slices.ContainsFunc(en.Images, func(r sdui.ImageRef) bool { return r.Path == path }) {
			return true
		}
	}
	return false
}

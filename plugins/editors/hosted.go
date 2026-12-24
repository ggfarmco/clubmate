package main

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/editorroot"
)

const (
	nvimSection  = "editor-nvim"
	nvimMainSlot = nvimSection + ".main"
	connectWait  = 15 * time.Second
)

var errNoAnswer = errors.New("Neovim did not answer. Run Restart Neovim from ⌘K.")

type hosted struct {
	h     *pluginsdk.Host
	links *links.Service
}

type nvimAt struct {
	workspace string
	root      string
	link      links.Link
}

type nvimStarted struct {
	Root    string `json:"root"`
	Session string `json:"session"`
}

func (o hosted) On(ctx context.Context) (bool, error) {
	st, err := editorcall.CoreState(ctx, o.h)
	return st.Open != nil, err
}

func (o hosted) Open(ctx context.Context, in launch.Open) error {
	at, err := o.ready(ctx, in.Workspace, in.Path)
	if err != nil {
		return err
	}
	path := in.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(at.root, path)
	}
	file := links.File{Path: path, Line: in.Line, Col: in.Col}
	return o.ask(ctx, at, in.Focus && !in.Who.Agent, contract.EditorOpenFile, file)
}

func (o hosted) Locations(ctx context.Context, in launch.Locations) error {
	at, err := o.ready(ctx, in.Workspace, in.Items[0].Path)
	if err != nil {
		return err
	}
	return o.ask(ctx, at, !in.Who.Agent, contract.EditorLocations, links.List{Title: in.Title, Items: in.Items})
}

func (o hosted) ready(ctx context.Context, workspace, path string) (nvimAt, error) {
	p, err := o.h.GetWorkspace(ctx, workspace)
	if err != nil {
		return nvimAt{}, err
	}
	_, root := editorroot.Locate(ctx, p, path)
	started, err := o.start(ctx, workspace, root)
	if err != nil {
		return nvimAt{}, err
	}
	link, err := o.connected(ctx, started.Session, contract.EditorCanOpen)
	return nvimAt{workspace: workspace, root: started.Root, link: link}, err
}

func (o hosted) ask(ctx context.Context, at nvimAt, show bool, method string, params any) error {
	reveal := func() {}
	if show {
		reveal = func() {
			err := o.h.FocusRoot(ctx, at.workspace, nvimSection, nvimMainSlot, contract.OpenedForEdit, at.root)
			pluginsdk.LogError("editors", "show Neovim", err)
		}
	}
	err := links.Revealing(reveal, func() error { return o.links.Call(ctx, at.link, method, params, nil) })
	if errors.Is(err, links.ErrWorking) {
		return nil
	}
	return err
}

func (o hosted) start(ctx context.Context, workspace, root string) (nvimStarted, error) {
	var started nvimStarted
	err := o.h.RunCommand(ctx, cmdid.EditorNvimStart, workspace, map[string]string{"root": root}, &started)
	return started, err
}

func (o hosted) connected(ctx context.Context, session, capability string) (links.Link, error) {
	ctx, cancel := context.WithTimeout(ctx, connectWait)
	defer cancel()
	link, err := o.links.Await(ctx, session, capability)
	if err != nil {
		return links.Link{}, errNoAnswer
	}
	return link, nil
}

func (o hosted) shown(ctx context.Context, workspace string) string {
	var at editorroot.CodeRoot
	if err := o.h.RunCommand(ctx, cmdid.EditorCodeRoot, workspace, struct{}{}, &at); err != nil {
		return ""
	}
	return cmp.Or(at.Root, at.Folder)
}

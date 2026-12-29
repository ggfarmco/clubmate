package main

import (
	"context"
	"errors"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/editorroot"
)

const (
	nvimSection = "editor-nvim"
	nvimPane    = nvimSection + ".pane"
	paramRoot   = "root"
	connectWait = 15 * time.Second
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
	at, err := o.ready(ctx, in.Workspace, in.Root, in.Path)
	if err != nil {
		return err
	}
	file := links.File{Path: in.Path, Line: in.Line, Col: in.Col}
	return o.ask(ctx, at, in.Focus && !in.Who.Agent, contract.EditorOpenFile, file)
}

func (o hosted) Locations(ctx context.Context, in launch.Locations) error {
	at, err := o.ready(ctx, in.Workspace, "", in.Items[0].Path)
	if err != nil {
		return err
	}
	return o.ask(ctx, at, !in.Who.Agent, contract.EditorLocations, links.List{Title: in.Title, Items: in.Items})
}

func (o hosted) ready(ctx context.Context, workspace, root, path string) (nvimAt, error) {
	if root == "" {
		var err error
		if root, err = o.rootOf(ctx, workspace, path); err != nil {
			return nvimAt{}, err
		}
	}
	started, err := o.start(ctx, workspace, root)
	if err != nil {
		return nvimAt{}, err
	}
	link, err := o.connected(ctx, started.Session, contract.EditorCanOpen)
	return nvimAt{workspace: workspace, root: started.Root, link: link}, err
}

func (o hosted) rootOf(ctx context.Context, workspace, path string) (string, error) {
	p, err := o.h.GetWorkspace(ctx, workspace)
	if err != nil {
		return "", err
	}
	return editorroot.For(ctx, p, path)
}

func (o hosted) show(ctx context.Context, workspace, root string) error {
	return openPlace(ctx, o.h, workspace, nvimPane, sdui.Params{paramRoot: root})
}

func openPlace(ctx context.Context, h *pluginsdk.Host, workspace, route string, params sdui.Params) error {
	err := editorroot.OpenLocal(ctx, h, workspace, route, params)
	if errors.Is(err, pluginsdk.ErrNoApp) {
		pluginsdk.LogError("editors", "open "+route, err)
		return nil
	}
	return err
}

func (o hosted) ask(ctx context.Context, at nvimAt, show bool, method string, params any) error {
	reveal := func() {}
	if show {
		reveal = func() {
			pluginsdk.LogError("editors", "show Neovim", o.show(ctx, at.workspace, at.root))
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

func (o hosted) onScreen(ctx context.Context, workspace string) ([]string, error) {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if !ok || by.Device == "" {
		return nil, nil
	}
	screens, err := o.h.ClientScreens(ctx, by.Device)
	if err != nil {
		return nil, err
	}
	var roots []string
	for _, s := range screens {
		if s.Workspace == workspace && s.Route == nvimPane {
			roots = append(roots, s.Params[paramRoot])
		}
	}
	return roots, nil
}

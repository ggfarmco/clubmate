package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"

	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/wikiapi"
)

const (
	routeRecent    = "docs.recent"
	routeDoc       = "docs.doc"
	actionOpenDoc  = "openDoc"
	actionOpenFile = "openFile"
	maxRecent      = 500
)

type openDoc struct {
	ws    contract.Workspace
	path  string
	board string
	allow func(string) bool
	refs  *factoryapi.Refs
}

func (d *docs) addScreens(h *pluginsdk.Host) {
	h.Route(routeRecent, d.recentScreen)
	h.Route(routeDoc, d.docScreen)
	h.OnClose(routeRecent, d.closed)
	h.OnClose(routeDoc, d.closed)
	h.Blob(routeDoc, d.docImage)
	h.On(routeDoc, actionOpenDoc, d.followLink)
	h.On(routeDoc, actionOpenFile, d.openFile)
}

func (d *docs) named(ctx context.Context, workspaceID string, p sdui.Params) (openDoc, error) {
	if p["path"] == "" {
		return openDoc{}, pluginsdk.ErrGone
	}
	ws, err := d.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return openDoc{}, err
	}
	o := openDoc{ws: ws, path: p["path"]}
	if p["grant"] != "" {
		if err := d.waitGrantKey(ctx); err != nil {
			return openDoc{}, err
		}
		board, root, ok := d.granted(workspaceID, o.path, p["grant"])
		if !ok {
			return openDoc{}, errNotInWorkspace
		}
		o.board, o.allow = board, within(root)
		return o, nil
	}
	sessions := lazySessions(ctx, d.h, ws.ID)
	o.path, o.allow = d.absolute(ws, sessions, "", o.path), d.scope(ctx, ws, sessions)
	return o, nil
}

func (d *docs) recentScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := d.shows(ctx, r, "", nil); err != nil {
		return sdui.Screen{}, err
	}
	res, err := d.collect(ctx, d.h, r.WorkspaceID, listArgs{}, maxRecent)
	if err != nil {
		return sdui.Screen{}, err
	}
	return sdui.Screen{Tree: recentView(res.Docs), Meta: sdui.ScreenMeta{Title: "Docs"}}, nil
}

func (d *docs) docScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	o, err := d.named(ctx, r.WorkspaceID, r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	abs, src, err := load(o.path, o.allow)
	if err != nil && !errors.Is(err, errNotFound) {
		return sdui.Screen{}, err
	}
	if err := d.shows(ctx, r, abs, src); err != nil {
		return sdui.Screen{}, err
	}
	v := docView{path: abs, anchor: r.Params["anchor"], from: o.board, gone: err != nil}
	meta := sdui.ScreenMeta{Title: filepath.Base(abs)}
	if !v.gone {
		if o.board == "" {
			o.refs = d.cards.Draw(o.ws.ID, func() { d.redraw(context.Background(), o.ws.ID, routeDoc) })
		}
		doc, kind := render(src, abs, o.allow, o.refs, blobRef, d.linkGrants(&v, o.ws.ID))
		v.html, v.kind, meta.Title = doc.HTML, kind, doc.Title
	}
	return sdui.Screen{Tree: v.tree(), Meta: meta}, nil
}

// Only links accepted by the renderer get a destination grant. A source
// grant cannot authorize a different file when a saved page reconnects.
func (d *docs) linkGrants(v *docView, workspace string) func(string) {
	if v.from == "" {
		return nil
	}
	v.grants = make(map[string]string)
	return func(path string) {
		v.grants[path] = d.grant(workspace, path, v.from)
	}
}

func blobRef(_ string, data []byte) string {
	return docrender.BlobRef(data)
}

func (d *docs) docImage(ctx context.Context, r pluginsdk.ScreenRequest, ref string) (pluginsdk.Blob, error) {
	o, err := d.named(ctx, r.WorkspaceID, r.Params)
	if err != nil {
		return pluginsdk.Blob{}, err
	}
	abs, src, err := load(o.path, o.allow)
	if err != nil {
		return pluginsdk.Blob{}, err
	}
	image, ok := docrender.FindBlob(src, abs, ref, o.allow)
	if !ok {
		return pluginsdk.Blob{}, pluginsdk.ErrGone
	}
	return pluginsdk.Blob{Path: image}, nil
}

func (d *docs) followLink(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	target, err := eventPath(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	if card, ok := docrender.CardID(target); ok {
		return sdui.Result{}, cardcall.Open(ctx, d.h, ev, card)
	}
	o, err := d.named(ctx, ev.WorkspaceID, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	link, anchor := splitAnchor(target)
	if o.board == "" {
		link = d.landed(o.ws, lazySessions(ctx, d.h, o.ws.ID), link)
	}
	abs, _, err := load(link, o.allow)
	if err != nil && !errors.Is(err, errNotFound) {
		return sdui.Result{}, err
	}
	if o.board == "" && err == nil {
		if !ev.IsOwnerHere() {
			page, _, err := wikiapi.Locate(ctx, d.h, o.ws.ID, wikiapi.Where{Path: abs})
			logError("find the wiki page of "+abs, err)
			if page.Page != "" {
				return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: wikiapi.RoutePage, Params: sdui.Params{"page": page.Page}}}}, nil
			}
		} else {
			d.shown(ctx, d.h, o.ws.ID, abs)
		}
	}
	to := &sdui.NavTarget{Route: routeDoc, Params: d.place(o.ws.ID, abs, anchor, o.board)}
	if shown, _, err := load(o.path, o.allow); err == nil && shown == abs {
		return sdui.Result{Nav: &sdui.Nav{Replace: to}}, nil
	}
	return sdui.Result{Nav: &sdui.Nav{Push: to}}, nil
}

func (d *docs) place(workspaceID, abs, anchor, board string) sdui.Params {
	p := sdui.Params{"path": abs}
	if anchor != "" {
		p["anchor"] = anchor
	}
	if board != "" {
		p["grant"] = d.grant(workspaceID, abs, board)
	}
	return p
}

func (d *docs) openFile(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !ev.IsOwner() {
		return sdui.Result{}, errNotForAgents
	}
	target, err := eventPath(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	o, err := d.named(ctx, ev.WorkspaceID, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	if o.board != "" || !o.allow(target) {
		return sdui.Result{}, errNotInWorkspace
	}
	if d.keptCopy(o.ws.ID, target) {
		return sdui.Result{}, errKeptCopy
	}
	reply, err := editorcall.Open(ctx, d.h, ev, editorapi.OpenArgs{Path: target})
	return sdui.Result{Value: reply}, err
}

func eventPath(ev pluginsdk.UIEvent) (string, error) {
	var path string
	if err := json.Unmarshal(ev.Value, &path); err != nil {
		return "", fmt.Errorf("%s value: %w", ev.Action, err)
	}
	return path, nil
}

func folderOf(rel string) string {
	if dir := path.Dir(rel); dir != "." {
		return dir
	}
	return ""
}

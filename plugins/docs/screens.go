package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"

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
	allow func(string) bool
	refs  *factoryapi.Refs
}

func (d *docs) addScreens(h *pluginsdk.Host) {
	h.Route(routeRecent, d.recentScreen)
	h.Route(routeDoc, d.docScreen)
	h.Route(routeAsked, d.askedScreen)
	h.OnClose(routeRecent, d.closed)
	h.OnClose(routeDoc, d.closed)
	h.OnClose(routeAsked, d.closed)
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
	sessions := lazySessions(ctx, d.h, ws.ID)
	return openDoc{ws: ws, path: d.absolute(ws, sessions, "", p["path"]), allow: d.scope(ctx, ws, sessions)}, nil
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
	v := docView{path: abs, name: d.fileName(r.WorkspaceID, abs), guest: pluginsdk.AskedBy(ctx) != "", anchor: r.Params["anchor"], gone: err != nil}
	v.asks = d.people.HasOthers(r.WorkspaceID, r.Person)
	meta := sdui.ScreenMeta{Title: v.name}
	if !v.gone {
		o.refs = d.cards.Draw(ctx, o.ws.ID, func(ctx context.Context) { d.redraw(ctx, o.ws.ID, routeDoc) })
		doc, kind := render(src, abs, o.allow, o.refs, blobRef)
		v.html, v.kind, meta.Title = doc.HTML, kind, titleOf(doc, abs, v.name)
		v.review = d.reviewOf(ctx, o.ws, abs, src)
	}
	return sdui.Screen{Tree: v.tree(), Meta: meta}, nil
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
	abs, _, err := load(d.landed(o.ws, lazySessions(ctx, d.h, o.ws.ID), link), o.allow)
	if err != nil && !errors.Is(err, errNotFound) {
		return sdui.Result{}, err
	}
	if err == nil {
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
	to := &sdui.NavTarget{Route: routeDoc, Params: place(abs, anchor)}
	if shown, _, err := load(o.path, o.allow); err == nil && shown == abs {
		return sdui.Result{Nav: &sdui.Nav{Replace: to}}, nil
	}
	return sdui.Result{Nav: &sdui.Nav{Push: to}}, nil
}

func place(abs, anchor string) sdui.Params {
	p := sdui.Params{"path": abs}
	if anchor != "" {
		p["anchor"] = anchor
	}
	return p
}

func (d *docs) openFile(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !pluginsdk.IsPerson(ctx) {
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
	if !o.allow(target) {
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

// folderOf is the folder of a document as the lists show it. Only an upload stands outside the folders of the workspace, and its
// absolute path is of the owner's computer.
func folderOf(rel string) string {
	if path.IsAbs(rel) {
		return "Uploads"
	}
	if dir := path.Dir(rel); dir != "." {
		return dir
	}
	return ""
}

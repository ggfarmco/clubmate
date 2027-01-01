package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/wikiroot"
)

const (
	routeList    = "wiki.list"
	routePage    = "wiki.page"
	routeHistory = "wiki.history"
	routeCards   = "wiki.cards"
	routeOffline = "wiki.offline"
)

var (
	pageRoutes = []string{routePage, routeHistory, routeCards}
	allRoutes  = append([]string{routeList, routeOffline}, pageRoutes...)
)

type library struct {
	ws       contract.Workspace
	projects []wikiroot.Project
	stores   map[string]*Store
	listed   []projectView
	rows     []recentRow
}

func (w *wiki) addScreens(h *pluginsdk.Host) {
	h.Route(routeList, w.listScreen)
	h.Route(routePage, w.pageScreen)
	h.Route(routeHistory, w.historyScreen)
	h.Route(routeCards, w.cardsScreen)
	h.Route(routeOffline, w.offlineScreen)
	h.Blob(routePage, w.pageImage)
	for _, route := range []string{routeList, routePage} {
		h.On(route, actionNew, w.newPage)
	}
	h.On(routePage, actionOpened, w.opened)
	h.On(routePage, actionOpenDoc, w.openLink)
	h.On(routePage, actionOpenFile, w.openFile)
	for _, route := range append([]string{routeList}, pageRoutes...) {
		for action, act := range map[string]pageAction{actionCopy: copyPath, actionReveal: showInFinder, actionDelete: w.deletePage} {
			h.On(route, action, w.onPage(act))
		}
	}
	for _, route := range pageRoutes {
		h.On(route, actionEdit, w.onPage(w.editPage))
	}
	h.On(routeHistory, actionRestore, w.onPage(w.restorePage))
	h.On(routeCards, actionOpenCard, w.pressCard)
	h.On(routeCards, actionDetach, w.pressCard)
}

func (w *wiki) library(ctx context.Context, workspaceID string) (library, error) {
	w.mu.Lock()
	if _, known := w.spaces[workspaceID]; !known {
		w.spaces[workspaceID] = false
	}
	w.mu.Unlock()
	ws, err := w.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return library{}, err
	}
	l := library{ws: ws, projects: w.projects(ctx, ws), stores: map[string]*Store{}}
	for _, p := range l.projects {
		s := Open(p, w.now)
		l.stores[p.Name] = s
		pages, err := s.List(ctx, true)
		if err != nil {
			logError("list "+p.Dir, err)
			continue
		}
		l.listed = append(l.listed, projectView{Name: p.Name, Pages: pages})
		for _, pg := range pages {
			l.rows = append(l.rows, recentRow{Project: p.Name, Page: pg})
		}
	}
	slices.SortStableFunc(l.rows, func(a, b recentRow) int {
		return cmp.Or(b.Page.Updated.Compare(a.Page.Updated), cmp.Compare(a.id(), b.id()))
	})
	return l, nil
}

func (l library) page(id string) (recentRow, *Store, bool) {
	i := slices.IndexFunc(l.rows, func(r recentRow) bool { return r.id() == id })
	if i < 0 {
		return recentRow{}, nil, false
	}
	return l.rows[i], l.stores[l.rows[i].Project], true
}

func (l library) empty() string {
	switch {
	case len(l.ws.Folders) == 0:
		return noFoldersText
	case l.ws.Home:
		return homeEmptyText
	}
	return emptyText
}

func (w *wiki) listScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	l, err := w.library(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	meta := sdui.ScreenMeta{Title: "Wiki"}
	if len(l.ws.Folders) == 0 {
		return sdui.Screen{Tree: sdui.Empty(noFoldersText), Meta: meta}, nil
	}
	d := sidebarData{Projects: l.listed, Query: strings.TrimSpace(r.Params["search"]), Now: w.now(), Reader: readerOf(ctx)}
	if pluginsdk.AskedBy(ctx) == "" {
		// The marks of opened pages are the owner's.
		d.New = newToYou(l.rows, w.readState(ctx, r.WorkspaceID))
	}
	for i := range d.New {
		d.New[i].Page.By = w.shown(ctx, r.WorkspaceID, d.New[i].Page.By)
	}
	if d.Query != "" {
		for _, p := range l.listed {
			for _, h := range l.stores[p.Name].searchIn(p.Pages, d.Query, true, searchLimit) {
				d.Hits = append(d.Hits, hitRow{Project: p.Name, Hit: h})
			}
		}
	}
	if first, ok := newest(l.rows); ok {
		meta.DefaultParam = first.id()
	}
	return sdui.Screen{Tree: sidebarView(d), Meta: meta}, nil
}

func (w *wiki) pageScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	l, err := w.library(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	if len(l.rows) == 0 && r.Params["page"] == "" {
		return sdui.Screen{Tree: noPagesView(l.empty(), len(l.ws.Folders) > 0 && !readerOf(ctx).reads)}, nil
	}
	d, s, err := w.pageData(ctx, l, r.Params["page"])
	if err != nil {
		return sdui.Screen{}, err
	}
	w.pageBody(ctx, l, s, &d, strings.TrimSpace(r.Params["find"]))
	return sdui.Screen{
		Tree: pageView(d), Meta: sdui.ScreenMeta{Title: d.Page.Title},
		State: map[string]sdui.StateDef{byState: {Type: "string", Default: updatedLine(d.Page, d.Now)}, projectState: {Type: "string", Default: d.Project}},
	}, nil
}

func (w *wiki) historyScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	l, err := w.library(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	d, s, err := w.pageData(ctx, l, r.Params["page"])
	if err != nil {
		return sdui.Screen{}, err
	}
	h, err := w.historyData(ctx, r.WorkspaceID, s, d.Page.Path, r.Params["change"])
	if err != nil {
		return sdui.Screen{}, err
	}
	return sdui.Screen{Tree: historyView(d, h), Meta: sdui.ScreenMeta{Title: d.Page.Title + " / History"}}, nil
}

func (w *wiki) cardsScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	l, err := w.library(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	d, _, err := w.pageData(ctx, l, r.Params["page"])
	if err != nil {
		return sdui.Screen{}, err
	}
	return sdui.Screen{Tree: cardsView(d), Meta: sdui.ScreenMeta{Title: d.Page.Title + " / Cards"}}, nil
}

func (w *wiki) offlineScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	l, err := w.library(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	items := []sdui.Item{{ID: routeList, Label: "Wiki"}}
	all := ""
	for _, row := range l.rows {
		mark := strconv.Itoa(rev(fmt.Appendf(nil, "%s\n%s\n%s\n%t", row.Page.Title, row.Page.By, row.Page.Updated.Format(time.RFC3339Nano), row.Page.Stale)))
		all += row.id() + mark
		if !row.Page.Shadow {
			items = append(items, sdui.Item{ID: routePage + "?" + sdui.ParamsKey(sdui.Params{"page": row.id()}), Label: row.Page.Title, Detail: mark})
		}
	}
	items[0].Detail = strconv.Itoa(rev([]byte(all)))
	return sdui.Screen{Tree: sdui.List("offline", items, "")}, nil
}

func (w *wiki) pageImage(ctx context.Context, r pluginsdk.ScreenRequest, ref string) (pluginsdk.Blob, error) {
	ws, err := w.h.GetWorkspace(ctx, r.WorkspaceID)
	if err != nil {
		return pluginsdk.Blob{}, err
	}
	projects := w.projects(ctx, ws)
	s, page, err := w.storeOf(projects, r.Params["page"])
	if err != nil {
		return pluginsdk.Blob{}, err
	}
	src, err := s.readFile(page)
	if err != nil {
		return pluginsdk.Blob{}, pluginsdk.ErrGone
	}
	path, ok := docrender.FindBlob(src, s.path(page), ref, scope(ctx, ws, projects))
	if !ok {
		return pluginsdk.Blob{}, pluginsdk.ErrGone
	}
	return pluginsdk.Blob{Path: path}, nil
}

func (w *wiki) redraw(ctx context.Context, workspaceID string, routes ...string) {
	for _, route := range routes {
		logError("draw "+route, w.h.Invalidate(ctx, workspaceID, route, nil))
	}
}

func (w *wiki) redrawAll(ctx context.Context, routes ...string) {
	w.mu.Lock()
	ids := slices.Sorted(maps.Keys(w.spaces))
	w.mu.Unlock()
	for _, id := range ids {
		w.redraw(ctx, id, routes...)
	}
}

type pageAction func(ctx context.Context, ev pluginsdk.UIEvent, s *Store, page string) (sdui.Result, error)

func (w *wiki) onPage(act pageAction) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !pluginsdk.IsPerson(ctx) {
			return sdui.Result{}, errNotForAgents
		}
		id, err := pageNamed(ev)
		if err != nil {
			return sdui.Result{}, err
		}
		ws, err := w.h.GetWorkspace(ctx, ev.WorkspaceID)
		if err != nil {
			return sdui.Result{}, err
		}
		var res sdui.Result
		s, page, err := w.storeOf(w.projects(ctx, ws), id)
		if err == nil {
			res, err = act(ctx, ev, s, page)
		}
		if errors.Is(err, errNotFound) {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		return res, err
	}
}

func pageNamed(ev pluginsdk.UIEvent) (string, error) {
	id := ev.Params["page"]
	var named struct {
		Page string `json:"page"`
	}
	if json.Unmarshal(ev.Value, &named) == nil && named.Page != "" {
		id = named.Page
	} else if ev.Route == routeList {
		if err := json.Unmarshal(ev.Value, &id); err != nil {
			return "", fmt.Errorf("%s value: %w", ev.Action, err)
		}
	}
	if id = strings.TrimPrefix(id, newPrefix); id == "" {
		return "", errNoPage
	}
	return id, nil
}

func (w *wiki) opened(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !pluginsdk.IsPerson(ctx) {
		return sdui.Result{}, errNotForAgents
	}
	if !ev.IsOwner() {
		// The marks of opened pages are the owner's.
		return sdui.Result{}, nil
	}
	id, err := pageNamed(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	var seen struct {
		At time.Time `json:"at"`
	}
	if err := json.Unmarshal(ev.Value, &seen); err != nil || seen.At.IsZero() {
		return sdui.Result{}, errNoTime
	}
	l, err := w.library(ctx, ev.WorkspaceID)
	if err != nil {
		return sdui.Result{}, err
	}
	row, _, ok := l.page(id)
	if !ok {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	if seen.At.Before(row.Page.Updated) {
		row.Page.Updated = seen.At
	}
	if err := w.markOpened(ctx, ev.WorkspaceID, row, l.rows); err != nil {
		return sdui.Result{}, err
	}
	w.redraw(ctx, ev.WorkspaceID, routeList)
	return sdui.Result{}, nil
}

func push(route string, params sdui.Params) sdui.Result {
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: params}}}
}

func (w *wiki) openFile(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !pluginsdk.IsPerson(ctx) {
		return sdui.Result{}, errNotForAgents
	}
	_, abs, _, err := w.linkTarget(ctx, ev)
	if err != nil {
		return sdui.Result{}, err
	}
	return w.openEditor(ctx, ev, editorapi.OpenArgs{Path: abs})
}

func (w *wiki) openEditor(ctx context.Context, ev pluginsdk.UIEvent, file editorapi.OpenArgs) (sdui.Result, error) {
	reply, err := editorcall.Open(ctx, w.h, ev, file)
	return sdui.Result{Value: reply}, err
}

func (w *wiki) openLink(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	var target string
	if err := json.Unmarshal(ev.Value, &target); err != nil {
		return sdui.Result{}, fmt.Errorf("%s value: %w", ev.Action, err)
	}
	if card, ok := docrender.CardID(target); ok {
		return sdui.Result{}, cardcall.Open(ctx, w.h, ev, card)
	}
	if task, ok := docrender.TaskID(target); ok {
		return push("backlog.task", sdui.Params{"id": strconv.Itoa(task)}), nil
	}
	projects, abs, anchor, err := w.linkTarget(ctx, ev)
	if err != nil {
		return sdui.Result{}, err
	}
	p, page, ok := locate(projects, abs)
	if !ok {
		params := sdui.Params{"path": abs}
		if anchor != "" {
			params["anchor"] = anchor
		}
		return push("docs.doc", params), nil
	}
	route := routePage
	switch anchor {
	case historyAnchor:
		route = routeHistory
	case cardsAnchor:
		route = routeCards
	}
	return push(route, sdui.Params{"page": pageID(p.Name, page)}), nil
}

func (w *wiki) linkTarget(ctx context.Context, ev pluginsdk.UIEvent) (projects []wikiroot.Project, abs, anchor string, err error) {
	var target string
	if err := json.Unmarshal(ev.Value, &target); err != nil {
		return nil, "", "", fmt.Errorf("%s value: %w", ev.Action, err)
	}
	path, anchor, _ := strings.Cut(target, "#")
	ws, err := w.h.GetWorkspace(ctx, ev.WorkspaceID)
	if err != nil {
		return nil, "", "", err
	}
	projects = w.projects(ctx, ws)
	abs, ok := inScope(path, scope(ctx, ws, projects))
	if !ok {
		return nil, "", "", errNotInWorkspace
	}
	return projects, abs, anchor, nil
}

func (w *wiki) pressCard(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	page := ev.Params["page"]
	if page == "" {
		return sdui.Result{}, errNoPage
	}
	var pressed struct {
		Card json.RawMessage `json:"card"`
	}
	if json.Unmarshal(ev.Value, &pressed) == nil && len(pressed.Card) > 0 {
		ev.Value = pressed.Card
	}
	return sdui.Result{}, cardcall.Press(ctx, w.h, ev, factoryapi.PlaceWiki, page)
}

func (w *wiki) reveal(ctx context.Context, workspaceID, id string) error {
	ws, err := w.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	s, page, err := w.storeOf(w.projects(ctx, ws), id)
	if err != nil {
		return err
	}
	if _, _, err := s.Read(ctx, page); err != nil && !errors.Is(err, errTooLarge) {
		w.missing(ctx, workspaceID, id)
		return errNotFound
	}
	return w.h.ShowPlace(ctx, workspaceID, routePage, sdui.Params{"page": id})
}

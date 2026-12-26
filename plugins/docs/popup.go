package main

import (
	"context"
	"errors"
	"hash/crc32"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	popupSlot = "docs.popup"
	debounce  = 200 * time.Millisecond
	maxReads  = 16
)

type clock interface {
	AfterFunc(d time.Duration, f func()) func() bool
}

type realClock struct{}

type docState struct {
	rev   int
	shown int
	sum   uint32
	known bool
	src   uint32
}

type entry struct {
	path   string
	anchor string
}

type space struct {
	mu      sync.Mutex
	stack   []entry
	root    string
	from    string
	reads   []string
	docs    map[string]*docState
	watch   string
	pending map[string]bool
	stop    func() bool
}

func (d *docs) uiEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	if ev.Slot != popupSlot {
		return nil, nil
	}
	switch ev.Action {
	case "openDoc":
		return nil, d.openDoc(ctx, h, ev)
	case "openFile":
		if ev.Agent || ev.Caller != "" {
			return nil, errNotForAgents
		}
		return d.openFile(ctx, h, ev)
	case "back":
		return nil, d.back(ctx, h, ev.WorkspaceID)
	case "close":
		return nil, d.close(ctx, h, ev.WorkspaceID)
	}
	return nil, nil
}

func (d *docs) fsChanged(_ context.Context, _ *pluginsdk.Host, ev pluginsdk.FSChange) {
	s := d.lookup(ev.WorkspaceID)
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.Watch != s.watch {
		return
	}
	for path := range s.docs {
		if ev.Overflow || slices.ContainsFunc(ev.Paths, func(p string) bool { return gitrepo.Within(path, p) }) {
			s.pending[path] = true
		}
	}
	if len(s.pending) > 0 && s.stop == nil {
		s.stop = d.clock.AfterFunc(debounce, func() { d.flush(ev.WorkspaceID) })
	}
}

func (d *docs) openDoc(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	path, err := eventPath(ev)
	if err != nil {
		return err
	}
	if card, ok := docrender.CardID(path); ok {
		return d.openCard(ctx, h, ev, card)
	}
	path, anchor := splitAnchor(path)
	ws, err := h.GetWorkspace(ctx, ev.WorkspaceID)
	if err != nil {
		return err
	}
	sessions := lazySessions(ctx, h, ws.ID)
	s := d.space(ev.WorkspaceID)
	root := s.rootNow()
	if root == "" {
		path = d.landed(ws, sessions, path)
	}
	allow := d.scopeIn(ctx, ws, sessions, root)
	abs, src, err := load(path, allow)
	if err != nil && !errors.Is(err, errNotFound) {
		return err
	}
	pushed, perr := d.push(ctx, h, ev.WorkspaceID, root, entry{path: abs, anchor: anchor}, src, err, allow)
	if perr != nil {
		return perr
	}
	if pushed && root == "" && err == nil && !ev.Agent && ev.Caller == "" && ev.Device == "" {
		d.shown(ctx, h, ev.WorkspaceID, abs)
	}
	return nil
}

func (d *docs) push(ctx context.Context, h *pluginsdk.Host, workspaceID, root string, to entry, src []byte, missing error, allow func(string) bool) (bool, error) {
	s := d.space(workspaceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root != root {
		return false, nil
	}
	if len(s.stack) == 0 || s.top() != to.path {
		s.stack = append(s.stack, entry{path: to.path})
	}
	s.stack[len(s.stack)-1].anchor = to.anchor
	s.track(to.path)
	if err := d.ensureWatch(ctx, h, workspaceID, s); err != nil {
		return false, err
	}
	return true, show(ctx, h, workspaceID, s.viewOf(src, missing, allow, d.cardsFor(h, workspaceID, root)))
}

func (d *docs) openFile(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	path, err := eventPath(ev)
	if err != nil {
		return nil, err
	}
	ws, err := h.GetWorkspace(ctx, ev.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if d.space(ws.ID).rootNow() != "" || !d.scope(ctx, ws, lazySessions(ctx, h, ws.ID))(path) {
		return nil, errNotInWorkspace
	}
	if d.keptCopy(ws.ID, path) {
		return nil, errKeptCopy
	}
	return editorcall.Open(ctx, h, ev, editorapi.OpenArgs{Path: path})
}

func (d *docs) back(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	ws, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	sessions := lazySessions(ctx, h, ws.ID)
	s := d.space(workspaceID)
	allow := d.scopeIn(ctx, ws, sessions, s.rootNow())
	s.mu.Lock()
	if len(s.stack) < 2 {
		s.mu.Unlock()
		return nil
	}
	s.stack = s.stack[:len(s.stack)-1]
	s.prune()
	s.mu.Unlock()
	return d.refresh(ctx, h, ws, sessions, s, allow)
}

func (d *docs) refresh(ctx context.Context, h *pluginsdk.Host, ws contract.Workspace, sessions sessionsFn, s *space, allow func(string) bool) error {
	s.mu.Lock()
	if len(s.stack) == 0 {
		s.mu.Unlock()
		return nil
	}
	top, path := s.top(), s.top()
	shared := s.root != ""
	s.mu.Unlock()
	if !shared {
		path = d.landed(ws, sessions, top)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.stack) == 0 {
		return nil
	}
	if s.top() != top {
		return nil
	}
	if path != top {
		s.stack[len(s.stack)-1].path = path
		s.prune()
	}
	return s.present(ctx, h, ws.ID, allow, d.cardsFor(h, ws.ID, s.root))
}

func (d *docs) close(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	s := d.space(workspaceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stack, s.root, s.from = nil, "", ""
	s.prune()
	if _, err := h.Render(ctx, workspaceID, popupSlot, sdui.Empty("")); err != nil {
		return err
	}
	if len(s.docs) > 0 {
		return nil
	}
	return d.unwatch(ctx, h, s)
}

func (d *docs) flush(workspaceID string) {
	ctx := context.Background()
	s := d.lookup(workspaceID)
	if s == nil {
		return
	}
	s.mu.Lock()
	s.stop = nil
	paths := slices.Sorted(maps.Keys(s.pending))
	clear(s.pending)
	s.mu.Unlock()
	now := make(map[string]docState, len(paths))
	for _, path := range paths {
		now[path] = onDisk(path)
	}
	s.mu.Lock()
	var bumped []bump
	for _, path := range paths {
		if st, ok := s.docs[path]; ok && st.changed(now[path]) {
			st.rev++
			bumped = append(bumped, bump{path: path, rev: st.rev, shown: len(s.stack) > 0 && s.top() == path})
		}
	}
	s.mu.Unlock()
	if len(bumped) == 0 {
		return
	}
	ws, err := d.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		logError("flush "+workspaceID, err)
		return
	}
	sessions := lazySessions(ctx, d.h, workspaceID)
	var allow func(string) bool
	for _, b := range bumped {
		if b.shown {
			if allow == nil {
				allow = d.scopeIn(ctx, ws, sessions, s.rootNow())
			}
			logError("render "+b.path, d.refresh(ctx, d.h, ws, sessions, s, allow))
		}
		_, err := d.h.Publish(ctx, changedTopic, changedEvent{Workspace: workspaceID, Path: b.path, Rev: b.rev})
		logError("publish "+changedTopic, err)
	}
}

type bump struct {
	path  string
	rev   int
	shown bool
}

func (d *docs) ensureWatch(ctx context.Context, h *pluginsdk.Host, workspaceID string, s *space) error {
	if s.watch != "" {
		return nil
	}
	watch, err := h.WatchFS(ctx, workspaceID)
	if err != nil {
		return err
	}
	s.watch = watch
	return nil
}

func (d *docs) unwatch(ctx context.Context, h *pluginsdk.Host, s *space) error {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	clear(s.pending)
	if s.watch == "" {
		return nil
	}
	watch := s.watch
	s.watch = ""
	return h.UnwatchFS(ctx, watch)
}

func (s *space) track(path string) *docState {
	st, ok := s.docs[path]
	if !ok {
		st = &docState{rev: 1}
		s.docs[path] = st
	}
	return st
}

func onDisk(path string) docState {
	var st docState
	if _, src, err := load(path, func(string) bool { return true }); err == nil {
		st.seen(src)
	}
	return st
}

func (st *docState) seen(src []byte) {
	if !st.known {
		st.known, st.src = true, crc32.ChecksumIEEE(src)
	}
}

func (st *docState) changed(now docState) bool {
	same := st.known && now.known && st.src == now.src
	st.known, st.src = now.known, now.src
	return !same
}

func (s *space) read(path string) {
	s.reads = append(slices.DeleteFunc(s.reads, func(p string) bool { return p == path }), path)
	if len(s.reads) > maxReads {
		s.reads = s.reads[len(s.reads)-maxReads:]
	}
}

func (s *space) prune() {
	for path := range s.docs {
		if !slices.ContainsFunc(s.stack, func(e entry) bool { return e.path == path }) && !slices.Contains(s.reads, path) {
			delete(s.docs, path)
			delete(s.pending, path)
		}
	}
}

func (s *space) present(ctx context.Context, h *pluginsdk.Host, workspaceID string, allow func(string) bool, refs *factoryapi.Refs) error {
	_, src, err := load(s.top(), allow)
	if err != nil && !errors.Is(err, errNotFound) {
		return err
	}
	return show(ctx, h, workspaceID, s.viewOf(src, err, allow, refs))
}

func (s *space) viewOf(src []byte, loadErr error, allow func(string) bool, refs *factoryapi.Refs) popupState {
	top := s.stack[len(s.stack)-1]
	path := top.path
	st := s.track(path)
	v := popupState{path: path, anchor: top.anchor, back: len(s.stack) > 1, gone: loadErr != nil, from: s.from}
	if !v.gone {
		st.seen(src)
		doc, kind := render(src, path, allow, refs)
		v.html = doc.HTML
		st.drawn(v.html)
		if kind == sdui.DocumentArtifact {
			v.kind = kind
		}
	}
	v.title, v.rev = filepath.Base(path), st.rev
	return v
}

func (s *space) rootNow() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.root
}

func (s *space) top() string {
	return s.stack[len(s.stack)-1].path
}

func splitAnchor(path string) (string, string) {
	if i := strings.LastIndexByte(path, '#'); i >= 0 && viewable(path[:i]) {
		return path[:i], path[i+1:]
	}
	return path, ""
}

func show(ctx context.Context, h *pluginsdk.Host, workspaceID string, v popupState) error {
	_, err := h.Render(ctx, workspaceID, popupSlot, popupView(v))
	return err
}

func (realClock) AfterFunc(d time.Duration, f func()) func() bool {
	return time.AfterFunc(d, f).Stop
}

func withAnchor(path, anchor string) string {
	if anchor == "" {
		return path
	}
	return path + "#" + anchor
}

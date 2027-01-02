package main

import (
	"context"
	"hash/crc32"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	debounce = 200 * time.Millisecond
	maxReads = 16
)

type space struct {
	mu      sync.Mutex
	reads   []string
	screens map[string]string
	revs    map[string]int
	sums    map[string]uint32
	watch   string
	pending map[string]bool
	files   bool
	stop    func() bool
}

func (d *docs) space(workspaceID string) *space {
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.spaces[workspaceID]
	if !ok {
		s = &space{screens: map[string]string{}, revs: map[string]int{}, sums: map[string]uint32{}, pending: map[string]bool{}}
		d.spaces[workspaceID] = s
	}
	return s
}

func (d *docs) lookup(workspaceID string) *space {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.spaces[workspaceID]
}

func screenKey(r pluginsdk.ScreenRequest) string {
	return r.Person + "/" + r.Route + "?" + sdui.ParamsKey(r.Params)
}

func (d *docs) shows(ctx context.Context, r pluginsdk.ScreenRequest, path string, src []byte) error {
	s := d.space(r.WorkspaceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.screens[screenKey(r)] = path
	s.saw(path, src)
	return d.keep(ctx, r.WorkspaceID, s)
}

func (d *docs) closed(ctx context.Context, r pluginsdk.ScreenRequest) {
	s := d.lookup(r.WorkspaceID)
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.screens, screenKey(r))
	err := d.keep(ctx, r.WorkspaceID, s)
	s.mu.Unlock()
	logError("watch "+r.WorkspaceID, err)
	logError("draw "+r.Route, d.h.Invalidate(ctx, r.WorkspaceID, r.Route, r.Params))
}

func (d *docs) reads(ctx context.Context, workspaceID, path string, src []byte) (int, error) {
	s := d.space(workspaceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads = append(slices.DeleteFunc(s.reads, func(p string) bool { return p == path }), path)
	if len(s.reads) > maxReads {
		s.reads = s.reads[len(s.reads)-maxReads:]
	}
	s.saw(path, src)
	return s.revs[path] + 1, d.keep(ctx, workspaceID, s)
}

func (s *space) tracks(path string) bool {
	return slices.Contains(s.reads, path) || slices.Contains(slices.Collect(maps.Values(s.screens)), path)
}

func (s *space) saw(path string, src []byte) {
	if _, known := s.sums[path]; !known && src != nil {
		s.sums[path] = crc32.ChecksumIEEE(src)
	}
}

func (s *space) differs(path string, src []byte) bool {
	was, known := s.sums[path]
	delete(s.sums, path)
	s.saw(path, src)
	return !known || src == nil || was != s.sums[path]
}

// raise gives a path with another text its next number. The first text has number 1.
func (s *space) raise(path string) int {
	s.revs[path]++
	return s.revs[path] + 1
}

func (d *docs) keep(ctx context.Context, workspaceID string, s *space) error {
	maps.DeleteFunc(s.revs, func(path string, _ int) bool { return !s.tracks(path) })
	maps.DeleteFunc(s.sums, func(path string, _ uint32) bool { return !s.tracks(path) })
	if len(s.reads)+len(s.screens) == 0 {
		return d.unwatch(ctx, s)
	}
	if s.watch != "" {
		return nil
	}
	watch, err := d.h.WatchFS(ctx, workspaceID)
	s.watch = watch
	return err
}

func (d *docs) unwatch(ctx context.Context, s *space) error {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	clear(s.pending)
	s.files = false
	if s.watch == "" {
		return nil
	}
	watch := s.watch
	s.watch = ""
	return d.h.UnwatchFS(ctx, watch)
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
	for _, path := range slices.Concat(s.reads, slices.Collect(maps.Values(s.screens))) {
		if path != "" && (ev.Overflow || slices.ContainsFunc(ev.Paths, func(p string) bool { return gitrepo.Within(path, p) })) {
			s.pending[path] = true
		}
	}
	s.files = s.files || ev.Overflow || slices.ContainsFunc(ev.Paths, viewable)
	if (len(s.pending) > 0 || s.files) && s.stop == nil {
		s.stop = time.AfterFunc(debounce, func() { d.flush(ev.WorkspaceID) }).Stop
	}
}

func (d *docs) flush(workspaceID string) {
	ctx := d.h.Own("tell about the changed documents")
	s := d.lookup(workspaceID)
	if s == nil {
		return
	}
	s.mu.Lock()
	files, changed := s.files, map[string]int{}
	s.stop, s.files = nil, false
	paths := slices.Collect(maps.Keys(s.pending))
	clear(s.pending)
	s.mu.Unlock()
	now := map[string][]byte{}
	for _, path := range paths {
		if _, src, err := load(path, func(string) bool { return true }); err == nil {
			now[path] = src
		}
	}
	s.mu.Lock()
	for _, path := range paths {
		if s.tracks(path) && s.differs(path, now[path]) {
			changed[path] = s.raise(path)
		}
	}
	s.mu.Unlock()
	if files {
		d.redraw(ctx, workspaceID, routeRecent)
	}
	d.changed(ctx, workspaceID, changed)
}

// changed draws the open documents again and tells the others. revs are the numbers of those with another text.
func (d *docs) changed(ctx context.Context, workspaceID string, revs map[string]int) {
	if len(revs) == 0 {
		return
	}
	d.redraw(ctx, workspaceID, routeDoc)
	d.redraw(ctx, workspaceID, routeAsked)
	for path, rev := range revs {
		_, err := d.h.Publish(ctx, docsapi.TopicChanged, docsapi.Changed{Workspace: workspaceID, Path: path, Rev: rev})
		logError("publish "+docsapi.TopicChanged, err)
	}
}

// restored shows a text that docs wrote itself. A file outside the watched folders brings no event, and the event of a watched one then finds
// the text that is known here.
func (d *docs) restored(ctx context.Context, workspaceID, path string, src []byte) {
	s := d.lookup(workspaceID)
	if s == nil {
		return
	}
	s.mu.Lock()
	isOpen, rev := s.tracks(path), 0
	if isOpen {
		s.sums[path] = crc32.ChecksumIEEE(src)
		rev = s.raise(path)
	}
	s.mu.Unlock()
	if isOpen {
		d.changed(ctx, workspaceID, map[string]int{path: rev})
	}
}

func (d *docs) redraw(ctx context.Context, workspaceID, route string) {
	logError("draw "+route, d.h.Invalidate(ctx, workspaceID, route, nil))
}

func (d *docs) cardsEvent(ctx context.Context, ev pluginsdk.Event) {
	d.cards.Event(ctx, ev, func(ws string, _, _ *factoryapi.Refs) { d.redraw(ctx, ws, routeDoc) })
}

func splitAnchor(path string) (string, string) {
	if i := strings.LastIndexByte(path, '#'); i >= 0 && viewable(path[:i]) {
		return path[:i], path[i+1:]
	}
	return path, ""
}

func withAnchor(path, anchor string) string {
	if anchor == "" {
		return path
	}
	return path + "#" + anchor
}

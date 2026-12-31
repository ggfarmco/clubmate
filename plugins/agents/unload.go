package main

import (
	"maps"
	"slices"
	"strings"
	"time"
)

func (a *app) unloadIdle(after time.Duration) {
	shown := a.shownSessions()
	a.mu.Lock()
	sessions := slices.Collect(maps.Values(a.sessions))
	a.mu.Unlock()
	for _, s := range sessions {
		if !s.unloadable(shown, after) {
			continue
		}
		s.mu.Lock()
		indexed := false
		if !shown[s.rec.ID] && s.unloadableLocked(after) {
			s.endTextsLocked()
			s.log.Flush()
			indexed = s.indexDocsLocked()
			s.unloadLocked()
		}
		s.mu.Unlock()
		if indexed {
			s.changed(changeUpdate, true)
		}
	}
}

func (u *uiState) shownSessions() map[string]bool {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	shown := map[string]bool{}
	for workspaceID := range u.present {
		if p := u.ui[workspaceID]; p != nil && p.selected != "" {
			shown[askOwner(p.selected)] = true
		}
		ui := u.screens[workspaceID]
		for _, local := range append(ui.ViewLocals(sectionID), ui.ViewLocalsBehind(sectionID)...) {
			if id, ok := strings.CutPrefix(local, sessionLocal); ok {
				shown[id] = true
			} else if id, ok := strings.CutPrefix(local, pageLocal); ok && askPageID(id) {
				shown[askOwner(id)] = true
			}
		}
	}
	return shown
}

func (s *session) unloadable(shown map[string]bool, after time.Duration) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return !shown[s.rec.ID] && s.unloadableLocked(after)
}

func (s *session) unloadableLocked(after time.Duration) bool {
	return s.loaded && !s.deleted && s.proc == nil && !s.running && len(s.perms) == 0 && len(s.queue) == 0 && !s.setup.pending() && time.Since(s.used) >= after
}

func (s *session) unloadLocked() {
	s.endTextsLocked()
	s.log.Flush()
	s.transcriptState = transcriptState{index: map[string]int{}}
	s.sent.TakeLost()
	s.loaded = false
}

func (s *session) readColdLocked(read func()) {
	cold := !s.loaded
	s.loadLocked()
	read()
	if cold && s.unloadableLocked(0) {
		s.unloadLocked()
	}
}

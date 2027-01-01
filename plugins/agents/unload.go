package main

import (
	"context"
	"maps"
	"slices"
	"time"

	"clubmate/pkg/contract"
)

func (a *app) unloadIdle(after time.Duration) {
	ctx, cancel := context.WithTimeout(a.host.Own("unload idle sessions"), callTimeout)
	defer cancel()
	if a.host == nil {
		return
	}
	places, err := a.host.ClientScreens(ctx, "")
	if err != nil {
		return
	}
	shown := viewedSessions(places)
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

func viewedSessions(places []contract.ClientScreen) map[string]bool {
	shown := map[string]bool{}
	for _, p := range places {
		for _, key := range []string{"session", "from", "aside"} {
			if id := p.Params[key]; id != "" {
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
	// The replay of the log finds the point again.
	s.rec.forgetReplaced()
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

package main

import (
	"sync"

	"clubmate/plugins/internal/tuihost"
)

type editor = tuihost.Instance[*client, nvimState]

type nvimState struct {
	renderMu sync.Mutex
	mu       sync.Mutex
	status   status
	pending  bool
}

func connected(e *editor) *client {
	c, _ := e.Connected()
	return c
}

func (s *nvimState) current() status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *nvimState) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status{}
}

func (s *nvimState) setOpenError(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.OpenError = msg
}

func (s *nvimState) update(ev nvimEvent, branch string, refresh bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.File, s.status.Mode, s.status.LSP, s.status.Light, s.status.Statusline = ev.File, ev.Mode, ev.LSP, ev.Light, ev.Statusline
	if ev.Event == "BufEnter" {
		s.status.OpenError = ""
	}
	if refresh {
		s.status.Branch = branch
	}
}

func (s *nvimState) setBranch(file, branch string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.File != file || s.status.Branch == branch {
		return false
	}
	s.status.Branch = branch
	return true
}

package main

import (
	"path/filepath"
	"sync"

	"clubmate/plugins/internal/tuihost"
)

type editor = tuihost.Instance[*client, nvimState]

type nvimState struct {
	renderMu sync.Mutex
	mu       sync.Mutex
	status   status
	pending  bool
	shared   string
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

func (s *nvimState) share(file string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !filepath.IsAbs(file) || file == s.shared {
		return false
	}
	s.shared = file
	return true
}

func (s *nvimState) setOpenError(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.OpenError = msg
}

func (s *nvimState) update(ev nvimEvent, branch string, refresh bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.File, s.status.Mode, s.status.LSP, s.status.Light, s.status.Statusline, s.status.Tab = ev.File, ev.Mode, ev.LSP, ev.Light, ev.Statusline, ev.Tab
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

func (s *nvimState) tab() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status.Tab
}

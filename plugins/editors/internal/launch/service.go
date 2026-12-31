package launch

import (
	"context"
	"sync/atomic"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/editorapi"
)

type Service struct {
	ports    Ports
	starts   coalesce.Keyed
	turns    coalesce.Keyed
	drawn    atomic.Pointer[Settings]
	versions versions
	holds    holds
	roots    map[string]string
}

func New(ports Ports) *Service {
	return &Service{ports: ports, roots: map[string]string{}}
}

func (s *Service) State(ctx context.Context) (editorapi.State, error) {
	files, reviews, nvim, err := s.targets(ctx)
	if err != nil {
		return editorapi.State{}, err
	}
	return stateOf(files, reviews, s.listed(files, nvim.lists(files, reviews))), nil
}

func (s *Service) nvimOn() bool {
	_, ok := s.ports.Programs.Find(nvimProgram)
	return ok
}

func (s *Service) nvimNow(ctx context.Context) (nvimState, error) {
	if !s.nvimOn() {
		return nvimState{}, nil
	}
	off, err := s.ports.NeovimWasOff(ctx)
	return nvimState{found: true, wasOff: off}, err
}

func (s *Service) listed(files target, inNvim bool) string {
	if _, ok := s.linkOf(files, "", contract.EditorCanLocations); ok {
		return files.Name
	}
	if inNvim {
		return editorapi.NeovimName
	}
	return ""
}

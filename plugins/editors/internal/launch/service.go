package launch

import (
	"context"
	"sync/atomic"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/editorapi"
)

type Service struct {
	ports  Ports
	starts coalesce.Keyed
	turns  coalesce.Keyed
	drawn  atomic.Pointer[Settings]
}

func New(ports Ports) *Service {
	return &Service{ports: ports}
}

func (s *Service) State(ctx context.Context) (editorapi.State, error) {
	files, err := s.target(ctx, ForFiles)
	if err != nil {
		return editorapi.State{}, err
	}
	reviews, err := s.target(ctx, ForReviews)
	if err != nil {
		return editorapi.State{}, err
	}
	on, err := s.ports.Hosted.On(ctx)
	if err != nil {
		return editorapi.State{}, err
	}
	return stateOf(files, reviews, s.listed(files, on)), nil
}

func (s *Service) listed(files target, nvimOn bool) string {
	if _, ok := s.linkOf(files, "", contract.EditorCanLocations); ok {
		return files.Name
	}
	if nvimOn {
		return editorapi.NeovimName
	}
	return ""
}

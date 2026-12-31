package launch

import (
	"errors"
	"sync"
	"time"

	"clubmate/plugins/editors/internal/links"
)

const holdLimit = 30 * time.Minute

var errRemoving = errors.New("This worktree is being removed. Try again in a moment.")

type holds struct {
	mu    sync.Mutex
	until map[string]time.Time
}

func (s *Service) Hold(root string) {
	s.holds.mu.Lock()
	defer s.holds.mu.Unlock()
	if s.holds.until == nil {
		s.holds.until = map[string]time.Time{}
	}
	s.holds.until[root] = time.Now().Add(holdLimit)
}

func (s *Service) Release(root string) {
	s.holds.mu.Lock()
	defer s.holds.mu.Unlock()
	delete(s.holds.until, root)
}

func (s *Service) closed(root string) bool {
	s.holds.mu.Lock()
	defer s.holds.mu.Unlock()
	for held, until := range s.holds.until {
		if time.Now().Before(until) && links.Same(held, root) {
			return true
		}
	}
	return false
}

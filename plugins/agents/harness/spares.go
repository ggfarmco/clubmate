package harness

import (
	"context"
	"sync"
	"time"
)

// spareFor is longer than a dictation.
const spareFor = 5 * time.Minute

// Spares keeps what Warm of a TextRunner got ready: at most one T for the same model, effort and system. Each T writes one text.
type Spares[T comparable] struct {
	start func(ctx context.Context, in TextInput) (T, error)
	end   func(T)

	mu    sync.Mutex
	ready map[TextInput]T
}

// NewSpares takes how a T starts and how it ends. End must not wait: the caller of a text has a deadline.
func NewSpares[T comparable](start func(ctx context.Context, in TextInput) (T, error), end func(T)) *Spares[T] {
	return &Spares[T]{start: start, end: end, ready: map[TextInput]T{}}
}

func (s *Spares[T]) Warm(ctx context.Context, in TextInput) error {
	in.Input = ""
	s.mu.Lock()
	_, ready := s.ready[in]
	s.mu.Unlock()
	if ready {
		return nil
	}
	t, err := s.start(ctx, in)
	if err != nil {
		return err
	}
	s.mu.Lock()
	_, twice := s.ready[in]
	if !twice {
		s.ready[in] = t
	}
	s.mu.Unlock()
	if twice {
		s.end(t)
		return nil
	}
	time.AfterFunc(spareFor, func() {
		s.mu.Lock()
		now, ok := s.ready[in]
		unused := ok && now == t
		if unused {
			delete(s.ready, in)
		}
		s.mu.Unlock()
		if unused {
			s.end(t)
		}
	})
	return nil
}

// Use gives do the ready T, or a new one, and ends it after that.
func (s *Spares[T]) Use(ctx context.Context, in TextInput, do func(T) (string, error)) (string, error) {
	in.Input = ""
	s.mu.Lock()
	t, ok := s.ready[in]
	delete(s.ready, in)
	s.mu.Unlock()
	if !ok {
		var err error
		if t, err = s.start(ctx, in); err != nil {
			return "", err
		}
	}
	defer s.end(t)
	return do(t)
}

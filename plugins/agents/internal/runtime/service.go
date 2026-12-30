package runtime

import (
	"context"
	"errors"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
)

// ErrServiceStopped says that the plugin ends.
var ErrServiceStopped = errors.New("the service process of the agent is stopped")

// ServiceProcess is a greeted process of an agent that belongs to no session.
type ServiceProcess struct {
	Conn harness.Conn
	Stop func()
}

// Service keeps one process of an agent for the work that has no session. It starts with the first use and stops after a quiet time.
type Service struct {
	start func(ctx context.Context) (ServiceProcess, error)
	quiet time.Duration

	mu      sync.Mutex
	current *serviceRun
	users   int
	uses    int
	stopped bool
}

type serviceRun struct {
	ready chan struct{}
	proc  ServiceProcess
	err   error
}

func NewService(start func(ctx context.Context) (ServiceProcess, error), quiet time.Duration) *Service {
	return &Service{start: start, quiet: quiet}
}

// Use lends the process to do. It starts a new one when the last one is gone.
func (s *Service) Use(ctx context.Context, do func(ctx context.Context, c harness.Conn) error) error {
	r, err := s.enter()
	if err != nil {
		return err
	}
	defer s.leave()
	select {
	case <-r.ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	if r.err != nil {
		return r.err
	}
	return do(ctx, r.proc.Conn)
}

func (s *Service) enter() (*serviceRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, ErrServiceStopped
	}
	s.users++
	s.uses++
	if s.current == nil || s.current.over() {
		s.current = &serviceRun{ready: make(chan struct{})}
		go s.run(s.current)
	}
	return s.current, nil
}

// run belongs to no caller: the one that came first can go away while others wait.
func (s *Service) run(r *serviceRun) {
	r.proc, r.err = s.start(pluginsdk.Own("start the service process of an agent"))
	close(r.ready)
	s.mu.Lock()
	late := s.current != r
	s.mu.Unlock()
	if late && r.err == nil {
		r.proc.Stop()
	}
}

// over is also true for a start that failed, so the next use tries again.
func (r *serviceRun) over() bool {
	select {
	case <-r.ready:
	default:
		return false
	}
	if r.err != nil {
		return true
	}
	select {
	case <-r.proc.Conn.Done():
		return true
	default:
		return false
	}
}

func (s *Service) leave() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users--
	if s.users > 0 || s.stopped {
		return
	}
	uses := s.uses
	time.AfterFunc(s.quiet, func() { s.rest(uses) })
}

// rest stops the process when nobody used it since.
func (s *Service) rest(uses int) {
	s.mu.Lock()
	if s.users > 0 || s.uses != uses {
		s.mu.Unlock()
		return
	}
	r := s.current
	s.current = nil
	s.mu.Unlock()
	r.stop()
}

// Stop ends the process for good.
func (s *Service) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.stopped = true
	r := s.current
	s.current = nil
	s.mu.Unlock()
	r.stop()
}

func (r *serviceRun) stop() {
	if r == nil {
		return
	}
	select {
	case <-r.ready:
		if r.err == nil {
			r.proc.Stop()
		}
	default:
		// The start sees that nobody waits for it.
	}
}

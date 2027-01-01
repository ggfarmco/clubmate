package links

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
)

const (
	maxQueued   = 256
	showBlocked = time.Second
)

var (
	ErrWorking = errors.New("is still working on it")

	errSilent = errors.New("did not answer")
	errFull   = errors.New("takes no more requests")
)

var deadlines = map[string]time.Duration{
	contract.EditorOpenFile:    5 * time.Second,
	contract.EditorLocations:   5 * time.Second,
	contract.EditorSelection:   2 * time.Second,
	contract.EditorUnsaved:     3 * time.Second,
	contract.EditorReviewShow:  15 * time.Second,
	contract.EditorReviewClose: 5 * time.Second,
}

func (s *Service) Call(ctx context.Context, link Link, method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	err = s.request(ctx, link, method, raw, result)
	if !errors.Is(err, errReplaced) {
		return err
	}
	again, ok := s.At(link.Instance)
	if !ok {
		return err
	}
	return s.request(ctx, again, method, raw, result)
}

func Revealing(reveal func(), call func() error) error {
	reveal = sync.OnceFunc(reveal)
	defer time.AfterFunc(showBlocked, reveal).Stop()
	err := call()
	if err == nil || errors.Is(err, ErrWorking) {
		reveal()
	}
	return err
}

// Silent gives a request that got no answer in time the words for the user. Another error stays as it is.
func Silent(link Link, err error) error {
	switch {
	case !errors.Is(err, ErrWorking) && !errors.Is(err, errSilent):
		return err
	case link.inTerminal():
		return errors.New(editorapi.NeovimSilent)
	}
	return fmt.Errorf("%s %w", nameOf(link), errSilent)
}

func (s *Service) request(ctx context.Context, link Link, method string, raw json.RawMessage, result any) error {
	wait, request := deadlines[method]
	id, answer, err := s.push(link, contract.EditorRequest{Method: method, Params: raw, Notification: !request})
	if err != nil || !request {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	select {
	case r := <-answer:
		return r.into(method, result)
	case <-ctx.Done():
		return s.giveUp(link, id)
	}
}

func (s *Service) push(link Link, r contract.EditorRequest) (int64, <-chan reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[link.ID]
	if !ok {
		return 0, nil, errGone
	}
	if len(l.queue) >= maxQueued {
		return 0, nil, fmt.Errorf("%s %w", nameOf(link), errFull)
	}
	l.last++
	r.ID = l.last
	l.queue = append(l.queue, r)
	close(l.wake)
	l.wake = make(chan struct{})
	if r.Notification {
		return r.ID, nil, nil
	}
	answer := make(chan reply, 1)
	l.waiting[r.ID] = answer
	return r.ID, answer, nil
}

func (s *Service) giveUp(link Link, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[link.ID]
	if !ok {
		return errGone
	}
	delete(l.waiting, id)
	if id <= l.fetched {
		return fmt.Errorf("%s %w", nameOf(link), ErrWorking)
	}
	l.queue = slices.DeleteFunc(l.queue, func(r contract.EditorRequest) bool { return r.ID == id })
	return fmt.Errorf("%s %w", nameOf(link), errSilent)
}

func (r reply) into(method string, result any) error {
	if r.err != nil || result == nil || len(r.result) == 0 {
		return r.err
	}
	if err := json.Unmarshal(r.result, result); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	return nil
}

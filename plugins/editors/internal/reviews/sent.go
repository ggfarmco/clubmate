package reviews

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	sendAskTimeout  = 10 * time.Second
	sendKeepTimeout = 5 * time.Second
)

var errSendBusy = errors.New("The last send still runs. Try again in a moment.")

func (s *sends) takeTurn(ctx context.Context, worktree string) (func(), error) {
	s.mu.Lock()
	turn := s.turns[worktree]
	if turn == nil {
		turn = make(chan struct{}, 1)
		s.turns[worktree] = turn
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, sendAskTimeout)
	defer cancel()
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, nil
	case <-ctx.Done():
		return nil, errSendBusy
	}
}

func (s *sends) settle(ctx context.Context, ws, worktree string) error {
	release, err := s.takeTurn(ctx, worktree)
	if err != nil {
		return err
	}
	defer release()
	_, err = s.settleTurn(ctx, ws, worktree)
	return err
}

func (s *sends) settleTurn(ctx context.Context, ws, worktree string) (bool, error) {
	rec, ok, err := s.recordOf(ctx, worktree)
	if err != nil {
		return false, err
	}
	if !ok {
		s.hold(worktree, nil)
		return false, nil
	}
	arrived := false
	if !rec.Done {
		if arrived, err = s.askSent(ctx, ws, rec); err != nil {
			logError("review send", err)
			return false, rec.unknown()
		}
	}
	switch rec.state(arrived, s.startOf(rec), s.ports.Now()) {
	case sendUnknown:
		return false, rec.unknown()
	case sendMissed:
		return false, s.drop(ctx, worktree)
	}
	return true, s.mark(ctx, rec)
}

func (s *sends) askSent(ctx context.Context, ws string, rec sendRecord) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, sendAskTimeout)
	defer cancel()
	if rec.Workspace != "" {
		ws = rec.Workspace
	}
	card, err := s.ports.Factory.ReviewCard(ctx, ws, editorapi.ReviewCardArgs{Card: rec.Card, Send: rec.Key})
	return card.Sent, err
}

func (s *sends) sendToCard(ctx context.Context, rec sendRecord, args factoryapi.SendReviewArgs) error {
	s.mu.Lock()
	s.sentAt[rec.Worktree] = rec.At
	s.mu.Unlock()
	if err := s.keep(ctx, rec); err != nil {
		return err
	}
	refused := s.ports.Factory.SendToCard(ctx, rec.Workspace, args)
	after := context.WithoutCancel(ctx)
	if refused == nil {
		logError("review send", s.mark(after, rec))
		return nil
	}
	if _, ok := pluginsdk.PluginErrorOf(refused); ok {
		rec.Answered = true
		logError("review send", s.keep(after, rec))
	}
	arrived, err := s.settleTurn(after, rec.Workspace, rec.Worktree)
	switch {
	case arrived:
		return nil
	case err != nil:
		return err
	}
	return refused
}

func (s *sends) mark(ctx context.Context, rec sendRecord) error {
	s.hold(rec.Worktree, rec.held())
	if !rec.Done {
		rec.Done = true
		if err := s.keep(ctx, rec); err != nil {
			return err
		}
	}
	if err := s.ports.Comments.MarkSent(ctx, rec.Worktree, rec.Comments, rec.Name); err != nil {
		return err
	}
	return s.drop(ctx, rec.Worktree)
}

func (s *sends) recordOf(ctx context.Context, worktree string) (sendRecord, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, sendKeepTimeout)
	defer cancel()
	var rec sendRecord
	ok, err := s.ports.Store.StorageGet(ctx, sendStoreKey(worktree), &rec)
	return rec, ok, err
}

func (s *sends) keep(ctx context.Context, rec sendRecord) error {
	ctx, cancel := context.WithTimeout(ctx, sendKeepTimeout)
	defer cancel()
	return s.ports.Store.StorageSet(ctx, sendStoreKey(rec.Worktree), rec)
}

func (s *sends) drop(ctx context.Context, worktree string) error {
	keep, cancel := context.WithTimeout(ctx, sendKeepTimeout)
	defer cancel()
	if err := s.ports.Store.StorageDelete(keep, sendStoreKey(worktree)); err != nil {
		return err
	}
	logError("review comments", s.read(ctx, worktree))
	s.hold(worktree, nil)
	s.changed(ctx, worktree)
	return nil
}

func (s *sends) hold(worktree string, held heldComments) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if held == nil {
		delete(s.held, worktree)
		return
	}
	s.held[worktree] = held
}

func (s *sends) startOf(rec sendRecord) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at, ok := s.sentAt[rec.Worktree]; ok {
		return at
	}
	return rec.At
}

func (s *sends) prune(ctx context.Context) {
	keys, err := s.ports.Store.StorageList(ctx, sendStorePrefix)
	if err != nil {
		logError("prune sends", err)
		return
	}
	for _, key := range keys {
		var rec sendRecord
		if ok, err := s.ports.Store.StorageGet(ctx, key, &rec); err != nil || !ok {
			continue
		}
		if rec.expired(s.ports.Now()) || worktreeGone(rec.Worktree) {
			logError("prune sends", s.ports.Store.StorageDelete(ctx, key))
		}
	}
}

func worktreeGone(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

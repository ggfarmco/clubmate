package boardserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/id"
)

const (
	callTimeout  = 30 * time.Second
	afterTimeout = 10 * time.Second
	sweepEvery   = time.Hour
	sweepTimeout = 10 * time.Minute
	unnamedLife  = 24 * time.Hour
	inviteKept   = 30 * 24 * time.Hour
	keepAlive    = 15 * time.Second
	streamWrite  = 10 * time.Second
	mostBoard    = 2 << 30

	blobsDir = "blobs"
	tmpDir   = "tmp"
)

type Config struct {
	Dir         string
	URL         string
	Now         func() time.Time
	BehindProxy bool
	Version     string
	Log         *log.Logger
}

type Server struct {
	cfg   Config
	store *store
	hub   *hub
	stop  context.CancelFunc
	swept sync.WaitGroup

	keepAlive   time.Duration
	mostBoard   int64
	streamWrite time.Duration
}

type BoardSize struct {
	ID       string
	State    string
	Restored bool
	Owner    string
	Records  int64
	Bytes    int64
	LastSeen time.Time
}

func Open(cfg Config) (*Server, error) {
	if cfg.Dir == "" {
		return nil, errors.New("the board server needs its folder")
	}
	if cfg.URL != "" {
		address, err := boardwire.ServerURL(cfg.URL)
		if err != nil {
			return nil, err
		}
		cfg.URL = address
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = log.New(io.Discard, "", 0)
	}
	for _, dir := range []string{cfg.Dir, filepath.Join(cfg.Dir, blobsDir), filepath.Join(cfg.Dir, tmpDir)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	st, err := openStore(filepath.Join(cfg.Dir, dbName))
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	s := &Server{cfg: cfg, store: st, hub: newHub(), stop: stop, keepAlive: keepAlive, mostBoard: mostBoard, streamWrite: streamWrite}
	s.swept.Go(func() { s.sweepLoop(ctx) })
	return s, nil
}

func (s *Server) Close() error {
	s.EndStreams()
	s.stop()
	s.swept.Wait()
	return s.store.close()
}

func (s *Server) EndStreams() {
	s.hub.end()
}

func (s *Server) HostLink(ctx context.Context) (string, error) {
	if s.cfg.URL == "" {
		return "", errors.New("a host link needs the address of this server, https://<name>")
	}
	code, now := boardwire.NewCode(), s.cfg.Now()
	err := s.store.write(ctx, func(t *tx) error {
		return addInvite(t, id.New(invitePrefix), "", code, boardwire.LevelOwner, now)
	})
	if err != nil {
		return "", err
	}
	return boardwire.Invite{Server: s.cfg.URL, Code: code, Host: true}.Web(), nil
}

func (s *Server) Boards(ctx context.Context) ([]BoardSize, error) {
	var out []BoardSize
	err := s.store.read(ctx, func(t *tx) error {
		var err error
		out, err = each(t, scanBoardSize, `
			SELECT b.id, b.state, b.restored, coalesce(p.name, ''), b.seen_at,
				(SELECT count(*) FROM records r WHERE r.board = b.id AND r.deleted = 0),
				(SELECT coalesce(sum(length(r.body)), 0) FROM records r WHERE r.board = b.id) +
				(SELECT coalesce(sum(f.size), 0) FROM blobs f WHERE f.board = b.id)
			FROM boards b LEFT JOIN people p ON p.id = b.owner ORDER BY b.id`)
		return err
	})
	return out, err
}

func (s *Server) DeleteBoard(ctx context.Context, board string) error {
	var gone []string
	err := s.store.write(ctx, func(t *tx) error {
		found, err := t.has(`SELECT 1 FROM boards WHERE id = ?`, board)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("there is no board %q", board)
		}
		if gone, err = clearBoard(t, board); err != nil {
			return err
		}
		if err := t.exec(`DELETE FROM members WHERE board = ?`, board); err != nil {
			return err
		}
		return t.exec(`DELETE FROM boards WHERE id = ?`, board)
	})
	if err != nil {
		return err
	}
	s.hub.wake()
	if err := s.store.forget(ctx); err != nil {
		s.cfg.Log.Printf("the log of the database was not emptied: %s %s", board, cause(err))
	}
	return s.unlink(ctx, board, gone)
}

func (s *Server) sweepLoop(ctx context.Context) {
	tick := time.NewTicker(sweepEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		sweepCtx, cancel := context.WithTimeout(ctx, sweepTimeout)
		if err := s.sweep(sweepCtx); err != nil && ctx.Err() == nil {
			s.cfg.Log.Printf("sweep failed: %s", cause(err))
		}
		cancel()
	}
}

func (s *Server) sweep(ctx context.Context) error {
	now := s.cfg.Now()
	old := now.Add(-unnamedLife)
	err := s.store.write(ctx, func(t *tx) error {
		for _, q := range []struct {
			query string
			arg   int64
		}{
			{`DELETE FROM blobs WHERE put_at < ? AND NOT EXISTS (SELECT 1 FROM record_blobs n WHERE n.board = blobs.board AND n.sha256 = blobs.sha256)`, old.UnixMilli()},
			{`DELETE FROM tries WHERE hour < ?`, hourOf(now)},
			{`DELETE FROM invites WHERE expires < ?`, now.Add(-inviteKept).UnixMilli()},
		} {
			if err := t.exec(q.query, q.arg); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return errors.Join(s.sweepFiles(ctx, old), s.store.forget(ctx))
}

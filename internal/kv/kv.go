package kv

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	_ "modernc.org/sqlite"

	"clubmate/internal/paths"
)

const (
	maxKeyBytes   = 256
	maxValueBytes = 256 << 10
)

var (
	ErrReadFault     = errors.New("read fault")
	ErrInvalidKey    = errors.New("key must be 1-256 bytes without NUL")
	ErrInvalidValue  = errors.New("value must be valid JSON")
	ErrValueTooLarge = errors.New("value exceeds 256 KiB")
)

const schema = `
CREATE TABLE IF NOT EXISTS kv(
	plugin TEXT NOT NULL,
	key TEXT NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY(plugin, key)
);`

type Store struct {
	db      *sql.DB
	faulted atomic.Bool
	mu      sync.Mutex
	faults  []*readFault
}

type readFault struct {
	plugin string
	prefix string
	fn     func() error
}

func Open(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve kv db path: %w", err)
	}
	if err := paths.PrivateDB(abs); err != nil {
		return nil, fmt.Errorf("prepare kv db: %w", err)
	}
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: abs, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, fmt.Errorf("open kv db: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate kv db: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) FailReads(plugin, prefix string) (heal func()) {
	return s.OnRead(plugin, prefix, func() error { return ErrReadFault })
}

func (s *Store) OnRead(plugin, prefix string, fn func() error) (remove func()) {
	f := &readFault{plugin: plugin, prefix: prefix, fn: fn}
	s.mu.Lock()
	s.faults = append(s.faults, f)
	s.faulted.Store(true)
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.faults = slices.DeleteFunc(s.faults, func(x *readFault) bool { return x == f })
		s.faulted.Store(len(s.faults) > 0)
	}
}

func (s *Store) readFault(plugin string, hit func(prefix string) bool) error {
	if !s.faulted.Load() {
		return nil
	}
	s.mu.Lock()
	var fns []func() error
	for _, f := range s.faults {
		if f.plugin == plugin && hit(f.prefix) {
			fns = append(fns, f.fn)
		}
	}
	s.mu.Unlock()
	for _, fn := range fns {
		if err := fn(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Get(ctx context.Context, plugin, key string) (json.RawMessage, bool, error) {
	if err := validateKey(key); err != nil {
		return nil, false, err
	}
	if err := s.readFault(plugin, func(prefix string) bool { return strings.HasPrefix(key, prefix) }); err != nil {
		return nil, false, err
	}
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM kv WHERE plugin = ? AND key = ?`, plugin, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get kv: %w", err)
	}
	return json.RawMessage(value), true, nil
}

func (s *Store) Set(ctx context.Context, plugin, key string, value json.RawMessage) error {
	if err := validateKey(key); err != nil {
		return err
	}
	if len(value) > maxValueBytes {
		return ErrValueTooLarge
	}
	if !json.Valid(value) {
		return ErrInvalidValue
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO kv(plugin, key, value) VALUES(?, ?, ?)
		ON CONFLICT(plugin, key) DO UPDATE SET value = excluded.value`, plugin, key, string(value))
	if err != nil {
		return fmt.Errorf("set kv: %w", err)
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, plugin, key string) error {
	if err := validateKey(key); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM kv WHERE plugin = ? AND key = ?`, plugin, key); err != nil {
		return fmt.Errorf("delete kv: %w", err)
	}
	return nil
}

func (s *Store) DeletePrefix(ctx context.Context, plugin, prefix string) error {
	if err := validateKey(prefix); err != nil {
		return err
	}
	where, args := prefixRange(plugin, prefix)
	if _, err := s.db.ExecContext(ctx, `DELETE FROM kv WHERE `+where, args...); err != nil {
		return fmt.Errorf("delete kv prefix: %w", err)
	}
	return nil
}

func (s *Store) List(ctx context.Context, plugin, prefix string) ([]string, error) {
	if err := s.readFault(plugin, func(f string) bool { return strings.HasPrefix(prefix, f) || strings.HasPrefix(f, prefix) }); err != nil {
		return nil, err
	}
	where, args := prefixRange(plugin, prefix)
	rows, err := s.db.QueryContext(ctx, `SELECT key FROM kv WHERE `+where+` ORDER BY key`, args...)
	if err != nil {
		return nil, fmt.Errorf("list kv: %w", err)
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("scan kv key: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list kv: %w", err)
	}
	return keys, nil
}

func prefixRange(plugin, prefix string) (string, []any) {
	if prefix == "" {
		return `plugin = ?`, []any{plugin}
	}
	end := []byte(prefix)
	for len(end) > 0 && end[len(end)-1] == 0xff {
		end = end[:len(end)-1]
	}
	if len(end) == 0 {
		return `plugin = ? AND key >= ?`, []any{plugin, prefix}
	}
	end[len(end)-1]++
	return `plugin = ? AND key >= ? AND key < ?`, []any{plugin, prefix, string(end)}
}

func validateKey(key string) error {
	if key == "" || len(key) > maxKeyBytes || strings.ContainsRune(key, 0) {
		return ErrInvalidKey
	}
	return nil
}

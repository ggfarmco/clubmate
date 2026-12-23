package boardserver

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	dbName  = "boards.db"
	readers = 8
)

var (
	errLogBusy = fmt.Errorf("a read holds the log of the database: %w", syscall.EBUSY)

	//go:embed schema.sql
	schemaV1 string

	migrations = []string{schemaV1}
)

type store struct {
	writer *sql.DB
	reader *sql.DB
}

type tx struct {
	ctx context.Context
	sql *sql.Tx
}

func openStore(path string) (*store, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	writer, err := openDB(path, 1, "immediate")
	if err != nil {
		return nil, err
	}
	reader, err := openDB(path, readers, "deferred")
	if err != nil {
		return nil, errors.Join(err, writer.Close())
	}
	st := &store{writer: writer, reader: reader}
	if err := st.migrate(); err != nil {
		return nil, errors.Join(fmt.Errorf("open %s: %w", dbName, err), st.close())
	}
	return st, nil
}

func (st *store) read(ctx context.Context, fn func(*tx) error) error {
	return inTx(ctx, st.reader, &sql.TxOptions{ReadOnly: true}, fn)
}

func (st *store) write(ctx context.Context, fn func(*tx) error) error {
	return inTx(ctx, st.writer, nil, fn)
}

func (st *store) forget(ctx context.Context) error {
	var busy, frames, moved int
	if err := st.writer.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &frames, &moved); err != nil {
		return err
	}
	if busy != 0 {
		return errLogBusy
	}
	return nil
}

func (st *store) close() error {
	return errors.Join(st.reader.Close(), st.writer.Close())
}

func (st *store) migrate() error {
	return st.write(context.Background(), func(t *tx) error {
		var version int
		if err := t.row(`PRAGMA user_version`).Scan(&version); err != nil {
			return err
		}
		if version > len(migrations) {
			return fmt.Errorf("its form %d is newer than this program knows (%d): update clubmate-board-server", version, len(migrations))
		}
		for _, m := range migrations[version:] {
			if err := t.exec(m); err != nil {
				return err
			}
		}
		return t.exec(fmt.Sprintf(`PRAGMA user_version = %d`, len(migrations)))
	})
}

func (t *tx) exec(query string, args ...any) error {
	_, err := t.sql.ExecContext(t.ctx, query, args...)
	return err
}

func (t *tx) row(query string, args ...any) *sql.Row {
	return t.sql.QueryRowContext(t.ctx, query, args...)
}

func (t *tx) has(query string, args ...any) (bool, error) {
	var out bool
	err := t.row(`SELECT EXISTS(`+query+`)`, args...).Scan(&out)
	return out, err
}

func each[T any](t *tx, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	rows, err := t.sql.QueryContext(t.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func column[T any](t *tx, query string, args ...any) ([]T, error) {
	return each(t, func(r *sql.Rows, v *T) error { return r.Scan(v) }, query, args...)
}

func openDB(path string, conns int, lock string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	q := url.Values{"_txlock": {lock}, "_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(FULL)", "secure_delete(ON)"}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: abs, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(conns)
	db.SetMaxIdleConns(conns)
	return db, nil
}

func inTx(ctx context.Context, db interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}, opts *sql.TxOptions, fn func(*tx) error) error {
	raw, err := db.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	if err := fn(&tx{ctx: ctx, sql: raw}); err != nil {
		if back := raw.Rollback(); back != nil && !errors.Is(back, sql.ErrTxDone) {
			return errors.Join(err, back)
		}
		return err
	}
	return raw.Commit()
}

func full(err error) bool {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return true
	}
	var lite *sqlite.Error
	if !errors.As(err, &lite) {
		return false
	}
	code := lite.Code() & 0xff
	return code == sqlite3.SQLITE_FULL || code == sqlite3.SQLITE_BUSY
}

package boardserver

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"clubmate/pkg/boardwire"
)

const snapshotTries = 5

var (
	errBlobGone = errors.New("a file was deleted while the backup was made")

	tables = []string{"boards", "records", "blobs", "record_blobs", "people", "members", "devices", "invites", "joins"}
)

type blobRef struct{ board, sum string }

func (s *Server) Backup(ctx context.Context, to string) (err error) {
	if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(fmt.Errorf("%s is already there", to), err)
	}
	work, err := os.MkdirTemp(filepath.Join(s.cfg.Dir, tmpDir), "backup-*")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	var (
		files []blobRef
		dir   string
	)
	for try := range snapshotTries {
		dir = filepath.Join(work, fmt.Sprint(try))
		if files, err = s.snapshot(ctx, dir); !errors.Is(err, errBlobGone) {
			break
		}
	}
	if err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(to), ".backup-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(out.Name())
		}
	}()
	if err := errors.Join(pack(ctx, out, dir, files), out.Sync(), out.Close()); err != nil {
		return err
	}
	if err := os.Rename(out.Name(), to); err != nil {
		return err
	}
	return syncDir(filepath.Dir(to))
}

func (s *Server) Restore(ctx context.Context, from string) (err error) {
	work, err := os.MkdirTemp(filepath.Join(s.cfg.Dir, tmpDir), "restore-*")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	if err := unpack(ctx, from, work); err != nil {
		return fmt.Errorf("%s is not a whole backup: %w", filepath.Base(from), err)
	}
	files, err := checkBackup(ctx, work)
	if err != nil {
		return err
	}
	conn, err := s.store.writer.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS saved`, filepath.Join(work, dbName)); err != nil {
		return err
	}
	defer func() {
		_, off := conn.ExecContext(context.WithoutCancel(ctx), `DETACH DATABASE saved`)
		err = errors.Join(err, off)
	}()
	err = inTx(ctx, conn, nil, func(t *tx) error {
		for _, f := range files {
			if err := s.keepFile(filepath.Join(work, blobsDir, f.board, f.sum), f.board, f.sum); err != nil {
				return err
			}
		}
		return t.replaceAll(s.cfg.Now().UnixMilli())
	})
	if err != nil {
		return err
	}
	s.hub.dropAll()
	return nil
}

func (s *Server) snapshot(ctx context.Context, dir string) ([]blobRef, error) {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, dbName)
	if _, err := s.store.reader.ExecContext(ctx, `VACUUM INTO ?`, file); err != nil {
		return nil, err
	}
	files, err := blobList(ctx, file)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		into := filepath.Join(dir, blobsDir, f.board)
		if err := os.MkdirAll(into, 0o700); err != nil {
			return nil, err
		}
		err := linkOrCopy(s.blobPath(f.board, f.sum), filepath.Join(into, f.sum))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errBlobGone
		}
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func (t *tx) replaceAll(now int64) error {
	for _, table := range append([]string{"tries"}, tables...) {
		if err := t.exec(`DELETE FROM main.` + table); err != nil {
			return err
		}
	}
	for _, table := range tables {
		if err := t.exec(`INSERT INTO main.` + table + ` SELECT * FROM saved.` + table); err != nil {
			return err
		}
	}
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`UPDATE main.boards SET restored = 1, seq_floor = max(seq + 1, ?), people_no = people_no + 1`, []any{now}},
		{`UPDATE main.records SET seq = n.at FROM (
			SELECT r.board, r.key, b.seq_floor + row_number() OVER (PARTITION BY r.board ORDER BY r.seq, r.key) AS at
			FROM main.records r JOIN main.boards b ON b.id = r.board) n
			WHERE n.board = records.board AND n.key = records.key`, nil},
		{`UPDATE main.boards SET seq = max(seq_floor, coalesce((SELECT max(r.seq) FROM main.records r WHERE r.board = boards.id), 0))`, nil},
		{`UPDATE main.invites SET cancelled_at = ? WHERE used_at = 0 AND cancelled_at = 0`, []any{now}},
		{`UPDATE main.joins SET state = ? WHERE state = ?`, []any{joinGone, joinWaits}},
		{`UPDATE main.members SET state = ? WHERE state = ?`, []any{boardwire.MemberRemoved, boardwire.MemberWaiting}},
	} {
		if err := t.exec(q.query, q.args...); err != nil {
			return err
		}
	}
	return nil
}

func checkBackup(ctx context.Context, dir string) ([]blobRef, error) {
	file := filepath.Join(dir, dbName)
	if _, err := os.Stat(file); err != nil {
		return nil, fmt.Errorf("the backup has no %s", dbName)
	}
	saved, err := openStore(file)
	if err != nil {
		return nil, err
	}
	var health string
	err = errors.Join(saved.reader.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&health), saved.close())
	if err != nil {
		return nil, err
	}
	if health != "ok" {
		return nil, fmt.Errorf("the %s of the backup is damaged", dbName)
	}
	files, err := blobList(ctx, file)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if !boardForm.MatchString(f.board) || !boardwire.ValidHash(f.sum) {
			return nil, errors.New("the backup names a file that is not valid")
		}
		if _, err := os.Stat(filepath.Join(dir, blobsDir, f.board, f.sum)); err != nil {
			return nil, errors.New("the backup does not have all files that it names")
		}
	}
	return files, nil
}

func blobList(ctx context.Context, file string) (list []blobRef, err error) {
	db, err := openDB(file, 1, "deferred")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	err = inTx(ctx, db, nil, func(t *tx) error {
		list, err = each(t, func(r *sql.Rows, f *blobRef) error { return r.Scan(&f.board, &f.sum) }, `SELECT board, sha256 FROM blobs`)
		return err
	})
	return list, err
}

func linkOrCopy(from, to string) error {
	err := os.Link(from, to)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func pack(ctx context.Context, w io.Writer, dir string, files []blobRef) error {
	zipped := gzip.NewWriter(w)
	out := tar.NewWriter(zipped)
	names := []string{dbName}
	for _, f := range files {
		names = append(names, path.Join(blobsDir, f.board, f.sum))
	}
	for _, name := range names {
		if err := errors.Join(ctx.Err(), packFile(out, dir, name)); err != nil {
			return err
		}
	}
	return errors.Join(out.Close(), zipped.Close())
}

func packFile(out *tar.Writer, dir, name string) error {
	f, err := os.Open(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := out.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
		return err
	}
	_, err = io.Copy(out, f)
	return err
}

func unpack(ctx context.Context, from, dir string) error {
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer f.Close()
	zipped, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	in := tar.NewReader(zipped)
	for {
		head, err := in.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err := errors.Join(err, ctx.Err()); err != nil {
			return err
		}
		if err := unpackFile(in, head.Name, dir); err != nil {
			return err
		}
	}
}

func unpackFile(in io.Reader, name, dir string) error {
	sum := ""
	if name != dbName {
		parts := strings.Split(name, "/")
		if len(parts) != 3 || parts[0] != blobsDir || !boardForm.MatchString(parts[1]) || !boardwire.ValidHash(parts[2]) {
			return errors.New("it holds a file with a name that is not valid")
		}
		sum = parts[2]
	}
	into := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(into), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(into, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, hash), in)
	if err := errors.Join(err, out.Sync(), out.Close()); err != nil {
		return err
	}
	if sum != "" && hex.EncodeToString(hash.Sum(nil)) != sum {
		return errors.New("a file in it was changed")
	}
	return nil
}

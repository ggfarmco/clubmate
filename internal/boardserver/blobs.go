package boardserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"iter"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"clubmate/pkg/boardwire"
)

var (
	blobGet = method{right: watches, reads: true}
	blobPut = method{right: engine}
)

func (v *visit) blobsHave(args boardwire.BlobsHaveArgs) (any, error) {
	missing, err := v.missing(func(yield func(string) bool) {
		for _, sum := range args.Hashes {
			if !yield(sum) {
				return
			}
		}
	})
	return boardwire.BlobsHaveReply{Missing: missing}, err
}

func (v *visit) missing(sums iter.Seq[string]) ([]string, error) {
	var out []string
	asked := map[string]bool{}
	for sum := range sums {
		if asked[sum] {
			continue
		}
		asked[sum] = true
		there, err := v.has(`SELECT 1 FROM blobs WHERE board = ? AND sha256 = ?`, v.board.id, sum)
		if err != nil {
			return nil, err
		}
		if !there {
			out = append(out, sum)
		}
	}
	return out, nil
}

func (s *Server) getBlob(w http.ResponseWriter, r *http.Request, entry *entry) error {
	entry.method = "blob.get"
	name, sum := r.PathValue("board"), r.PathValue("sum")
	var file *os.File
	err := s.store.read(r.Context(), func(t *tx) error {
		if _, err := allow(t, s.cfg.Now(), bearer(r), blobGet, name); err != nil {
			return err
		}
		entry.board = name
		named, err := t.has(`SELECT 1 FROM record_blobs WHERE board = ? AND sha256 = ?`, name, sum)
		if err != nil {
			return err
		}
		if !named {
			return noFile()
		}
		file, err = os.Open(s.blobPath(name, sum))
		if errors.Is(err, fs.ErrNotExist) {
			return noFile()
		}
		return err
	})
	if file != nil {
		defer file.Close()
	}
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	head := w.Header()
	head.Set("Content-Type", "application/octet-stream")
	head.Set("Content-Disposition", "attachment")
	head.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	_, _ = io.Copy(w, file)
	return nil
}

func (s *Server) putBlob(w http.ResponseWriter, r *http.Request, entry *entry) error {
	entry.method = "blob.put"
	name, sum := r.PathValue("board"), r.PathValue("sum")
	body := io.LimitReader(r.Body, boardwire.MaxBlob+1)
	defer func() { _, _ = io.Copy(io.Discard, body) }()
	if !boardwire.ValidHash(sum) {
		return badRequest("A file is named by its sha256.")
	}
	there := false
	err := s.store.write(r.Context(), func(t *tx) error {
		v, err := s.allowPut(t, r, name)
		if err != nil {
			return err
		}
		entry.board = name
		missing, err := v.missing(func(yield func(string) bool) { yield(sum) })
		if err != nil || len(missing) > 0 {
			return err
		}
		if _, err := os.Stat(s.blobPath(name, sum)); err != nil {
			return nil
		}
		there = true
		return t.exec(`UPDATE blobs SET put_at = ? WHERE board = ? AND sha256 = ?`, v.now.UnixMilli(), name, sum)
	})
	if err != nil || there {
		return err
	}
	tmp, size, err := s.receive(body, sum)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	return s.store.write(r.Context(), func(t *tx) error {
		v, err := s.allowPut(t, r, name)
		if err != nil {
			return err
		}
		if err := s.fits(t, name, size); err != nil {
			return err
		}
		if err := s.keepFile(tmp, name, sum); err != nil {
			return err
		}
		return t.exec(`INSERT OR REPLACE INTO blobs(board, sha256, size, put_at) VALUES (?, ?, ?, ?)`, name, sum, size, v.now.UnixMilli())
	})
}

func (s *Server) fits(t *tx, board string, more int64) error {
	var held int64
	err := t.row(`SELECT coalesce((SELECT sum(size) FROM blobs WHERE board = ?1), 0) + coalesce((SELECT sum(length(body)) FROM records WHERE board = ?1), 0)`, board).Scan(&held)
	if err == nil && held+more > s.mostBoard {
		return refuse(boardwire.CodeServerFull, "This board uses all the space that the server gives to one board. Nothing was stored.")
	}
	return err
}

func (s *Server) allowPut(t *tx, r *http.Request, name string) (*visit, error) {
	v, err := allow(t, s.cfg.Now(), bearer(r), blobPut, name)
	if err == nil && v.board.state == boardwire.BoardRetired {
		return nil, badRequest("This board was taken back.")
	}
	return v, err
}

func (s *Server) receive(body io.Reader, sum string) (path string, size int64, err error) {
	tmp, err := os.CreateTemp(filepath.Join(s.cfg.Dir, tmpDir), "blob-*")
	if err != nil {
		return "", 0, err
	}
	defer func() {
		err = errors.Join(err, tmp.Close())
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	hash := sha256.New()
	size, err = io.Copy(io.MultiWriter(tmp, hash), body)
	switch {
	case err != nil:
		return "", 0, err
	case size > boardwire.MaxBlob:
		return "", 0, badRequest("The file is larger than 10 MB.")
	case hex.EncodeToString(hash.Sum(nil)) != sum:
		return "", 0, badRequest("The file has another sha256.")
	}
	return tmp.Name(), size, tmp.Sync()
}

func (s *Server) keepFile(tmp, board, sum string) error {
	dir := filepath.Join(s.cfg.Dir, blobsDir, board)
	err := os.Mkdir(dir, 0o700)
	if err == nil {
		err = syncDir(filepath.Dir(dir))
	}
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, sum)); err != nil {
		return err
	}
	return syncDir(dir)
}

func (s *Server) unlink(ctx context.Context, board string, sums []string) error {
	return s.store.write(ctx, func(t *tx) error {
		for _, sum := range sums {
			named, err := t.has(`SELECT 1 FROM blobs WHERE board = ? AND sha256 = ?`, board, sum)
			if err != nil {
				return err
			}
			if named {
				continue
			}
			if err := os.Remove(s.blobPath(board, sum)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		_ = os.Remove(filepath.Join(s.cfg.Dir, blobsDir, board))
		return nil
	})
}

func (s *Server) sweepFiles(ctx context.Context, old time.Time) error {
	boards, err := os.ReadDir(filepath.Join(s.cfg.Dir, blobsDir))
	if err != nil {
		return err
	}
	for _, b := range boards {
		names, err := oldFiles(filepath.Join(s.cfg.Dir, blobsDir, b.Name()), old)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			continue
		}
		if err := s.unlink(ctx, b.Name(), names); err != nil {
			return err
		}
	}
	left, err := oldFiles(filepath.Join(s.cfg.Dir, tmpDir), old)
	for _, name := range left {
		err = errors.Join(err, os.RemoveAll(filepath.Join(s.cfg.Dir, tmpDir, name)))
	}
	return err
}

func (s *Server) blobPath(board, sum string) string {
	return filepath.Join(s.cfg.Dir, blobsDir, board, sum)
}

func oldFiles(dir string, old time.Time) ([]string, error) {
	list, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, f := range list {
		if info, err := f.Info(); err == nil && info.ModTime().Before(old) {
			out = append(out, f.Name())
		}
	}
	return out, err
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func noFile() error {
	return refuse(boardwire.CodeNotFound, "This file is not on the board.")
}

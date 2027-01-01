package rpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/internal/kv"
	"clubmate/internal/people"
	"clubmate/pkg/contract"
	pubsdui "clubmate/pkg/sdui"
)

const (
	blobPrefix    = "blob:"
	blobChunk     = 256 << 10
	maxBlobBytes  = 32 << 20
	maxBlobsBytes = 256 << 20
	blobLife      = 24 * time.Hour
	blobTidy      = time.Hour
	partSuffix    = ".part"
)

var (
	blobIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

	errNoBlob = &PluginError{Method: "ui.blob", Reason: contract.ReasonGone, Message: "The file is no longer there."}
)

type uploads struct {
	mu     sync.Mutex
	tidied time.Time
}

func (s *Server) blobMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.blob":      method(s.uiBlob),
		"ui.blob.put":  method(s.uiBlobPut),
		"ui.blob.find": method(s.uiBlobFind),
	}
}

func (s *Server) uiBlob(ctx context.Context, p contract.BlobParams) (contract.BlobResult, error) {
	var none contract.BlobResult
	u, err := s.uiState()
	if err != nil {
		return none, err
	}
	shown, def, err := s.shown(ctx, u, p.Sub)
	if err != nil {
		return none, err
	}
	if p.Offset < 0 || !strings.HasPrefix(p.Ref, blobPrefix) {
		return none, invalidParams("ui.blob needs a ref blob:<id> and an offset from 0")
	}
	dir, err := s.uploadDir(lineFrom(ctx))
	if err != nil {
		return none, err
	}
	if path, ok := uploaded(dir, p.Ref); ok {
		return readChunk(path, "", p.Offset)
	}
	var found pubsdui.ViewBlobFound
	if err := askPlugin(ctx, u, def.Plugin, pubsdui.MethodViewBlob, personal(def, shown.by, pubsdui.ViewBlob{View: shown.sub.View(), Ref: p.Ref}), &found); err != nil {
		return none, err
	}
	return readChunk(found.Path, found.Type, p.Offset)
}

func readChunk(path, typ string, offset int64) (contract.BlobResult, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return contract.BlobResult{}, errNoBlob
	}
	if err != nil {
		return contract.BlobResult{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return contract.BlobResult{}, err
	}
	defer f.Close()
	data := make([]byte, blobChunk)
	n, err := f.ReadAt(data, offset)
	if err != nil && err != io.EOF {
		return contract.BlobResult{}, err
	}
	return contract.BlobResult{Data: data[:n], Size: info.Size(), Type: typ}, nil
}

// A held call keeps the generation of its own line, even across a replacement.
func (s *Server) uploadDir(l *line) (string, error) {
	by, signed := l.state()
	l.mu.Lock()
	defer l.mu.Unlock()
	var generation string
	if far(by) {
		if !signed || l.ticket == nil {
			return "", errNoBlob
		}
		generation = l.ticket.Admission.DeviceGeneration
	}
	return s.blobDir(by.Person, by.Device, generation)
}

func (s *Server) blobDir(person, device, generation string) (string, error) {
	if s.dirs == nil {
		return "", errors.New("no folder for uploaded files")
	}
	key := person + "\x00" + device
	if generation != "" {
		key += "\x00" + generation
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(s.dirs.State, "blobs", hex.EncodeToString(sum[:16])), nil
}

func uploaded(dir, ref string) (string, bool) {
	id := strings.TrimPrefix(ref, blobPrefix)
	if !blobIDPattern.MatchString(id) {
		return "", false
	}
	path := filepath.Join(dir, id)
	info, err := os.Stat(path)
	return path, err == nil && time.Since(info.ModTime()) < blobLife
}

func (s *Server) uiBlobFind(ctx context.Context, p contract.BlobFindParams) (contract.BlobFound, error) {
	if !CallerFrom(ctx).IsPlugin() {
		return contract.BlobFound{}, invalidParams("ui.blob.find requires a plugin caller")
	}
	// Host.Uploaded sends the subject and ref. Resolve the current pairing
	// under the same lock as replacement and never fall back to an old folder.
	s.remote.Lock()
	defer s.remote.Unlock()
	var generation string
	if p.Device != s.computer.Get().ID {
		if s.remote.ready.State != contract.AdmissionReady || !s.remote.pipe.live() {
			return contract.BlobFound{}, errNoBlob
		}
		err := s.kv.Update(ctx, func(tx *kv.Tx) error {
			d, ok, err := people.Binding(tx, p.Device)
			if err != nil || !ok || d.Legacy || d.Person != p.Person {
				return errNoBlob
			}
			generation = d.Generation
			return nil
		})
		if err != nil {
			return contract.BlobFound{}, errNoBlob
		}
	}
	dir, err := s.blobDir(p.Person, p.Device, generation)
	if err != nil {
		return contract.BlobFound{}, errNoBlob
	}
	path, ok := uploaded(dir, p.Ref)
	if !ok {
		return contract.BlobFound{}, errNoBlob
	}
	return contract.BlobFound{Path: path}, nil
}

func (s *Server) uiBlobPut(ctx context.Context, p contract.BlobPutParams) (contract.BlobPutResult, error) {
	var none contract.BlobPutResult
	l := lineFrom(ctx)
	if l == nil {
		return none, invalidParams("only a client uploads files")
	}
	if !blobIDPattern.MatchString(p.ID) || p.Size <= 0 || p.Size > maxBlobBytes || p.Offset < 0 || len(p.Data) > blobChunk || p.Offset+int64(len(p.Data)) > p.Size {
		return none, invalidParams(fmt.Sprintf("ui.blob.put needs the SHA-256 of a file of at most %d MiB and parts of at most %d KiB", maxBlobBytes>>20, blobChunk>>10))
	}
	dir, err := s.uploadDir(l)
	if err != nil {
		return none, err
	}
	s.uploads.mu.Lock()
	defer s.uploads.mu.Unlock()
	s.tidyBlobsLocked(filepath.Dir(dir))
	done := contract.BlobPutResult{Next: p.Size, Ref: blobPrefix + p.ID}
	if _, ok := uploaded(dir, done.Ref); ok {
		return done, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return none, err
	}
	path := filepath.Join(dir, p.ID)
	next, err := addPart(path+partSuffix, dir, p)
	if err != nil || next < p.Size {
		return contract.BlobPutResult{Next: next}, err
	}
	if err := finishBlob(path, p.ID); err != nil {
		return none, err
	}
	return done, nil
}

func addPart(part, dir string, p contract.BlobPutParams) (int64, error) {
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if info.Size() != p.Offset {
		return info.Size(), nil
	}
	if p.Offset == 0 {
		if err := room(dir, p.Size, time.Now()); err != nil {
			return 0, err
		}
	}
	n, err := f.Write(p.Data)
	if err != nil {
		return 0, errors.Join(err, f.Truncate(info.Size()))
	}
	return info.Size() + int64(n), f.Close()
}

func finishBlob(path, id string) error {
	f, err := os.Open(path + partSuffix)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != id {
		return errors.Join(invalidParams("the file is not the one its id names"), os.Remove(path+partSuffix))
	}
	return os.Rename(path+partSuffix, path)
}

// room refuses a file that does not fit beside those of the last 24 hours, and says when enough of them are too old to count.
func room(dir string, size int64, now time.Time) error {
	entries, _ := os.ReadDir(dir)
	var files []fs.FileInfo
	left := maxBlobsBytes - size
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) < blobLife {
			files = append(files, info)
			left -= info.Size()
		}
	}
	if left >= 0 {
		return nil
	}
	slices.SortFunc(files, func(a, b fs.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	wait := blobLife
	for _, f := range files {
		if left += f.Size(); left >= 0 {
			wait -= now.Sub(f.ModTime())
			break
		}
	}
	hours := "1 hour"
	if n := int(math.Ceil(wait.Hours())); n > 1 {
		hours = strconv.Itoa(n) + " hours"
	}
	return fmt.Errorf("%w: %d MiB of attachments in 24 hours is the limit. Try again in about %s.", ErrRateLimited, maxBlobsBytes>>20, hours)
}

func (s *Server) tidyBlobsLocked(root string) {
	if time.Since(s.uploads.tidied) < blobTidy {
		return
	}
	s.uploads.tidied = time.Now()
	old, _ := filepath.Glob(filepath.Join(root, "*", "*"))
	for _, path := range old {
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) >= blobLife {
			if err := os.Remove(path); err != nil {
				s.logger.Warn("remove an old upload", "err", err)
			}
		}
	}
}

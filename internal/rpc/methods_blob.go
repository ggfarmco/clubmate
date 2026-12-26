package rpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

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
	sub, err := subscriptionsFrom(ctx).live(p.Sub)
	if err != nil {
		return none, err
	}
	if p.Offset < 0 || !strings.HasPrefix(p.Ref, blobPrefix) {
		return none, invalidParams("ui.blob needs a ref blob:<id> and an offset from 0")
	}
	by := lineFrom(ctx).who()
	if path, ok := s.uploaded(by.Person, by.Device, p.Ref); ok {
		return readChunk(path, "", p.Offset)
	}
	var found pubsdui.ViewBlobFound
	if err := askPlugin(ctx, u, sub.Plugin(), pubsdui.MethodViewBlob, pubsdui.ViewBlob{View: sub.View(), Ref: p.Ref}, &found); err != nil {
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

func (s *Server) blobDir(person, device string) (string, error) {
	if s.dirs == nil {
		return "", errors.New("no folder for uploaded files")
	}
	sum := sha256.Sum256([]byte(person + "\x00" + device))
	return filepath.Join(s.dirs.State, "blobs", hex.EncodeToString(sum[:16])), nil
}

func (s *Server) uploaded(person, device, ref string) (string, bool) {
	id := strings.TrimPrefix(ref, blobPrefix)
	dir, err := s.blobDir(person, device)
	if err != nil || !blobIDPattern.MatchString(id) {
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
	path, ok := s.uploaded(p.Person, p.Device, p.Ref)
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
	by := l.who()
	dir, err := s.blobDir(by.Person, by.Device)
	if err != nil {
		return none, err
	}
	s.uploads.mu.Lock()
	defer s.uploads.mu.Unlock()
	s.tidyBlobsLocked(filepath.Dir(dir))
	done := contract.BlobPutResult{Next: p.Size, Ref: blobPrefix + p.ID}
	if _, ok := s.uploaded(by.Person, by.Device, done.Ref); ok {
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
	if p.Offset == 0 && sizeOf(dir)+p.Size > maxBlobsBytes {
		return 0, fmt.Errorf("%w: too many files wait; send them first or try again tomorrow", ErrRateLimited)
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

func sizeOf(dir string) int64 {
	var total int64
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			total += info.Size()
		}
	}
	return total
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

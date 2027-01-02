package docthreads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"clubmate/pkg/files"
)

const (
	maxBlocks = 5000
	maxSign   = 64
)

// Marks are the signs of the blocks of one version, in their order.
type Marks struct {
	Sum    string   `json:"sum"`
	Blocks []string `json:"blocks"`
}

func (m Marks) check() error {
	if !sumPattern.MatchString(m.Sum) {
		return errors.New("sum must be a SHA-256 in hex")
	}
	if len(m.Blocks) > maxBlocks {
		return &Refusal{Code: RefuseTooLarge, Words: wordsReviewed}
	}
	for _, sign := range m.Blocks {
		if sign == "" || len(sign) > maxSign {
			return errors.New("blocks are signs of up to 64 characters")
		}
	}
	return nil
}

// Review keeps which blocks of a document a person read. The last press counts, also for an older version.
func (s *Service) Review(ctx context.Context, workspace, by, path string, m Marks) error {
	if err := m.check(); err != nil {
		return err
	}
	if err := s.open(ctx, workspace); err != nil {
		return err
	}
	if err := s.keepReviewed(ctx, workspace, readKey(by, path), m); err != nil {
		return err
	}
	s.ports.Changed(ctx, workspace, path)
	return nil
}

// readKey is one person and one document. A landing that moves the file does not change it.
func readKey(by, path string) string {
	repo, rel := repoOf(path)
	if rel == "" {
		rel = path
	}
	sum := sha256.Sum256([]byte(by + "\x00" + repo + "\x00" + rel))
	return hex.EncodeToString(sum[:])
}

func (s *Service) keepReviewed(ctx context.Context, workspace, key string, m Marks) error {
	s.keptMu.Lock()
	defer s.keptMu.Unlock()
	data, err := json.Marshal(m.Blocks)
	if err != nil {
		return err
	}
	// The name has the version, so the mark before keeps its file until the new one is stored.
	dir := filepath.Join(s.ports.Dir, workspace, reviewedDir)
	r := Reviewed{Sum: m.Sum, At: s.ports.Now().UTC(), File: key + "-" + m.Sum + ".json"}
	if err := files.Save(filepath.Join(dir, r.File), data); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	if err := s.ports.Store.StorageSet(ctx, reviewedPrefix+workspace+"/"+key, r); err != nil {
		return err
	}
	s.mu.Lock()
	s.spaces[workspace].kept.reviewed[key] = &ReviewedView{Sum: r.Sum, At: r.At, Blocks: m.Blocks}
	s.mu.Unlock()
	old, err := filepath.Glob(filepath.Join(dir, key+"-*"))
	for _, name := range old {
		if filepath.Base(name) != r.File {
			err = errors.Join(err, os.Remove(name))
		}
	}
	if err != nil {
		s.ports.Log("remove an older read mark", err)
	}
	return nil
}

// reviewedOf is the mark of a person on a document, or nil. It reads the store once.
func (s *Service) reviewedOf(ctx context.Context, workspace, by, path string) (*ReviewedView, error) {
	key := readKey(by, path)
	if v, ok := s.knownReviewed(workspace, key); ok {
		return v, nil
	}
	v, err := s.readReviewed(ctx, workspace, key)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	known := s.spaces[workspace].kept.reviewed
	if now, ok := known[key]; ok {
		// A press came during the read.
		return now, nil
	}
	known[key] = v
	return v, nil
}

func (s *Service) knownReviewed(workspace, key string) (*ReviewedView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.spaces[workspace].kept.reviewed[key]
	return v, ok
}

func (s *Service) readReviewed(ctx context.Context, workspace, key string) (*ReviewedView, error) {
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	var r Reviewed
	if ok, err := s.ports.Store.StorageGet(ctx, reviewedPrefix+workspace+"/"+key, &r); err != nil || !ok {
		return nil, err
	}
	v := &ReviewedView{Sum: r.Sum, At: r.At}
	data, err := os.ReadFile(filepath.Join(s.ports.Dir, workspace, reviewedDir, filepath.Base(r.File)))
	if errors.Is(err, fs.ErrNotExist) {
		// Without its blocks a mark says nothing.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return v, json.Unmarshal(data, &v.Blocks)
}

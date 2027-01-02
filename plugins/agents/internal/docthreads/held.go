package docthreads

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"clubmate/pkg/files"
)

// A copy for a field that nobody sent must not stay for good.
const (
	maxHeld = 20
	heldAge = 7 * 24 * time.Hour
)

func (s *Service) heldFile(workspace, by, sum string) string {
	return filepath.Join(s.ports.Dir, workspace, heldDir, sumOf(by)[:16]+"-"+versionFile(sum))
}

// Hold keeps the version that a person begins to write about, so their words have their place also when the file changes before they go out.
// When the file is another one already, there is nothing to keep.
func (s *Service) Hold(ctx context.Context, workspace, by, path, shown string) error {
	if err := checkSum(shown); err != nil {
		return err
	}
	if err := s.open(ctx, workspace); err != nil {
		return err
	}
	now, err := s.current(ctx, workspace, path)
	if err != nil || now.Sum != shown {
		return err
	}
	if err := files.Save(s.heldFile(workspace, by, shown), []byte(now.Text)); err != nil {
		return err
	}
	s.trimHeld(workspace)
	return nil
}

// trimHeld drops the copies over the limit, the oldest first.
func (s *Service) trimHeld(workspace string) {
	dir := filepath.Join(s.ports.Dir, workspace, heldDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		// Mostly there is none.
		return
	}
	at := make(map[string]time.Time, len(entries))
	var names []string
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			names = append(names, e.Name())
			at[e.Name()] = info.ModTime()
		}
	}
	slices.SortFunc(names, func(a, b string) int { return at[b].Compare(at[a]) })
	for i, name := range names {
		if i < maxHeld && s.ports.Now().Sub(at[name]) < heldAge {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			s.ports.Log("drop an old version for an open field", err)
		}
	}
}

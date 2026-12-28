package reviews

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	diskFloor = 2 * time.Second
	diskCeil  = 10 * time.Second
	diskWait  = 5 * time.Second
	diskShare = 20

	routeNeovim  = "editor-nvim.pane"
	routeSession = "agents.session"
	paramRoot    = "root"
	paramSession = "session"
)

func (s *Service) WatchDisk(ctx context.Context) {
	seen := map[string]uint64{}
	for wait := diskFloor; pluginsdk.Sleep(ctx, wait); {
		started := time.Now()
		s.look(ctx)
		seen = s.checkDisk(ctx, seen)
		wait = min(max(diskFloor, diskShare*time.Since(started)), diskCeil)
	}
}

func (s *Service) checkDisk(ctx context.Context, was map[string]uint64) map[string]uint64 {
	now := map[string]uint64{}
	for _, r := range s.records.list() {
		if r.state != shown || r.rec.Head != "" || !s.onNeovimScreen(r.rec) {
			continue
		}
		state, err := diskState(ctx, r.rec.Worktree)
		if err == nil && state != was[r.rec.ID] {
			err = s.ports.Linked.Reload(ctx, r.rec.Workspace, r.rec.Worktree)
			s.countLater(r.rec.ID)
		}
		if err != nil {
			logError("look for changed files in "+r.rec.Worktree, err)
			continue
		}
		now[r.rec.ID] = state
	}
	return now
}

func (s *Service) onNeovimScreen(rec Record) bool {
	link, ok := s.ports.Linked.At(rec.ShownBy)
	if !ok || link.Active.Review != rec.ID {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.onScreen, func(at contract.ClientScreen) bool {
		return at.Workspace == rec.Workspace && at.Route == routeNeovim && slices.Contains(link.Roots, at.Params[paramRoot])
	})
}

func diskState(ctx context.Context, worktree string) (uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, diskWait)
	defer cancel()
	out, err := gitrepo.Inert(ctx, worktree, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames", "--ignore-submodules=all")
	if err != nil {
		return 0, err
	}
	sum := fnv.New64a()
	for row := range strings.SplitSeq(string(out), "\x00") {
		if len(row) < 4 {
			continue
		}
		var size, at int64
		if info, err := os.Lstat(filepath.Join(worktree, row[3:])); err == nil {
			size, at = info.Size(), info.ModTime().UnixNano()
		}
		fmt.Fprintln(sum, row, size, at)
	}
	return sum.Sum64(), nil
}

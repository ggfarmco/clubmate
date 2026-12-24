package main

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/docext"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/gitrepo"
)

const (
	papersFresh   = time.Minute
	papersTimeout = time.Minute
	folderDepth   = 2
)

type papers struct {
	mu  sync.Mutex
	all map[string]*boardPapers
}

type boardPapers struct {
	at      time.Time
	busy    bool
	again   bool
	known   bool
	reasons map[string]string
	folders []paperFolder
}

type paperFolder struct {
	Label string
	place string
	Dirs  []string
	Docs  int
}

func newPapers() *papers { return &papers{all: map[string]*boardPapers{}} }

func (p *papers) of(ws, board string) (boardPapers, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	got := p.all[boardRef(ws, board)]
	if got == nil || !got.known {
		return boardPapers{}, false
	}
	return *got, true
}

func (b boardPapers) count(why string) int {
	n := 0
	for _, r := range b.reasons {
		if r == why {
			n++
		}
	}
	return n
}

func (a *app) countPapers(ws, board string, now bool) {
	if a.pl == nil || a.pl.bg.Err() != nil {
		return
	}
	if _, ok := a.store.board(ws, board); !ok {
		return
	}
	p := a.papers
	p.mu.Lock()
	key := boardRef(ws, board)
	got := p.all[key]
	if got == nil {
		got = &boardPapers{}
		p.all[key] = got
	}
	if got.busy {
		got.again = got.again || now
		p.mu.Unlock()
		return
	}
	if !now && got.known && a.now().Sub(got.at) < papersFresh {
		p.mu.Unlock()
		return
	}
	got.busy = true
	p.mu.Unlock()
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		ctx, cancel := context.WithTimeout(a.pl.bg, papersTimeout)
		defer cancel()
		reasons, err := a.readPapers(ctx, ws, board)
		p.mu.Lock()
		again := got.again
		got.busy, got.again = false, false
		if err == nil {
			got.known, got.at = true, a.now()
			got.reasons, got.folders = reasons, ignoredFolders(reasons)
		}
		p.mu.Unlock()
		if err != nil {
			logUI("count the documents of "+board, err)
			return
		}
		a.touch(ws, "", board)
		if again {
			a.countPapers(ws, board, true)
		}
	}()
}

func (a *app) readPapers(ctx context.Context, ws, board string) (map[string]string, error) {
	b, ok := a.store.board(ws, board)
	if !ok {
		return nil, errBoardNotFound
	}
	sh, _ := a.store.share(ws, board)
	reasons := map[string]string{}
	var ask []string
	var copies []dossier.Version
	for _, c := range a.store.cards(ws, board) {
		if err := a.tl.load(ctx, ws, c.ID); err != nil {
			return nil, err
		}
		roots := a.docRoots(ctx, ws, c.ID)
		for _, s := range b.Steps {
			for _, d := range a.stepDocs(ctx, ws, c, s.ID) {
				if _, seen := reasons[d.Path]; seen || d.copied.ID != "" {
					continue
				}
				reasons[d.Path] = refusedDoc(d.Path, docext.MaxBytes, roots, sh)
				if reasons[d.Path] == "" {
					ask = append(ask, d.Path)
				}
			}
		}
		copies = append(copies, newestOf(a.dossierOf(ws, c.ID))...)
	}
	maps.Copy(reasons, ignoredBy(ctx, ask, sh.Folders))
	judge := judgeCopies(ctx, sh, copies)
	for _, v := range copies {
		if _, seen := reasons[v.Origin.Path]; !seen {
			reasons[v.Origin.Path] = judge.copy(v)
		}
	}
	return reasons, ctx.Err()
}

func ignoredFolders(reasons map[string]string) []paperFolder {
	docs := map[string]int{}
	var dirs []string
	for _, path := range slices.Sorted(maps.Keys(reasons)) {
		if reasons[path] != notIgnored && reasons[path] != notStopped {
			continue
		}
		if dir, ok := folderOf(path); ok {
			docs[dir]++
			dirs = append(dirs, dir)
		}
	}
	out := groupFolders(slices.Compact(slices.Sorted(slices.Values(dirs))))
	for i := range out {
		for _, dir := range out[i].Dirs {
			out[i].Docs += docs[dir]
		}
	}
	slices.SortStableFunc(out, func(x, y paperFolder) int { return y.Docs - x.Docs })
	return out
}

func folderOf(path string) (string, bool) {
	root, ok := gitrepo.RepoRoot(filepath.Dir(path))
	if !ok {
		return "", false
	}
	rel, err := filepath.Rel(root, filepath.Dir(path))
	if err != nil || rel == "." || strings.HasPrefix(rel, treesDir) {
		return "", false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	return filepath.Join(append([]string{root}, parts[:min(folderDepth, len(parts))]...)...), true
}

func groupFolders(dirs []string) []paperFolder {
	var out []paperFolder
	names := map[string]int{}
	for _, dir := range dirs {
		place, label := folderPlace(dir)
		i := slices.IndexFunc(out, func(f paperFolder) bool { return f.place == place })
		if i < 0 {
			names[label]++
			out = append(out, paperFolder{Label: label, place: place})
			i = len(out) - 1
		}
		out[i].Dirs = append(out[i].Dirs, dir)
	}
	for i, f := range out {
		if names[f.Label] > 1 {
			out[i].Label = f.place
		}
	}
	return out
}

func folderPlace(dir string) (place, label string) {
	root, ok := gitrepo.RepoRoot(dir)
	if !ok {
		return dir, dir
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return dir, dir
	}
	home := gitrepo.MainRoot(root)
	return filepath.Join(home, rel), filepath.Join(filepath.Base(home), rel)
}

func folderNamed(folders []paperFolder, dir string) (paperFolder, bool) {
	i := slices.IndexFunc(folders, func(f paperFolder) bool { return slices.Contains(f.Dirs, dir) })
	if i < 0 {
		return paperFolder{}, false
	}
	return folders[i], true
}

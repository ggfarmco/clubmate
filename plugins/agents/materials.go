package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/docext"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
)

var (
	errMaterialGone = errors.New(messageGone)

	docTools = []string{"docs_open", "docs_present"}
)

type materialArgs struct {
	Session string `json:"session"`
	ID      string `json:"id"`
}

type materialsReply struct {
	Items []material `json:"items"`
}

func (a *app) materialsCommand(_ context.Context, cmd pluginsdk.CommandRun, args sessionArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	return materialsReply{Items: materialsOf(s.materialFacts().withFiles())}, nil
}

func (a *app) materialOpenCommand(ctx context.Context, cmd pluginsdk.CommandRun, args materialArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	items := materialsOf(s.materialFacts().withFiles())
	i := slices.IndexFunc(items, func(m material) bool { return m.ID == args.ID })
	if i < 0 || items[i].entry == nil {
		return nil, errMaterialGone
	}
	if cmd.Viewer != "" {
		return nil, nil
	}
	a.anchorEntry(cmd.WorkspaceID, s, items[i].entry)
	return nil, a.reveal(ctx, cmd.WorkspaceID, args.Session, a.openSession)
}

func (s *session) materialFacts() materialFacts {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := materialFacts{turns: map[int][]*entry{}, present: map[string]bool{}}
	s.readColdLocked(func() {
		f.rec = s.rec
		for turn, docs := range s.presented {
			f.turns[turn] = nil
			for _, d := range docs {
				f.shown = append(f.shown, shownDoc{presentedDoc: d, turn: turn})
			}
		}
		for _, d := range keptDocs(s.rec) {
			f.turns[d.Turn] = nil
		}
		for _, en := range s.entries {
			f.present[entryKey(en)] = true
			_, shows := f.turns[en.Turn]
			if en.Kind != entryElicitation && !shows {
				continue
			}
			c := *en
			if shows {
				f.turns[en.Turn] = append(f.turns[en.Turn], &c)
			}
			if en.Kind == entryElicitation {
				f.asked = append(f.asked, &c)
			}
			if showsDoc(en) {
				f.calls = append(f.calls, docCall{path: callPath(en, s.rec.Worktree), turn: en.Turn, row: &c})
			}
		}
		for _, sub := range s.subagents {
			for _, en := range sub.entries {
				if row := sub.row(); row != nil && showsDoc(en) {
					c := *row
					f.calls = append(f.calls, docCall{path: callPath(en, s.rec.Worktree), turn: en.Turn, inner: true, row: &c})
				}
			}
		}
		for _, en := range s.opens {
			c := *en
			f.opens = append(f.opens, &c)
		}
		f.docs = s.askDocs.Clones()
	})
	return f
}

func (f materialFacts) withFiles() materialFacts {
	f.files, f.found = map[string]string{}, map[string]foundDoc{}
	if f.rec.Worktree != "" {
		f.tree = gitrepo.Canonical(f.rec.Worktree)
	}
	f.waits = waitingDocs(f.rec)
	titles := map[string]string{}
	add := func(path, title string) {
		file := f.realFile(path)
		titles[file] = cmp.Or(titles[file], title)
	}
	for _, d := range f.waits {
		add(d.Path, d.Title)
	}
	for _, d := range f.shown {
		add(d.Path, d.Title)
	}
	for file, title := range titles {
		read, ok := f.readable(file)
		if title == "" {
			title = docext.Title(read)
		}
		f.found[file] = foundDoc{gone: !ok, title: title}
	}
	for _, entries := range f.turns {
		for _, en := range entries {
			for _, path := range en.DocLinks {
				f.realFile(path)
			}
		}
	}
	for _, c := range f.calls {
		f.realFile(c.path)
	}
	return f
}

func (f materialFacts) realFile(path string) string {
	file, known := f.files[path]
	if !known {
		file = docFile(path)
		f.files[path] = file
	}
	return file
}

func (f materialFacts) readable(file string) (string, bool) {
	if files.IsFile(file) {
		return file, true
	}
	if rel, ok := f.inTree(file); ok && f.rec.RepoPath != "" {
		if landed := filepath.Join(f.rec.RepoPath, rel); files.IsFile(landed) {
			return landed, true
		}
	}
	return file, false
}

func waitingDocs(rec record) []gatedDoc {
	seen := map[string]bool{}
	return slices.DeleteFunc(keptDocs(rec), func(d gatedDoc) bool {
		file := docFile(d.Path)
		again := seen[file]
		seen[file] = true
		return again
	})
}

func callPath(en *entry, root string) string {
	var in struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(en.Tool["rawInput"], &in) != nil || in.Path == "" || filepath.IsAbs(in.Path) {
		return in.Path
	}
	return filepath.Join(root, in.Path)
}

func showsDoc(en *entry) bool {
	if en.Kind != entryTool {
		return false
	}
	var name, title string
	_ = json.Unmarshal(en.Tool["name"], &name)
	_ = json.Unmarshal(en.Tool["title"], &title)
	return slices.ContainsFunc(docTools, func(tool string) bool {
		return strings.HasSuffix(en.toolName, tool) || strings.HasSuffix(name, tool) || strings.HasSuffix(title, tool)
	})
}

func headerMaterials(rec record) *sdui.HeaderMaterials {
	return &sdui.HeaderMaterials{Session: rec.ID, Waiting: len(waitingDocs(rec)) + len(rec.AskDocs)}
}

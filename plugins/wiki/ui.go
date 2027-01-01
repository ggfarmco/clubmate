package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/wikiroot"
)

const (
	sectionID    = "wiki"
	searchLimit  = 50
	pollInterval = 3 * time.Second
	untitled     = "untitled"
	maxVersions  = 8
)

var (
	errNotForAgents   = errors.New("not for agents: use the wiki.* commands")
	errRevealUser     = errors.New("only the user opens a page in Clubmate: read it with wiki_read")
	errNotInWorkspace = errors.New("not in workspace")
	errNoPage         = errors.New("name the page: <project>/<page>")
	errNoChange       = errors.New("name an older change of the page to restore")
	errNoTime         = errors.New("name the time of the page that was shown: at")
)

type versionKey struct {
	dir, page, rev string
}

type pageVersion struct {
	diff  string
	src   []byte
	found bool
}

func (r recentRow) id() string {
	return pageID(r.Project, r.Page.Path)
}

func (s *Store) path(page string) string {
	return filepath.Join(s.p.Dir, filepath.FromSlash(page))
}

func (w *wiki) projects(ctx context.Context, ws contract.Workspace) []wikiroot.Project {
	var out []wikiroot.Project
	for _, f := range ws.Folders {
		p, ok, err := wikiroot.Find(ctx, f.Path)
		if err != nil {
			logError("wiki of "+f.Path, err)
			continue
		}
		if ok && !slices.ContainsFunc(out, func(q wikiroot.Project) bool { return q.Dir == p.Dir }) {
			out = append(out, p)
		}
	}
	return out
}

func newest(rows []recentRow) (recentRow, bool) {
	var report *recentRow
	for _, r := range rows {
		switch {
		case r.Page.Shadow:
		case !r.Page.Report:
			return r, true
		case report == nil:
			report = &r
		}
	}
	if report == nil {
		return recentRow{}, false
	}
	return *report, true
}

func projectPages(projects []projectView, name string) []Page {
	for _, p := range projects {
		if p.Name == name {
			return p.Pages
		}
	}
	return nil
}

func (w *wiki) pageData(ctx context.Context, l library, id string) (pageScreenData, *Store, error) {
	row, s, ok := l.page(id)
	if !ok {
		return pageScreenData{}, nil, pluginsdk.ErrGone
	}
	_, isIndex := indexFolder(row.Page.Path, projectPages(l.listed, row.Project))
	row.Page.By = w.shown(ctx, l.ws.ID, row.Page.By)
	d := pageScreenData{ID: id, Project: row.Project, Page: row.Page, Now: w.now(), Path: s.path(row.Page.Path), Index: isIndex, Reader: readerOf(ctx)}
	editors := w.editors.State()
	d.Edit, _ = editors.FileLabel("Edit in")
	d.EditTip = editors.FileHint("Edit in")
	d.Cards = w.cardsFor(ctx, l.ws.ID).OnPage(id)
	return d, s, nil
}

func (w *wiki) pageBody(ctx context.Context, l library, s *Store, d *pageScreenData, find string) {
	page := d.Page
	src, err := s.readFile(page.Path)
	if err != nil {
		logError("read "+page.Path, err)
		d.HTML = "<p>" + html.EscapeString(err.Error()) + "</p>"
		return
	}
	if docext.IsArtifact(page.Path) {
		d.HTML, d.Artifact = docrender.Artifact(src, d.Path).HTML, true
		return
	}
	numbers := w.cardsFor(ctx, l.ws.ID).Targets(string(src), docrender.BareText, nil)
	image := func(_ string, data []byte) string { return docrender.BlobRef(data) }
	body := dropTitle(docrender.Render(src, docrender.Options{Path: d.Path, Allowed: scope(ctx, l.ws, l.projects), Numbers: numbers, Image: image}).HTML, page.Title)
	if marked, ok := markMatches(body, find, matchAnchor); ok {
		body, d.Anchor = marked, matchAnchor
	}
	d.HTML = body
	if docext.Kind(page.Path) != docext.KindMarkdown {
		return
	}
	pages := projectPages(l.listed, d.Project)
	m := w.margin(ctx, l.ws.ID, s, *d, pages)
	if folder, isIndex := indexFolder(page.Path, pages); isIndex {
		m.Folder = folderEntries(s.p.Dir, folder, page.Path, pages)
	}
	d.HTML = margin(m) + body
	linked := m.Linked
	m.Linked = nil
	d.DeskHTML = pageHead(page, d.Now) + margin(m) + body + linkedRows(linked, w.tasksOn(taskKey{l.ws.ID, nameOf(l.listed, d.ID)}))
}

func rev(b []byte) int {
	return int(crc32.ChecksumIEEE(b) & 0x7fffffff)
}

func (w *wiki) margin(ctx context.Context, workspaceID string, s *Store, m pageScreenData, pages []Page) marginData {
	page := m.Page
	changes, err := s.History(ctx, page.Path, marginChanges)
	logError("history "+page.Path, err)
	total, err := s.Count(ctx, page.Path)
	logError("count "+page.Path, err)
	d := marginData{Path: m.Path, Page: page, Outline: headings(m.HTML), Cards: m.Cards, Changes: w.shownChanges(ctx, workspaceID, changes), Total: max(total, len(changes)), Now: w.now()}
	for _, l := range w.linkedFrom(s, pages, page.Path) {
		d.Linked = append(d.Linked, linkedPage{Title: l.Title, Path: s.path(l.Path), Shadow: l.Shadow})
	}
	return d
}

func (w *wiki) historyData(ctx context.Context, workspaceID string, s *Store, page, change string) (historyScreenData, error) {
	changes, err := s.HistoryStats(ctx, page, historyLimit)
	if err != nil {
		return historyScreenData{}, err
	}
	d := historyScreenData{Changes: w.shownChanges(ctx, workspaceID, changes)}
	d.Total, err = s.Count(ctx, page)
	logError("count "+page, err)
	if len(changes) == 0 {
		return d, nil
	}
	i := 0
	if change != "" {
		if i = slices.IndexFunc(changes, func(c Change) bool { return c.Rev == change }); i < 0 {
			return historyScreenData{}, pluginsdk.ErrGone
		}
	}
	c := changes[i]
	d.Change = c.Rev
	v := w.version(ctx, s, page, c.Rev)
	var after []string
	if v.found {
		after = strings.Split(string(v.src), "\n")
		d.CanRestore = i > 0
	}
	d.Diff = diffHTML(c, c.At.Local().Format(timeLayout), v.diff, after)
	return d, nil
}

func (w *wiki) version(ctx context.Context, s *Store, page, rev string) pageVersion {
	k := versionKey{dir: s.p.Dir, page: page, rev: rev}
	w.versionsMu.Lock()
	v, ok := w.versions[k]
	w.versionsMu.Unlock()
	if ok {
		return v
	}
	diff, err := s.Diff(ctx, page, rev)
	logError("diff "+page, err)
	src, verr := s.Version(ctx, page, rev)
	v = pageVersion{diff: diff, src: src, found: verr == nil}
	if err != nil || verr != nil && !errors.Is(verr, errNotFound) || ctx.Err() != nil {
		return v
	}
	w.versionsMu.Lock()
	defer w.versionsMu.Unlock()
	if len(w.versions) >= maxVersions {
		clear(w.versions)
	}
	w.versions[k] = v
	return v
}

func scope(ctx context.Context, ws contract.Workspace, projects []wikiroot.Project) func(string) bool {
	var roots []string
	for _, p := range projects {
		roots = append(roots, gitrepo.Canonical(p.Dir))
	}
	for _, f := range ws.Folders {
		roots = append(roots, gitrepo.InEveryWorktree(ctx, f.Path)...)
	}
	return func(path string) bool {
		path = gitrepo.Canonical(filepath.Clean(path))
		return slices.ContainsFunc(roots, func(root string) bool { return gitrepo.Within(path, root) })
	}
}

func inScope(path string, allowed func(string) bool) (string, bool) {
	abs := gitrepo.Canonical(filepath.Clean(path))
	return abs, filepath.IsAbs(path) && allowed(abs)
}

func (w *wiki) storeOf(projects []wikiroot.Project, id string) (*Store, string, error) {
	name, page, _ := splitID(id)
	page, err := cleanPage(page)
	at := slices.IndexFunc(projects, func(p wikiroot.Project) bool { return p.Name == name })
	if err != nil || at < 0 {
		return nil, "", errNotFound
	}
	return Open(projects[at], w.now), page, nil
}

func (w *wiki) editPage(ctx context.Context, ev pluginsdk.UIEvent, s *Store, page string) (sdui.Result, error) {
	if report, err := s.IsReport(page); err != nil || report {
		return sdui.Result{}, cmp.Or(err, errReport)
	}
	return w.openEditor(ctx, ev, editorapi.OpenArgs{Path: s.path(page), Focus: true})
}

func copyPath(ctx context.Context, ev pluginsdk.UIEvent, s *Store, page string) (sdui.Result, error) {
	if !ev.IsOwnerHere() {
		return sdui.Result{Value: map[string]string{"copy": s.path(page)}}, nil
	}
	return sdui.Result{}, runTool(ctx, s.path(page), "/usr/bin/pbcopy")
}

func showInFinder(ctx context.Context, _ pluginsdk.UIEvent, s *Store, page string) (sdui.Result, error) {
	return sdui.Result{}, runTool(ctx, "", "/usr/bin/open", "-R", s.path(page))
}

func (w *wiki) deletePage(ctx context.Context, ev pluginsdk.UIEvent, s *Store, page string) (sdui.Result, error) {
	if err := s.Delete(ctx, page, writer(ctx)); err != nil {
		return sdui.Result{}, err
	}
	w.changed(ctx, ev.WorkspaceID, page)
	if ev.Route == routeList {
		return sdui.Result{}, nil
	}
	return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
}

func (w *wiki) restorePage(ctx context.Context, ev pluginsdk.UIEvent, s *Store, page string) (sdui.Result, error) {
	named := struct {
		Change string `json:"change"`
	}{ev.Params["change"]}
	_ = json.Unmarshal(ev.Value, &named)
	if named.Change == "" {
		return sdui.Result{}, errNoChange
	}
	changes, err := s.History(ctx, page, historyLimit)
	if err != nil {
		return sdui.Result{}, err
	}
	i := slices.IndexFunc(changes, func(c Change) bool { return c.Rev == named.Change })
	if i <= 0 {
		return sdui.Result{}, errNoChange
	}
	if _, err := s.Restore(ctx, page, named.Change, writer(ctx), "restored the version of "+changes[i].At.Local().Format(timeLayout)); err != nil {
		return sdui.Result{}, err
	}
	w.changed(ctx, ev.WorkspaceID, page)
	return sdui.Result{Nav: &sdui.Nav{Replace: &sdui.NavTarget{Route: routeHistory, Params: sdui.Params{"page": pageID(s.p.Name, page)}}}}, nil
}

func (w *wiki) newPage(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !ev.IsOwnerHere() {
		return sdui.Result{}, errNotForAgents
	}
	c, err := w.who(ctx, pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID})
	if err != nil {
		return sdui.Result{}, err
	}
	p, err := wikiroot.Ensure(ctx, c.folder)
	if err != nil {
		return sdui.Result{}, err
	}
	s, page := Open(p, w.now), untitled+".md"
	for i := 2; ; i++ {
		if _, err := os.Lstat(s.path(page)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		page = untitled + "-" + strconv.Itoa(i) + ".md"
	}
	if _, err := s.Write(ctx, WriteReq{Page: page, Content: "# Untitled\n", Summary: "created", By: c.by, Worktree: c.folder}); err != nil {
		return sdui.Result{}, err
	}
	w.changed(ctx, ev.WorkspaceID, page)
	out := push(routePage, sdui.Params{"page": pageID(p.Name, page)})
	if w.editors.State().Open != nil {
		opened, err := w.openEditor(ctx, ev, editorapi.OpenArgs{Path: s.path(page), Focus: true})
		logError("open the new page", err)
		out.Value = opened.Value
	}
	return out, nil
}

func locate(projects []wikiroot.Project, abs string) (wikiroot.Project, string, bool) {
	for _, p := range projects {
		dir := gitrepo.Canonical(p.Dir)
		if rel, err := filepath.Rel(dir, abs); err == nil && gitrepo.Within(abs, dir) {
			if page, err := cleanPage(filepath.ToSlash(rel)); err == nil {
				return p, page, true
			}
		}
	}
	return wikiroot.Project{}, "", false
}

func (w *wiki) poll(ctx context.Context) {
	t := time.NewTicker(pollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.pollOnce(ctx)
		}
	}
}

func (w *wiki) pollOnce(ctx context.Context) {
	places, err := w.h.ClientScreens(ctx, "")
	logError("read the open screens", err)
	looked := map[string]bool{}
	for _, at := range places {
		if strings.HasPrefix(at.Route, sectionID+".") && !looked[at.Workspace] {
			looked[at.Workspace] = true
			if !w.sweep(ctx, at.Workspace) {
				w.redraw(ctx, at.Workspace, routeList, routePage)
			}
		}
	}
}

func (w *wiki) sweep(ctx context.Context, workspaceID string) bool {
	ws, err := w.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return false
	}
	dirty := false
	for _, p := range w.projects(ctx, ws) {
		sig := signature(p.Dir)
		w.mu.Lock()
		prev, seen := w.sigs[p.Dir]
		w.sigs[p.Dir] = sig
		w.mu.Unlock()
		if !seen || prev == sig {
			continue
		}
		swept, err := Open(p, w.now).Sweep(ctx)
		logError("sweep "+p.Dir, err)
		w.mu.Lock()
		w.sigs[p.Dir] = signature(p.Dir)
		w.mu.Unlock()
		w.changed(ctx, workspaceID, swept...)
		dirty = true
	}
	return dirty
}

func signature(dir string) string {
	h := sha256.New()
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			fmt.Fprintf(h, "%s\x00%d\x00%d\n", path, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return string(h.Sum(nil))
}

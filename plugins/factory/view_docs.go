package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/docext"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
)

const (
	actionOpenDoc = "openDoc"
	keyOpenDoc    = "v"

	docsSuffix   = "/docs"
	maxShownDocs = 6

	docOpenTimeout = 8 * time.Second
	docDirsTimeout = 2 * time.Second
)

var (
	errUserOnlyDoc = errors.New("only the user opens a card's document")
	errDocOnMac    = errors.New("this version of the app cannot open it here: open the document on the Mac")
	errNoDoc       = errors.New("no document to open")

	docMention = regexp.MustCompile("`([^`\\n]+)`|\\]\\(([^)\\n]+)\\)|([^\\s`\"'<>()\\[\\]«»|,;]+\\.(?i:html?|md|markdown|mmd))\\b")
)

type shownDoc struct {
	Path   string
	Title  string
	Rel    string
	Closed bool
}

func mentionedDocs(text string) []string {
	var out []string
	for _, m := range docMention.FindAllStringSubmatch(text, -1) {
		path, _, _ := strings.Cut(m[1]+m[2]+m[3], "#")
		if filepath.IsAbs(path) && docext.Kind(path) != "" {
			out = append(out, path)
		}
	}
	return out
}

func (a *app) docRoots(ctx context.Context, ws, card string) []string {
	var roots []string
	if a.reviewTree != nil {
		if tree, ok := a.reviewTree(card); ok {
			roots = append(roots, gitrepo.Canonical(tree))
		}
	}
	if a.docDirs != nil {
		callCtx, cancel := context.WithTimeout(ctx, docDirsTimeout)
		defer cancel()
		for _, dir := range a.docDirs(callCtx, ws) {
			roots = append(roots, gitrepo.Canonical(dir))
		}
	}
	return roots
}

func hostDocDirs(h *pluginsdk.Host) func(context.Context, string) []string {
	return func(ctx context.Context, ws string) []string {
		w, err := h.GetWorkspace(ctx, ws)
		if err != nil {
			return nil
		}
		var dirs []string
		for _, f := range w.Folders {
			dirs = append(dirs, f.Path)
			if root := f.Root(); root != f.Path {
				dirs = append(dirs, root)
			}
		}
		return dirs
	}
}

func pageKeyLine(line string, page sdui.Node, id string) string {
	if kind, _ := pageOf(id); kind == kindJournal && hasNode(page, pageKey(id)+pathsSuffix) {
		if strings.Contains(line, "⌘N") {
			return historyKeyLine(line)
		}
		return strings.Replace(line, " posts", " posts · H history", 1)
	}
	if !opensDoc(page, id+docsSuffix) {
		return line
	}
	return strings.Replace(line, "Esc back", "V open document · Esc back", 1)
}

func opensDoc(n sdui.Node, id string) bool {
	if n.ID == id {
		items, _ := n.Props["items"].([]sdui.Item)
		return slices.ContainsFunc(items, func(it sdui.Item) bool { return !it.Disabled })
	}
	return slices.ContainsFunc(n.Children, func(c sdui.Node) bool { return opensDoc(c, id) })
}

func hasNode(n sdui.Node, id string) bool {
	return n.ID == id || slices.ContainsFunc(n.Children, func(c sdui.Node) bool { return hasNode(c, id) })
}

func findDoc(path string, roots []string) (shownDoc, bool) {
	tries := []string{path}
	if !filepath.IsAbs(path) {
		tries = tries[:0]
		for _, root := range roots {
			tries = append(tries, filepath.Join(root, path))
		}
	}
	for _, try := range tries {
		real := gitrepo.Canonical(filepath.Clean(try))
		i := slices.IndexFunc(roots, func(root string) bool { return gitrepo.Within(real, root) })
		if i < 0 || docext.Kind(real) == "" {
			continue
		}
		if info, err := os.Stat(real); err != nil || !info.Mode().IsRegular() {
			continue
		}
		rel, err := filepath.Rel(roots[i], real)
		if err != nil {
			rel = real
		}
		return shownDoc{Path: real, Title: docext.Title(real), Rel: rel}, true
	}
	return shownDoc{}, false
}

func (a *app) stepDocs(ctx context.Context, ws string, c Card, step string) []shownDoc {
	if a.guest != nil {
		return a.guest.shown(c.ID, step)
	}
	roots := a.docRoots(ctx, ws, c.ID)
	if len(roots) == 0 {
		return nil
	}
	var out []shownDoc
	add := func(path, title string) {
		d, ok := findDoc(path, roots)
		if !ok || len(out) == maxShownDocs || slices.ContainsFunc(out, func(have shownDoc) bool { return have.Path == d.Path }) {
			return
		}
		if title != "" {
			d.Title = title
		}
		out = append(out, d)
	}
	entries := slices.DeleteFunc(slices.Clone(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))), func(e Entry) bool {
		return e.Kind == entryPost && !e.teamResult()
	})
	if note, ok := stepNoteOf(entries, step); ok {
		from := cmp.Or(note.From, step)
		for _, e := range slices.Backward(entries) {
			if e.Kind != entryPost || e.Step != from {
				continue
			}
			for _, path := range mentionedDocs(e.Text) {
				add(path, "")
			}
			if len(out) > 0 {
				break
			}
		}
	}
	for _, at := range c.Attachments {
		add(at.Path, at.Title)
	}
	return out
}

func docsNode(id string, docs []shownDoc) sdui.Node {
	rows := make([]sdui.Item, 0, len(docs))
	for _, d := range docs {
		icon := "doc.richtext"
		if d.Closed {
			icon = "lock"
		}
		rows = append(rows, sdui.Item{ID: d.Path, Label: d.Title, Caption: d.Rel, Icon: icon, Disabled: d.Closed})
	}
	return section(sdui.StrongText("Documents"), sdui.WithAction(sdui.List(id+docsSuffix, rows, ""), actionOpenDoc))
}

func (a *app) openDoc(ctx context.Context, ev pluginsdk.UIEvent, path string, mac bool) error {
	switch {
	case ev.Agent || ev.Caller != "":
		return errUserOnlyDoc
	case !mac:
		return errDocOnMac
	case path == "":
		return errNoDoc
	case a.guest != nil:
		return a.openPaper(ctx, ev, path)
	}
	callCtx, cancel := context.WithTimeout(ctx, docOpenTimeout)
	defer cancel()
	return a.host.RunCommand(callCtx, cmdid.DocsOpen, ev.WorkspaceID, map[string]string{"path": path}, nil)
}

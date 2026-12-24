package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

const noPaperPrefix = "not:"

var errPaperGone = errors.New("this document is not on the board any more")

type sharedPaper struct {
	boardwire.Doc
	Tree string
}

func papersOf(docs []boardwire.Doc) []sharedPaper {
	out := make([]sharedPaper, 0, min(len(docs), maxShownDocs))
	for _, d := range docs[:min(len(docs), maxShownDocs)] {
		out = append(out, paperOf(d))
	}
	return out
}

func paperOf(d boardwire.Doc) sharedPaper {
	p := sharedPaper{Doc: d}
	if d.SHA256 != "" {
		p.Tree = treeOf(d)
	}
	return p
}

func treeOf(d boardwire.Doc) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q %s\n", d.Place, d.SHA256)
	for _, img := range d.Images {
		fmt.Fprintf(h, "%q %s\n", img.Place, img.SHA256)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (g *watching) shown(card, step string) []shownDoc {
	var out []shownDoc
	for i, p := range g.docs[card+"/"+step] {
		d := shownDoc{Path: p.Tree, Title: cmp.Or(p.Title, "A document"), Rel: p.Place}
		if p.Tree == "" {
			d.Path = fmt.Sprintf("%s%d", noPaperPrefix, i)
			d.Rel = g.closedWords(p.Not, p.Size) + "."
			d.Closed = true
		}
		out = append(out, d)
	}
	return out
}

func (g *watching) closedWords(why string, size int64) string {
	switch why {
	case notNewest:
		return "The older copy is on " + g.owner.Name + "’s Mac"
	case notTooLarge:
		return fmt.Sprintf("%.1f MB. Too large for the board, 4 MB at most", float64(size)/(1<<20))
	}
	return "Not on the board. Ask " + g.owner.Name + " to share it"
}

func (g *watching) paper(tree string) (sharedPaper, bool) {
	for _, docs := range g.docs {
		if i := slices.IndexFunc(docs, func(p sharedPaper) bool { return p.Tree != "" && p.Tree == tree }); i >= 0 {
			return docs[i], true
		}
	}
	return sharedPaper{}, false
}

func (a *app) openPaper(ctx context.Context, ev pluginsdk.UIEvent, tree string) error {
	g := a.guest
	p, ok := g.paper(tree)
	if !ok {
		return errPaperGone
	}
	all := g.main.links
	ctx, cancel := context.WithTimeout(ctx, all.pace.fetch)
	defer cancel()
	client, err := g.main.teams.client(ctx, g.server, "")
	if err != nil {
		return err
	}
	dir := filepath.Join(all.folder(link{Server: g.server, Board: g.board}), tree)
	fetch := func(place, sum string) error {
		at := filepath.Join(dir, place)
		if _, err := os.Lstat(at); err == nil {
			return nil
		}
		return client.getBlob(ctx, g.board, sum, at)
	}
	if err := fetch(p.Place, p.SHA256); err != nil {
		return err
	}
	for _, img := range p.Images {
		if err := fetch(img.Place, img.SHA256); err != nil {
			logUI("get an image of a shared document", err)
		}
	}
	return g.main.host.RunCommand(ctx, cmdid.DocsOpen, ev.WorkspaceID, map[string]string{"path": filepath.Join(dir, p.Place), "from": g.owner.Name + "’s board"}, nil)
}

func (a *app) dropPapers(lk link, g *watching) {
	entries, err := os.ReadDir(a.links.folder(lk))
	if err != nil {
		return
	}
	for _, e := range entries {
		if _, used := g.paper(e.Name()); e.IsDir() && !used {
			logUI("delete an old document", os.RemoveAll(filepath.Join(a.links.folder(lk), e.Name())))
		}
	}
}

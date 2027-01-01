package main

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

	"clubmate/pkg/docext"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
)

// paperPrefix starts the name of a card's document for a person who may not see the work. The name is no path: only the documents of the card answer to it.
const paperPrefix = "paper:"

var (
	errPaperLarge = errors.New("this document is too large to show here")

	localLink = regexp.MustCompile(` href="clubmate-(?:file|doc):[^"]*"`)
)

func paperName(path string) string {
	if path == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(path))
	return paperPrefix + hex.EncodeToString(sum[:16])
}

func asPapers(docs []shownDoc) []shownDoc {
	for i, d := range docs {
		docs[i].Path, docs[i].Rel, docs[i].copied.Origin.Path = paperName(d.Path), filepath.Base(d.Rel), ""
	}
	return docs
}

// paperOn finds the document that a name stands for, among those that the pages of this card list.
func (a *app) paperOn(ctx context.Context, ws string, c Card, name string) (shownDoc, bool) {
	a = a.origin()
	b, ok := a.store.board(ws, c.Board)
	if !ok || a.tl.load(ctx, ws, c.ID) != nil {
		return shownDoc{}, false
	}
	roots := a.docRoots(ctx, ws, c.ID)
	for _, s := range b.Steps {
		docs, _ := a.docsOf(roots, ws, c, s.ID)
		for _, d := range docs {
			if paperName(d.Path) == name {
				return d, true
			}
		}
	}
	for _, doc := range a.dossierOf(ws, c.ID).Documents {
		for _, v := range doc.Versions {
			if path := a.dossiers.Path(ws, c.ID, v); path != "" && paperName(path) == name {
				return shownDoc{Path: path, Title: v.Title}, true
			}
		}
	}
	return shownDoc{}, false
}

// paperScreen shows a document of the card to a person who may not open the files of the project. A link to another file opens nothing.
func (s cardScene) paperScreen(ctx context.Context, card string) (sdui.Screen, error) {
	c, ok := s.store.card(s.ws, card)
	if !ok {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	d, ok := s.paperOn(ctx, s.ws, c, s.paper)
	if !ok {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	doc, props, err := readPaper(d.Path)
	if err != nil {
		return sdui.Screen{}, err
	}
	back := sdui.HeaderBack{ID: s.paper + backSuffix, Label: cardTitle(c), Action: actionBack, Shortcut: docBackKey, AltShortcut: docOpenKey}
	return sdui.Screen{
		Meta: sdui.ScreenMeta{Title: doc.Title},
		Tree: sdui.VStack(sdui.Header(doc.Title, sdui.HeaderProps{Back: &back}), sdui.Document(s.paper, props)),
	}, nil
}

func readPaper(path string) (docrender.Doc, sdui.DocumentProps, error) {
	f, err := os.Open(path)
	if err != nil {
		return docrender.Doc{}, sdui.DocumentProps{}, pluginsdk.ErrGone
	}
	defer f.Close()
	src, err := io.ReadAll(io.LimitReader(f, docext.MaxBytes+1))
	switch {
	case err != nil:
		return docrender.Doc{}, sdui.DocumentProps{}, fmt.Errorf("read the document: %w", errors.Unwrap(err))
	case len(src) > docext.MaxBytes:
		return docrender.Doc{}, sdui.DocumentProps{}, errPaperLarge
	}
	props := sdui.DocumentProps{Size: sdui.SizeFill}
	if docext.IsArtifact(path) {
		doc := docrender.Artifact(src, path)
		props.HTML, props.Kind = doc.HTML, sdui.DocumentArtifact
		return doc, props, nil
	}
	dir := gitrepo.Canonical(filepath.Dir(path))
	doc := docrender.Render(src, docrender.Options{Path: path, Allowed: func(abs string) bool { return gitrepo.Within(abs, dir) }})
	props.HTML, props.Kind, props.Path = localLink.ReplaceAllString(doc.HTML, ""), sdui.DocumentMarkdown, filepath.Base(path)
	props.Column = sdui.PageColumn
	return doc, props, nil
}

func isPaper(name string) bool { return strings.HasPrefix(name, paperPrefix) }

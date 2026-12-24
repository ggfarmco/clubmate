package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/docext"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitrepo"
)

func (a *app) dossierDrafts(ctx context.Context, out outgoing, c Card) (drafts, error) {
	d := a.dossierOf(out.ws, c.ID)
	all := drafts{files: map[string]sharedFile{}}
	if len(d.Documents)+len(d.Decisions) == 0 {
		return all, nil
	}
	judge := judgeCopies(ctx, out.share, newestOf(d))
	body := boardwire.Dossier{Board: out.board, Card: c.ID}
	for _, doc := range d.Documents {
		if err := ctx.Err(); err != nil {
			return drafts{}, err
		}
		newest, ok := doc.Newest()
		if !ok {
			continue
		}
		file, err := a.sharedCopy(out, judge, c.ID, newest)
		if err != nil {
			return drafts{}, err
		}
		for _, f := range file.Files {
			all.files[f.SHA256] = f
		}
		wire := boardwire.Document{ID: doc.ID, Kind: doc.Kind, Name: doc.Name}
		if file.Not != "" || !doc.Named() {
			wire.Name = file.Wire.Title
		}
		for _, v := range doc.Versions {
			paper := boardwire.Doc{Kind: docext.Kind(v.Origin.Path), Ext: v.Ext, Not: notNewest}
			if v.ID == newest.ID {
				paper = file.Wire
			}
			wire.Versions = append(wire.Versions, boardwire.DocVersion{ID: v.ID, Step: v.Step, By: out.address(Address(v.By)), At: v.At, Named: v.Named, File: paper})
		}
		body.Documents = append(body.Documents, wire)
	}
	for _, dec := range d.Decisions {
		wire := boardwire.Decision{ID: dec.ID, Step: dec.Step, By: out.address(Address(dec.By)), At: dec.At, What: dec.What, Why: dec.Why, Replaces: dec.Replaces}
		for _, no := range dec.Rejected {
			wire.Rejected = append(wire.Rejected, boardwire.Rejected{What: no.What, Why: no.Why})
		}
		body.Decisions = append(body.Decisions, wire)
	}
	all.add(body)
	return all, nil
}

func (a *app) sharedCopy(out outgoing, judge copyJudge, card string, v dossier.Version) (sharedDoc, error) {
	name := filepath.Base(v.Origin.Path)
	doc := sharedDoc{Path: a.dossiers.Path(out.ws, card, v), Not: judge.copy(v), Wire: boardwire.Doc{Title: cmp.Or(v.Title, name), Kind: docext.Kind(name), Ext: v.Ext}}
	if doc.Not == "" {
		err := doc.readCopy(v, name, judge, out.who)
		if errors.Is(err, errNoMask) {
			return sharedDoc{}, err
		}
		if err != nil {
			doc.Not = notUnknown
		}
	}
	if doc.Not != "" {
		doc.stayHere(name, v.Size)
	}
	return doc, nil
}

func (d *sharedDoc) readCopy(v dossier.Version, name string, judge copyJudge, who scrubber) error {
	tree, ok := strings.CutSuffix(d.Path, string(filepath.Separator)+v.Place)
	if !ok {
		return dossier.ErrNoFile
	}
	var images []string
	for _, img := range v.Origin.Images {
		if judge.origin(img) == "" {
			images = append(images, filepath.Join(tree, img.Place))
		}
	}
	if err := d.read(images, who); err != nil {
		return err
	}
	d.Wire.Place = filepath.Join(filepath.Dir(d.Wire.Place), name)
	return boardwire.CheckPlace(d.Wire.Place)
}

type copyJudge struct {
	share boardShare
	place map[string]string
	why   map[string]string
}

func judgeCopies(ctx context.Context, sh boardShare, versions []dossier.Version) copyJudge {
	j := copyJudge{share: sh, place: map[string]string{}}
	var ask []string
	for _, v := range versions {
		root := rootOfOrigin(v.Origin)
		for _, o := range append([]dossier.Origin{v.Origin}, v.Origin.Images...) {
			if _, known := j.place[o.Path]; known || o.Path == "" {
				continue
			}
			j.place[o.Path] = placeInMain(o.Path, root)
			if !j.opened(o) {
				ask = append(ask, j.place[o.Path])
			}
		}
	}
	j.why = ignoredBy(ctx, ask, sh.Folders)
	return j
}

func (j copyJudge) opened(o dossier.Origin) bool {
	return slices.ContainsFunc(j.share.Folders, func(dir string) bool { return gitrepo.Within(o.Path, dir) })
}

func (j copyJudge) copy(v dossier.Version) string {
	why := j.origin(v.Origin)
	switch {
	case v.NoCopy == dossier.NoCopyTooLarge && (why == "" || why == notIgnored):
		return notTooLarge
	case why == "" && (v.NoCopy != "" || v.Tree == ""):
		return notUnknown
	}
	return why
}

func (j copyJudge) origin(o dossier.Origin) string {
	stopped := func(path string) bool {
		return slices.ContainsFunc(j.share.Hidden, func(dir string) bool { return withinFold(path, dir) })
	}
	place, judged := j.place[o.Path]
	treeGone := place != o.Path
	switch {
	case !judged || o.Place == "":
		return notUnknown
	case stopped(o.Path) || stopped(place):
		return notStopped
	case o.Dotted:
		return notHidden
	case j.opened(o):
		return ""
	case treeGone && !o.Known:
		return notUnknown
	case treeGone && o.Ignored:
		return notIgnored
	}
	return j.why[place]
}

func newestOf(d dossier.Dossier) []dossier.Version {
	out := make([]dossier.Version, 0, len(d.Documents))
	for _, doc := range d.Documents {
		if v, ok := doc.Newest(); ok {
			out = append(out, v)
		}
	}
	return out
}

func dossierTexts(d boardwire.Dossier, fn func(*string)) {
	for i := range d.Documents {
		doc := &d.Documents[i]
		fn(&doc.Name)
		for v := range doc.Versions {
			fn(&doc.Versions[v].File.Title)
		}
	}
	for i := range d.Decisions {
		dec := &d.Decisions[i]
		fn(&dec.What)
		fn(&dec.Why)
		for r := range dec.Rejected {
			fn(&dec.Rejected[r].What)
			fn(&dec.Rejected[r].Why)
		}
	}
}

func rootOfOrigin(o dossier.Origin) string {
	return strings.TrimSuffix(strings.TrimSuffix(o.Path, o.Place), string(filepath.Separator))
}

func placeInMain(path, root string) string {
	main, _, inTree := strings.Cut(root, "/"+treesDir)
	if !inTree {
		return path
	}
	if _, err := os.Stat(root); err == nil {
		return path
	}
	return filepath.Join(main, strings.TrimPrefix(path, root))
}

func (o outgoing) wireAnswer(r Request) *boardwire.Answered {
	if r.answerUnread() {
		return &boardwire.Answered{State: agentsapi.AskedOpen}
	}
	if r.Answer == nil {
		return nil
	}
	out := &boardwire.Answered{State: r.Answer.State, At: r.Answer.At}
	if r.Answer.By != "" {
		out.By = addrSession + ":" + sessionAgent
	}
	return out
}

func (d *GateDocs) wire() *[]string {
	if d == nil {
		return nil
	}
	ids := append([]string{}, d.Versions...)
	return &ids
}

func (l lens) gateDocs(ids *[]string) *GateDocs {
	if ids == nil {
		return nil
	}
	return &GateDocs{Versions: append([]string{}, (*ids)[:min(len(*ids), mostViewParts)]...)}
}

func (l lens) toDossier(in boardwire.Dossier) (dossier.Dossier, []sharedPaper) {
	var out dossier.Dossier
	var papers []sharedPaper
	for _, d := range in.Documents[:min(len(in.Documents), mostViewParts)] {
		if l.id(d.ID) == "" {
			continue
		}
		doc := dossier.Document{ID: d.ID, Kind: d.Kind, Name: cmp.Or(l.title(d.Name), "A document")}
		for _, v := range d.Versions[:min(len(d.Versions), mostViewParts)] {
			if l.id(v.ID) == "" {
				continue
			}
			p := paperOf(v.File)
			doc.Versions = append(doc.Versions, dossier.Version{
				ID: v.ID, Tree: p.Tree, Place: p.Place, Ext: p.Ext, Title: l.title(p.Title), Size: p.Size,
				Step: v.Step, By: string(l.address(v.By)), At: l.at(v.At), Named: v.Named, NoCopy: p.Not,
			})
			papers = append(papers, p)
		}
		out.Documents = append(out.Documents, doc)
	}
	for _, d := range in.Decisions[:min(len(in.Decisions), mostViewParts)] {
		if l.id(d.ID) == "" {
			continue
		}
		dec := dossier.Decision{ID: d.ID, Step: d.Step, By: string(l.address(d.By)), At: l.at(d.At), What: d.What, Why: d.Why, Replaces: l.id(d.Replaces)}
		for _, no := range d.Rejected {
			dec.Rejected = append(dec.Rejected, dossier.Rejected{What: no.What, Why: no.Why})
		}
		out.Decisions = append(out.Decisions, dec)
	}
	return out, papers
}

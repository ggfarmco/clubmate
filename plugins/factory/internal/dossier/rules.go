package dossier

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/docext"
	"clubmate/plugins/internal/factoryapi"
)

const (
	MaxSources   = 6
	MaxDecisions = 10

	maxRejected = 5
	maxName     = 80
	maxWhat     = 200
	maxWhy      = 600

	maxFileName = 180
)

var kinds = []string{KindDesign, KindPlan, KindSpec, KindOther}

type newID func(prefix string) string

func CleanSources(in []Source) ([]Source, error) {
	if len(in) > MaxSources {
		return nil, fmt.Errorf("invalid_params: docs has %d documents, at most %d", len(in), MaxSources)
	}
	out := make([]Source, 0, len(in))
	for i, s := range in {
		s.Path, s.Kind, s.Name = strings.TrimSpace(s.Path), strings.TrimSpace(s.Kind), oneLine(s.Name)
		wrong := func(format string, args ...any) error {
			return fmt.Errorf("invalid_params: docs[%d] %s: %s", i, cmp.Or(s.Path, "with no path"), fmt.Sprintf(format, args...))
		}
		switch {
		case !filepath.IsAbs(s.Path):
			return nil, wrong("path must be the full path of the file")
		case docext.Kind(s.Path) == "":
			return nil, wrong("a document is an .html, .htm, .md, .markdown or .mmd file")
		case !slices.Contains(kinds, s.Kind):
			return nil, wrong("kind must be one of %s", strings.Join(kinds, ", "))
		case s.Name == "" || runes(s.Name) > maxName:
			return nil, wrong("name must be 1 to %d characters", maxName)
		}
		s.Path = filepath.Clean(s.Path)
		for _, had := range out {
			if had.Path == s.Path {
				return nil, wrong("the file is named twice")
			}
			if had.Kind == s.Kind && sameName(had.Name, s.Name) {
				return nil, wrong("two files have the kind %s and the name %q: give each document its own name", s.Kind, s.Name)
			}
		}
		out = append(out, s)
	}
	return out, nil
}

func CleanDecisions(in, have []Decision, run string, round time.Time) ([]Decision, error) {
	if len(in) > MaxDecisions {
		return nil, fmt.Errorf("invalid_params: decisions has %d entries, at most %d", len(in), MaxDecisions)
	}
	out := make([]Decision, 0, len(in))
	for i, d := range in {
		next := Decision{What: oneLine(d.What), Why: strings.TrimSpace(d.Why), Replaces: strings.TrimSpace(d.Replaces)}
		wrong := func(format string, args ...any) error {
			return fmt.Errorf("invalid_params: decisions[%d]: %s", i, fmt.Sprintf(format, args...))
		}
		switch {
		case next.What == "" || runes(next.What) > maxWhat:
			return nil, wrong("what must be 1 to %d characters", maxWhat)
		case next.Why == "" || runes(next.Why) > maxWhy:
			return nil, wrong("why must be 1 to %d characters", maxWhy)
		case len(d.Rejected) > maxRejected:
			return nil, wrong("rejected has %d entries, at most %d", len(d.Rejected), maxRejected)
		case next.Replaces != "" && !slices.ContainsFunc(have, func(old Decision) bool { return old.ID == next.Replaces && !old.of(run, round) }):
			return nil, wrong("replaces: this card has no earlier decision %q", next.Replaces)
		}
		for j, r := range d.Rejected {
			r = Rejected{What: oneLine(r.What), Why: strings.TrimSpace(r.Why)}
			if r.What == "" || runes(r.What) > maxWhat {
				return nil, wrong("rejected[%d].what must be 1 to %d characters", j, maxWhat)
			}
			if runes(r.Why) > maxWhy {
				return nil, wrong("rejected[%d].why must be at most %d characters", j, maxWhy)
			}
			next.Rejected = append(next.Rejected, r)
		}
		out = append(out, next)
	}
	return out, nil
}

func (d Dossier) with(ch Change, ids newID) (Dossier, Recorded) {
	var done Recorded
	for _, c := range ch.Copies {
		var version, line string
		d.Documents, version, line = addVersion(d.Documents, c, ch, ids)
		done.Versions, done.Lines = append(done.Versions, version), append(done.Lines, line)
	}
	d.Decisions, done.Decisions = setDecisions(d.Decisions, ch, ids)
	d.Filled = d.Filled || ch.Filled
	return d, done
}

// NamedVersion is a version with the kind of its document.
type NamedVersion struct {
	Version
	Kind string
}

func (d Dossier) NamedSince(step string, since time.Time) []NamedVersion {
	var out []NamedVersion
	for _, doc := range d.Documents {
		for _, v := range slices.Backward(doc.Versions) {
			if v.Named && (v.Step == step && !v.At.Before(since) || v.Again.Step == step && !v.Again.At.Before(since)) {
				out = append(out, NamedVersion{Version: v, Kind: doc.Kind})
				break
			}
		}
	}
	return out
}

func (d Dossier) Has(path string) bool {
	return documentOf(d.Documents, Copy{Origin: Origin{Path: path}}) >= 0
}

func (d Dossier) Holds(c Copy) (Version, bool) {
	doc, at := heldBy(d.Documents, c)
	if at < 0 {
		return Version{}, false
	}
	return d.Documents[doc].Versions[at], true
}

func (d Dossier) placeOf(c Copy, folder string, at time.Time) string {
	if doc, at := newestHolds(d.Documents, c); at >= 0 {
		return d.Documents[doc].Versions[at].Place
	}
	name := c.Source.Name
	if !c.Source.named() {
		if v, ok := d.Holds(c); ok {
			return v.Place
		}
		name = c.Title
		if i := documentOf(d.Documents, c); i >= 0 {
			name = d.Documents[i].Name
		}
	}
	return filepath.Join(folder, fileName(name)+" "+at.Format(factoryapi.KeptTime)+c.Ext)
}

func fileName(name string) string {
	name = oneLine(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:#?%*"<>|`, r) {
			return ' '
		}
		return r
	}, name))
	for len(name) > maxFileName {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return cmp.Or(strings.Trim(name, " ."), "Document")
}

func addVersion(docs []Document, c Copy, ch Change, ids newID) (out []Document, version, line string) {
	if !c.Source.named() {
		if doc, at := heldBy(docs, c); at >= 0 {
			return docs, docs[doc].Versions[at].ID, docs[doc].line(at)
		}
	}
	at := documentOf(docs, c)
	if at < 0 {
		docs = append(docs, Document{ID: ids(prefixDocument), Kind: KindOther, Name: cmp.Or(oneLine(c.Title), filepath.Base(c.Source.Path))})
		at = len(docs) - 1
	}
	doc := &docs[at]
	if c.Source.named() {
		doc.Kind, doc.Name = c.Source.Kind, c.Source.Name
	}
	if n := len(doc.Versions); n > 0 && doc.Versions[n-1].holds(c) {
		last := &doc.Versions[n-1]
		last.Named, last.Origin, last.Again = true, c.Origin, HandOver{Step: ch.Step, At: ch.At}
		return docs, last.ID, fmt.Sprintf("%s: version %d, not changed", doc.Name, n)
	}
	doc.Versions = append(doc.Versions, Version{
		ID: ids(prefixVersion), Tree: c.Tree, Place: c.Place, Ext: c.Ext, Title: c.Title, Size: c.Size,
		Step: ch.Step, Run: ch.Run, By: ch.By, At: ch.At, Named: c.Source.named(), Origin: c.Origin, NoCopy: c.NoCopy,
	})
	last := len(doc.Versions) - 1
	return docs, doc.Versions[last].ID, doc.line(last)
}

func (d Document) line(version int) string {
	if version == 0 {
		return d.Name + ": new document"
	}
	return fmt.Sprintf("%s: version %d", d.Name, version+1)
}

func newestHolds(docs []Document, c Copy) (doc, version int) {
	at := documentOf(docs, c)
	if at < 0 {
		return -1, -1
	}
	last := len(docs[at].Versions) - 1
	if last < 0 || !docs[at].Versions[last].holds(c) {
		return -1, -1
	}
	return at, last
}

func heldBy(docs []Document, c Copy) (doc, version int) {
	if doc, version = newestHolds(docs, c); version >= 0 {
		return doc, version
	}
	for i := range docs {
		for j, v := range slices.Backward(docs[i].Versions) {
			if c.Tree != "" && v.holds(c) {
				return i, j
			}
		}
	}
	return -1, -1
}

func documentOf(docs []Document, c Copy) int {
	named := c.Source.named()
	if named {
		if at := slices.IndexFunc(docs, func(d Document) bool { return d.Kind == c.Source.Kind && sameName(d.Name, c.Source.Name) }); at >= 0 {
			return at
		}
	}
	return slices.IndexFunc(docs, func(d Document) bool {
		newest, ok := d.Newest()
		if !ok || c.Origin.Path == "" || newest.Origin.Path != c.Origin.Path {
			return false
		}
		return !named || d.Kind == c.Source.Kind || !d.Named()
	})
}

func (s Source) named() bool {
	return s.Kind != ""
}

func (d Document) Named() bool {
	return slices.ContainsFunc(d.Versions, func(v Version) bool { return v.Named })
}

func (d Document) Newest() (Version, bool) {
	if len(d.Versions) == 0 {
		return Version{}, false
	}
	return d.Versions[len(d.Versions)-1], true
}

func (v Version) holds(c Copy) bool {
	return v.Tree == c.Tree && v.Size == c.Size && v.NoCopy == c.NoCopy
}

func setDecisions(have []Decision, ch Change, ids newID) (out []Decision, set []string) {
	if len(ch.Decisions) == 0 {
		return have, nil
	}
	var before []Decision
	for _, d := range have {
		if d.of(ch.Run, ch.Round) {
			before = append(before, d)
			continue
		}
		out = append(out, d)
	}
	for _, d := range ch.Decisions {
		d.ID, d.At = "", ch.At
		if i := slices.IndexFunc(before, func(old Decision) bool { return old.What == d.What }); i >= 0 {
			d.ID, d.At = before[i].ID, before[i].At
			before = slices.Delete(before, i, i+1)
		}
		d.ID = cmp.Or(d.ID, ids(prefixDecision))
		d.Step, d.Run, d.Round, d.By = ch.Step, ch.Run, ch.Round, ch.By
		out, set = append(out, d), append(set, d.ID)
	}
	return out, set
}

func (d Decision) of(run string, round time.Time) bool {
	return d.Run == run && d.Round.Equal(round)
}

func sameName(a, b string) bool {
	return strings.EqualFold(oneLine(a), oneLine(b))
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func runes(s string) int {
	return len([]rune(s))
}

package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/docext"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dossier"
)

const (
	filesSuffix   = "/files"
	decidedSuffix = "/decided"
	moreSuffix    = "/more"

	actionMoreRows = "moreRows"

	stopFile        = "row:file:"
	stopPaper       = "row:paper:"
	stopDecided     = "row:decided:"
	stopMoreDecided = "row:more:decided"
	stopPlace       = "row:place:"

	showLess     = "Show less"
	quoteLines   = 4
	otherFilesID = "other"
	iconFile     = "doc.richtext"
	iconPlan     = "list.clipboard"
)

type cardBlocks struct {
	documents []sdui.Node
	decisions []sdui.Node
	places    []sdui.Node
	stops     []string
	order     []string
	paths     map[string]string
	at        string

	decided, attached, papers int
}

type rowLists struct {
	id     string
	action string
	mac    bool
	at     string
	lead   string
	nodes  []sdui.Node
	items  []sdui.Item
	picked string
	lists  int
}

func (l *rowLists) add(it sdui.Item, stop string) {
	for _, had := range l.items {
		if had.ID == it.ID {
			l.flush()
			break
		}
	}
	l.items = append(l.items, it)
	if stop != "" && stop == l.at {
		l.picked = it.ID
	}
}

func (l *rowLists) flush() {
	if len(l.items) == 0 {
		return
	}
	list := sdui.WithAction(sdui.List(listOf(l.id, l.lists), l.items, ""), l.action)
	if l.mac {
		list = list.WithFocus(l.picked).WithKeyCursor()
	}
	if l.mac && l.lead != "" {
		list = sdui.WithLead(list, l.lead)
	}
	l.nodes = append(l.nodes, list)
	l.lists++
	l.items, l.picked = nil, ""
}

func (l *rowLists) put(nodes ...sdui.Node) {
	l.flush()
	l.nodes = append(l.nodes, nodes...)
}

func moreRow(id, label string, open, mac bool, at, stop string, action sdui.Action) sdui.Node {
	if !mac {
		return phoneInset(sdui.WithVariant(sdui.WithOn(sdui.Button(id, label, ""), sdui.OnTap, action), sdui.VariantGhost))
	}
	icon := "chevron.right"
	if open {
		icon = "chevron.down"
	}
	picked := ""
	if at == stop {
		picked = moreSuffix
	}
	return sdui.WithOn(sdui.List(id, []sdui.Item{{ID: moreSuffix, Label: label, Icon: icon}}, "").WithFocus(picked).WithKeyCursor(), sdui.OnSelect, action)
}

func phoneInset(nodes ...sdui.Node) sdui.Node {
	return sdui.WithInset(sdui.VStack(nodes...), sdui.InsetIcon)
}

func holdsRows(form string) bool {
	return slices.Contains([]string{formReview, formAskRun, formDiscuss, formAttach}, form) || isWaitForm(form) || formOnTop(form)
}

func blockStop(stop string) bool { return strings.HasPrefix(stop, "row:") }

func foldPage(node string, mac bool) string {
	if mac {
		return node + "/mac"
	}
	return node
}

func (a *app) decidedFacts(ws string, b Board, c Card) decidedFacts {
	return decidedFacts{
		Board: b, Requests: a.store.requestsOf(ws, c.ID), Entries: a.readable(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))...), Dossier: a.dossierOf(ws, c.ID),
		Now: a.now(), You: a.whoDid(ws, userLocal), ForYou: a.decidedBadge(), Who: func(by Address) string { return a.whoName(ws, by) }, Private: a.watches(),
	}
}

// blocksOf are the rows that the keys can pick: on the card the documents of its gate with the newest design and plan, in Details all that the card holds.
func (a *app) blocksOf(ws, id string, b Board, c Card, gate []shownDoc, whole, mac bool) cardBlocks {
	f := a.decidedFacts(ws, b, c)
	v := cardBlocks{paths: map[string]string{}}
	if mac && !holdsRows(a.form(ws, id).Kind) {
		v.at = a.cursor(ws, cursorPage(id))
	}
	path := func(d dossier.Version) string { return a.versionPath(ws, c.ID, d) }
	papers := documentRowsOf(f)
	if kind, _ := pageOf(id); kind != kindDetails {
		v.paperNodes(id, a.cardPapers(ws, c, gate, newestPapers(papers)), mac)
		v.order = slices.Clone(v.stops)
		return v
	}
	a.decisionNodes(&v, id, decidedRows(f), path, mac)
	v.placeNodes(id, a.placeItems(ws, c, whole, mac), mac)
	v.documentNodes(id, papers, path, mac)
	return v
}

// newestPapers are the newest version of the design and of the plan.
func newestPapers(rows []documentRow) []documentRow {
	var out []documentRow
	for _, kind := range []string{dossier.KindDesign, dossier.KindPlan} {
		if i := slices.IndexFunc(rows, func(r documentRow) bool { return r.Kind == kind && r.Newest && !r.Loose }); i >= 0 {
			out = append(out, rows[i])
		}
	}
	return out
}

// paper is a document that the page of a card names.
type paper struct {
	path, title, kind, stop string
}

// cardPapers are the documents of the step that the gate asks about, then the newest ones that it did not name.
func (a *app) cardPapers(ws string, c Card, gate []shownDoc, newest []documentRow) []paper {
	var out []paper
	listed := map[string]bool{}
	for _, d := range gate {
		listed[d.version], listed[d.Path] = true, true
		out = append(out, paper{path: d.Path, title: d.Title, kind: d.kind, stop: stopFile + cmp.Or(d.version, d.Path)})
	}
	for _, row := range newest {
		if at := a.versionPath(ws, c.ID, row.Version); at != "" && !listed[at] && !listed[row.Version.ID] {
			out = append(out, paper{path: at, title: row.Title, kind: row.Kind, stop: stopFile + row.Version.ID})
		}
	}
	return out
}

func (v *cardBlocks) paperNodes(id string, papers []paper, mac bool) {
	lists := rowLists{id: id + filesSuffix, action: actionOpenDoc, mac: mac, at: v.at}
	for _, p := range papers {
		lists.add(paperItem(p), p.stop)
		v.stops, v.paths[p.stop] = append(v.stops, p.stop), p.path
	}
	if lists.flush(); len(lists.nodes) > 0 {
		v.documents = []sdui.Node{section(append([]sdui.Node{sdui.StrongText(headDocs)}, lists.nodes...)...)}
	}
}

func (v *cardBlocks) documentNodes(id string, rows []documentRow, path func(dossier.Version) string, mac bool) {
	if v.papers = len(rows); v.papers == 0 {
		return
	}
	from := len(v.stops)
	lists := rowLists{id: id + filesSuffix, action: actionOpenDoc, mac: mac, at: v.at}
	for i, row := range rows {
		if i > 0 && row.Loose && !rows[i-1].Loose {
			lists.add(sdui.Item{ID: otherFilesID, Label: "Other files", Section: true}, "")
		}
		v.document(&lists, row, path, stopFile, mac)
		if row.Words != "" {
			lists.put(sdui.WithInset(sdui.VStack(sdui.WithLines(sdui.MutedText("“"+plain(row.Words)+"”"), quoteLines)), sdui.InsetIcon))
		}
	}
	lists.flush()
	v.order = append(v.order, v.stops[from:]...)
	v.documents = []sdui.Node{sdui.VStack(lists.nodes...)}
}

func (v *cardBlocks) document(lists *rowLists, row documentRow, path func(dossier.Version) string, stop string, mac bool) {
	at := path(row.Version)
	if at == "" {
		lists.put(sdui.WithInset(sdui.WithGap(sdui.VStack(sdui.MutedText(row.Label+keySeparator+noCopyWords(row.Version)), sdui.MutedText(row.Caption)), 2), sdui.InsetIcon))
		return
	}
	stop += row.Version.ID
	lists.add(sdui.Item{ID: at, Label: row.Label, Caption: row.Caption, Icon: iconFile, Detail: row.Fate}, stop)
	v.stops = append(v.stops, stop)
	v.paths[stop] = at
}

func noCopyWords(v dossier.Version) string {
	switch v.NoCopy {
	case dossier.NoCopyTooLarge:
		return fmt.Sprintf("No copy. Too large: %.1f MB, %d MB at most.", float64(v.Size)/(1<<20), docext.MaxBytes>>20)
	case dossier.NoCopyUnread:
		return "No copy. The file could not be read."
	}
	return "No copy. The file was gone before Clubmate could copy it."
}

func (a *app) unfolded(page string) bool { return a.visit != nil && a.visit.Folds[page] }

func (a *app) fold(page string) {
	if a.visit != nil {
		a.visit.Folds[page] = !a.visit.Folds[page]
	}
}

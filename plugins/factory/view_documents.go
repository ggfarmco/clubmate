package main

import (
	"fmt"
	"slices"
	"strconv"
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
	stopMoreFiles   = "row:more:files"
	stopMoreDecided = "row:more:decided"
	stopPlace       = "row:place:"

	showLess     = "Show less"
	quoteLines   = 4
	otherFilesID = "other"
	iconFile     = "doc.richtext"
)

type cardBlocks struct {
	documents []sdui.Node
	decisions []sdui.Node
	places    []sdui.Node
	stops     []string
	order     []string
	paths     map[string]string
	at        string
	closed    func(dossier.Version) string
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

func moreRow(id, label string, open, mac bool, at, stop string) sdui.Node {
	if !mac {
		return phoneInset(sdui.WithVariant(sdui.WithAction(sdui.Button(id, label, ""), actionMoreRows), sdui.VariantGhost))
	}
	icon := "chevron.right"
	if open {
		icon = "chevron.down"
	}
	picked := ""
	if at == stop {
		picked = moreSuffix
	}
	return sdui.WithAction(sdui.List(id, []sdui.Item{{ID: moreSuffix, Label: label, Icon: icon}}, "").WithFocus(picked).WithKeyCursor(), actionMoreRows)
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
		Board: b, Requests: a.store.requestsOf(ws, c.ID), Entries: a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), Dossier: a.dossierOf(ws, c.ID),
		Now: a.now(), You: a.voice("You", "%s"), ForYou: a.decidedBadge(), Who: func(by Address) string { return a.whoName(ws, by) }, Private: a.watches(),
	}
}

func (a *app) blocksOf(ws, id string, b Board, c Card, whole, mac bool) cardBlocks {
	f := a.decidedFacts(ws, b, c)
	v := cardBlocks{paths: map[string]string{}}
	if mac && !holdsRows(a.form(ws, id).Kind) {
		v.at = a.cursor(ws, cursorPage(id))
	}
	if a.guest != nil {
		v.closed = func(d dossier.Version) string { return a.guest.closedWords(d.NoCopy, d.Size) }
	}
	path := func(d dossier.Version) string { return a.versionPath(ws, c.ID, d) }
	v.documentNodes(id, documentRowsOf(f), path, a.unfolded(ws, foldPage(id+filesSuffix, mac)), mac)
	open := a.form(ws, foldPage(id+decidedSuffix, mac)).Step
	v.decisionNodes(id, decidedRows(f), path, a.unfolded(ws, foldPage(id+decidedSuffix, mac)), open, mac)
	v.placeNodes(id, a.placeItems(ws, c, whole, mac), mac)
	return v
}

func (v *cardBlocks) documentNodes(id string, rows documentRows, path func(dossier.Version) string, open, mac bool) {
	if len(rows.All) == 0 {
		return
	}
	open = open && rows.More != ""
	shown := rows.Short
	if open {
		shown = rows.All
	}
	lists := rowLists{id: id + filesSuffix, action: actionOpenDoc, mac: mac, at: v.at}
	for i, row := range shown {
		if open && i > 0 && row.Loose && !shown[i-1].Loose {
			lists.add(sdui.Item{ID: otherFilesID, Label: "Other files", Section: true}, "")
		}
		v.document(&lists, row, path, stopFile, mac)
		if open && row.Words != "" {
			lists.put(sdui.WithInset(sdui.VStack(sdui.WithLines(sdui.MutedText("“"+plain(row.Words)+"”"), quoteLines)), sdui.InsetIcon))
		}
	}
	lists.flush()
	if rows.More != "" {
		label := rows.More
		if open {
			label = showLess
		}
		lists.put(moreRow(id+filesSuffix+moreSuffix, label, open, mac, v.at, stopMoreFiles))
		v.stops = append(v.stops, stopMoreFiles)
	}
	v.documents = []sdui.Node{section(sdui.StrongText(counted("Documents", len(rows.All))), sdui.VStack(lists.nodes...))}
}

func (v *cardBlocks) document(lists *rowLists, row documentRow, path func(dossier.Version) string, stop string, mac bool) {
	at := path(row.Version)
	if at == "" && v.closed != nil {
		lists.add(sdui.Item{ID: noPaperPrefix + row.Version.ID, Label: row.Label, Caption: row.Caption, Icon: "lock", Detail: row.Fate, Disabled: true}, "")
		lists.put(phoneInset(sdui.MutedText(v.closed(row.Version) + ".")))
		return
	}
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

func counted(name string, n int) string { return name + keySeparator + strconv.Itoa(n) }

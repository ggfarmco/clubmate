package main

import (
	"html"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/plural"
)

const (
	searchNode    = "search"
	pagesNode     = "pages"
	headerNode    = "header"
	docNode       = "page"
	deskDocNode   = "deskPage"
	changesNode   = "changes"
	newNode       = "new"
	editNode      = "edit"
	historyNode   = "history"
	restoreNode   = "restore"
	cardsNode     = "cards"
	cardKeysNode  = "cardKeys"
	cardRowsNode  = "cardList"
	cardsFilter   = 10
	diffNode      = "diff"
	dayPrefix     = "day:"
	deleteNode    = "delete"
	dirPrefix     = "dir:"
	projectPrefix = "project:"
	sectionPrefix = "sec:"
	newPrefix     = "new:"
	newSection    = sectionPrefix + "new"
	rootSection   = sectionPrefix + "pages"
	hitsSection   = sectionPrefix + "hits"
	notesHits     = sectionPrefix + "notes"
	staleBadge    = "stale"
	timeLayout    = "Jan 2 15:04"
	dayLayout     = "Jan 2"
	clockLayout   = "15:04"
	notesLabel    = "Agent notes"
	copyNode      = "copyPath"
	revealNode    = "reveal"
	emptyText     = "Agents write here as they work: how things work, why they were decided, examples. You can add a page too."
	noFoldersText = "Add a folder to see its wiki."
	homeEmptyText = "Agents write here as they work: plans, lists and notes for your life outside projects."

	actionNew      = "newPage"
	actionOpened   = "opened"
	actionOpenDoc  = "openDoc"
	actionOpenFile = "openFile"
	actionOpenCard = "openCard"
	actionDetach   = "detach"
	actionCopy     = "copyPath"
	actionReveal   = "reveal"
	actionDelete   = "delete"
	actionEdit     = "edit"
	actionRestore  = "restore"

	byState      = "updatedBy"
	projectState = "project"
)

const folderPageIcon = "list.bullet.rectangle.portrait"

var indexNames = []string{"index.md", "README.md"}

type projectView struct {
	Name  string
	Pages []Page
}

type recentRow struct {
	Project string
	Page    Page
}

type hitRow struct {
	Project string
	Hit     Hit
}

type sidebarData struct {
	Projects []projectView
	New      []recentRow
	Now      time.Time
	Query    string
	Hits     []hitRow
	Reader   reader
}

type pageScreenData struct {
	ID       string
	Project  string
	Page     Page
	HTML     string
	DeskHTML string
	Artifact bool
	Path     string
	Anchor   string
	Cards    []factoryapi.CardRef
	Now      time.Time
	Index    bool
	Edit     string
	Reader   reader
	EditTip  string
}

type historyScreenData struct {
	Changes    []Change
	Change     string
	Total      int
	Diff       string
	CanRestore bool
}

func pageID(project, page string) string {
	return project + "/" + page
}

func splitID(id string) (string, string, bool) {
	return strings.Cut(id, "/")
}

func sidebarView(d sidebarData) sdui.Node {
	search := sdui.WithLive(sdui.TextField(searchNode, d.Query, "Search wiki"))
	search.On = map[string]sdui.Action{sdui.OnChange: {Do: sdui.DoReplace, Route: routeList, Params: map[string]any{"search": sdui.X("field('" + searchNode + "')")}}}
	body := sdui.Empty("No pages yet")
	if items := pageItems(d); len(items) > 0 {
		params := map[string]any{"page": sdui.X("coalesce(item.mirrorOf, item.id)")}
		if d.Query != "" {
			params["find"] = d.Query
		}
		body = sdui.WithRowMenu(sdui.Tree(pagesNode, items, ""), pageMenu(d.Reader)...)
		body.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(routePage, params, sdui.X("item.label"))}
	} else if d.Query != "" {
		body = sdui.Empty("No match for \u201c" + d.Query + "\u201d")
	}
	return sdui.VStack(sidebarHead(d), search, sdui.Scroll(sdui.VStack(body)))
}

func sidebarHead(d sidebarData) sdui.Node {
	add := sdui.WithIconOnly(sdui.WithVariant(newButton(), sdui.VariantGhost))
	var head []sdui.Node
	if n := pageCount(d.Projects); n > 0 {
		head = append(head, sdui.MutedText(plural.N(n, "page")))
	}
	return sdui.WithPhoneOnly(sdui.HStack(append(head, sdui.Spacer(), add)...))
}

func pageCount(projects []projectView) int {
	n := 0
	for _, p := range projects {
		for _, pg := range p.Pages {
			if !pg.Shadow {
				n++
			}
		}
	}
	return n
}

func pageItems(d sidebarData) []sdui.TreeItem {
	if d.Query != "" {
		return hitItems(d)
	}
	var top []sdui.TreeItem
	if len(d.New) > 0 {
		top = append(top, section(newSection, "New to you", len(d.New), newItems(d)))
	}
	var groups []sdui.TreeItem
	for _, p := range d.Projects {
		items := folderItems(p.Name, "", p.Pages, len(d.Projects) == 1, d.Now)
		if len(d.Projects) == 1 {
			return append(top, rootPages(items, len(top) > 0)...)
		}
		if len(items) > 0 {
			groups = append(groups, sdui.TreeItem{ID: projectPrefix + p.Name, Label: p.Name, Icon: "book.closed", HasChildren: true, Expanded: true, Action: true, Children: items})
		}
	}
	return append(top, groups...)
}

func section(id, label string, count int, children []sdui.TreeItem) sdui.TreeItem {
	return sdui.TreeItem{ID: id, Label: label, Detail: strconv.Itoa(count), HasChildren: true, Expanded: true, Action: true, Children: children}
}

func rootPages(items []sdui.TreeItem, labelled bool) []sdui.TreeItem {
	n := 0
	for n < len(items) && !strings.HasPrefix(items[n].ID, dirPrefix) {
		n++
	}
	if !labelled || n == 0 {
		return items
	}
	pages := section(rootSection, "Pages", n, items[:n])
	pages.Detail = ""
	return append([]sdui.TreeItem{pages}, items[n:]...)
}

func newItems(d sidebarData) []sdui.TreeItem {
	items := make([]sdui.TreeItem, 0, len(d.New))
	for _, r := range d.New {
		id := pageID(r.Project, r.Page.Path)
		items = append(items, sdui.TreeItem{ID: newPrefix + id, MirrorOf: id, Activity: pageActivityID(id), Label: r.Page.Title, Icon: "circlebadge.fill", Tone: "accent", DetailTone: "neutral", Detail: r.Page.By + " · " + shortTime(r.Page.Updated, d.Now), Truncate: "tail", Lines: rowLines})
	}
	return items
}

func hitItems(d sidebarData) []sdui.TreeItem {
	var pages, notes []sdui.TreeItem
	for _, h := range d.Hits {
		it := sdui.TreeItem{ID: pageID(h.Project, h.Hit.Page), Activity: pageActivityID(pageID(h.Project, h.Hit.Page)), Label: h.Hit.Title, Icon: pageIcon(h.Hit.Page), Detail: snippetAround(h.Hit.Snippet, d.Query), Truncate: "tail", Lines: rowLines}
		if slices.ContainsFunc(projectPages(d.Projects, h.Project), func(p Page) bool { return p.Report && p.Path == h.Hit.Page }) {
			it.MenuOff = []string{actionDelete}
		}
		if isShadow(h.Hit.Page) {
			notes = append(notes, it)
			continue
		}
		pages = append(pages, it)
	}
	var out []sdui.TreeItem
	if len(pages) > 0 {
		out = append(out, section(hitsSection, "Pages", len(pages), pages))
	}
	if len(notes) > 0 {
		out = append(out, section(notesHits, notesLabel, len(notes), notes))
	}
	return out
}

func snippetAround(snippet, query string) string {
	re := termsPattern(query)
	if re == nil {
		return snippet
	}
	loc := re.FindStringIndex(snippet)
	if loc == nil {
		return snippet
	}
	if loc[0] == 0 {
		return snippet
	}
	return "…" + snippet[loc[0]:]
}

func shortTime(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	if y, m, d := at.Date(); y == now.Year() && m == now.Month() && d == now.Day() {
		return at.Format(clockLayout)
	}
	return at.Format(dayLayout)
}

func folderItems(project, dir string, pages []Page, labels bool, now time.Time) []sdui.TreeItem {
	files, byDir := group(dir, pages)
	leaves := make([]sdui.TreeItem, 0, len(files))
	for _, pg := range files {
		leaves = append(leaves, pageItem(project, pg, now))
	}
	dirs := slices.Sorted(maps.Keys(byDir))
	items := make([]sdui.TreeItem, 0, len(dirs)+len(leaves))
	var notes []sdui.TreeItem
	for _, name := range dirs {
		full := dir + name
		inside, idx, ok := withoutIndex(full, byDir[name])
		if ok && len(inside) == 0 {
			leaves = append(leaves, indexItem(project, idx, now))
			continue
		}
		id := dirPrefix + pageID(project, full)
		g := sdui.TreeItem{ID: id, Label: name, HasChildren: true, Expanded: full != shadowDir, Action: true}
		if full == shadowDir {
			g.Label = notesLabel
		}
		var first []sdui.TreeItem
		switch {
		case ok && labels && dir == "":
			first = []sdui.TreeItem{indexItem(project, idx, now)}
		case ok:
			page := indexItem(project, idx, now)
			g.Label, g.Icon, g.MirrorOf, g.Truncate, g.Badges, g.Action = page.Label, page.Icon, page.ID, page.Truncate, page.Badges, false
		}
		g.Children, g.Count = append(first, folderItems(project, full+"/", inside, labels, now)...), len(first)+len(inside)
		if full == shadowDir {
			notes = append(notes, g)
			continue
		}
		items = append(items, g)
	}
	if dir == "" {
		return append(append(leaves, items...), notes...)
	}
	return append(append(items, leaves...), notes...)
}

func indexItem(project string, pg Page, now time.Time) sdui.TreeItem {
	it := pageItem(project, pg, now)
	it.Icon = folderPageIcon
	return it
}

func group(dir string, pages []Page) ([]Page, map[string][]Page) {
	var files []Page
	byDir := map[string][]Page{}
	for _, pg := range pages {
		if sub, _, ok := strings.Cut(strings.TrimPrefix(pg.Path, dir), "/"); ok {
			byDir[sub] = append(byDir[sub], pg)
			continue
		}
		files = append(files, pg)
	}
	return files, byDir
}

func withoutIndex(folder string, pages []Page) ([]Page, Page, bool) {
	idx, ok := indexPage(folder, pages)
	if !ok {
		return pages, Page{}, false
	}
	return slices.DeleteFunc(slices.Clone(pages), func(pg Page) bool { return pg.Path == idx.Path }), idx, true
}

func indexPage(folder string, pages []Page) (Page, bool) {
	if isShadow(folder) {
		return Page{}, false
	}
	for _, name := range indexNames {
		if i := slices.IndexFunc(pages, func(pg Page) bool { return pg.Path == folder+"/"+name }); i >= 0 {
			return pages[i], true
		}
	}
	return Page{}, false
}

func pageItem(project string, pg Page, now time.Time) sdui.TreeItem {
	it := sdui.TreeItem{ID: pageID(project, pg.Path), Label: pg.Title, Icon: pageIcon(pg.Path), Truncate: "tail", Activity: pageActivityID(pageID(project, pg.Path)), Lines: rowLines}
	if !pg.Updated.IsZero() {
		it.Second = shortTime(pg.Updated, now)
	}
	if pg.Report {
		it.MenuOff = []string{actionDelete}
	}
	if pg.Stale {
		it.Badges = []sdui.HeaderBadge{{Text: staleBadge, Tone: "warning"}}
	}
	return it
}

func pageIcon(page string) string {
	switch strings.ToLower(path.Ext(page)) {
	case ".html", ".htm":
		return "play.rectangle"
	case ".mmd":
		return "point.3.connected.trianglepath.dotted"
	}
	return "doc.text"
}

func newButton() sdui.Node {
	return editing(onTap(sdui.Button(newNode, "New page", "plus"), press(actionNew, "New page", "add a page")))
}

// editing marks a control that only a person who may change the wiki gets.
func editing(n sdui.Node) sdui.Node {
	n.Right = contract.RightAgentPrompt
	return n
}

// press is an event that a client without the computer refuses in the words of the plugin.
func press(action, title, cant string) sdui.Action {
	return sdui.Action{Do: sdui.DoEvent, Action: action, Title: title, Cant: cant, Offline: sdui.OfflineRefuse}
}

func pagePress(action, title, cant string, value map[string]any) sdui.Action {
	a := press(action, title, cant)
	a.Value = value
	return a
}

func editButton(d pageScreenData, variant string) []sdui.Node {
	if d.Edit == "" || d.Page.Report {
		return nil
	}
	edit := onTap(sdui.Button(editNode, d.Edit, "pencil"), press(actionEdit, d.Edit, "edit this page"))
	return []sdui.Node{editing(sdui.WithShortcut(sdui.WithVariant(sdui.WithHelp(edit, d.EditTip), variant), "e"))}
}

func onTap(b sdui.Node, a sdui.Action) sdui.Node {
	b.On = map[string]sdui.Action{sdui.OnTap: a}
	return b
}

func placeButton(id, label, icon, key string, a sdui.Action) sdui.Node {
	return sdui.WithShortcut(sdui.WithVariant(onTap(sdui.Button(id, label, icon), a), sdui.VariantSecondary), key)
}

func backButton(id, key string) sdui.Node {
	return placeButton(id, "Back to page", "chevron.left", key, sdui.Action{Do: sdui.DoPop})
}

func onTouch(nodes ...sdui.Node) []sdui.Node {
	for i := range nodes {
		nodes[i].When = &sdui.When{Input: "touch"}
	}
	return nodes
}

func pageHeader(d pageScreenData, title, meta string, buttons ...sdui.Node) sdui.Node {
	p := d.Page
	props := sdui.HeaderProps{Meta: meta, Menu: menuFor(p, d.Reader)}
	if p.Stale {
		props.Badges = []sdui.HeaderBadge{{Text: staleBadge, Tone: "warning"}}
	}
	var more []sdui.Node
	if !d.Reader.guest {
		more = append(more, sdui.WithOverflow(sdui.WithCopy(sdui.Button(copyNode, "Copy path", "doc.on.doc"), d.Path)))
	}
	more = append(more, sdui.WithOverflow(onTap(sdui.Button(revealNode, "Reveal in Finder", "folder"), press(actionReveal, "Reveal in Finder", "show this page in Finder"))))
	if !p.Report {
		remove := onTap(sdui.Button(deleteNode, "Delete", "trash"), pagePress(actionDelete, "Delete "+p.Title, "delete this page", map[string]any{"page": d.ID}))
		more = append(more, editing(sdui.WithOverflow(sdui.WithConfirm(sdui.WithVariant(remove, sdui.VariantDanger), deleteAsk(p.Path)))))
	}
	return sdui.WithID(sdui.Header(title, props, append(buttons, onTouch(more...)...)...), headerNode)
}

func noPagesView(text string, canAdd bool) sdui.Node {
	if !canAdd {
		return sdui.Empty(text)
	}
	add := sdui.WithVariant(newButton(), sdui.VariantPrimary)
	return sdui.EmptyState(text, sdui.EmptyProps{Title: "No wiki pages yet", Icon: "book.closed", Action: &add, Center: true})
}

func pageView(d pageScreenData) sdui.Node {
	here := map[string]any{"page": d.ID}
	buttons := append(editButton(d, sdui.VariantPrimary), placeButton(historyNode, "History", "clock.arrow.circlepath", "cmd+y", sdui.Push(routeHistory, here, nil)))
	if len(d.Cards) > 0 {
		label := "Cards"
		if docext.Kind(d.Page.Path) != docext.KindMarkdown {
			label += " · " + strconv.Itoa(len(d.Cards))
		}
		buttons = append(buttons, placeButton(cardsNode, label, "square.grid.3x2", "c", sdui.Push(routeCards, here, nil)))
	}
	header := pageHeader(d, d.Page.Title, d.Project, buttons...)
	header.Bind = map[string]sdui.Expr{"meta": "env.input == 'touch' ? " + byState + " : " + projectState}
	root := sdui.VStack(append([]sdui.Node{header}, pageDocuments(d)...)...)
	if !d.Page.Updated.IsZero() {
		root.ID = "opened"
		root.On = map[string]sdui.Action{sdui.OnAppear: {Do: sdui.DoEvent, Action: actionOpened, Value: map[string]any{"page": d.ID, "at": d.Page.Updated}, Offline: sdui.OfflineQueue}}
	}
	return root
}

func pageDocuments(d pageScreenData) []sdui.Node {
	doc := func(id, body string) sdui.Node {
		p := sdui.DocumentProps{HTML: body, Path: d.Path, Rev: rev([]byte(body)), Anchor: d.Anchor, Size: sdui.SizeFill, Kind: sdui.DocumentMarkdown}
		if d.Artifact {
			p.Kind = sdui.DocumentArtifact
		}
		n := sdui.Document(id, p)
		n.On = map[string]sdui.Action{sdui.OnSelect: sdui.Event(actionOpenDoc), sdui.OnMenu: sdui.Event(actionOpenFile)}
		return n
	}
	if d.DeskHTML == "" {
		return []sdui.Node{doc(docNode, d.HTML)}
	}
	desk := doc(deskDocNode, d.DeskHTML)
	desk.When, desk.Props["column"] = &sdui.When{Input: "pointer"}, sdui.PageColumn
	return append([]sdui.Node{desk}, onTouch(doc(docNode, d.HTML))...)
}

func cardsView(d pageScreenData) sdui.Node {
	buttons := append([]sdui.Node{backButton(cardsNode, "c")}, editButton(d, sdui.VariantSecondary)...)
	return sdui.VStack(pageHeader(d, d.Page.Title+" / Cards", plural.N(len(d.Cards), "card"), buttons...), cardList(d.Cards, d.Reader.reads))
}

func cardList(cards []factoryapi.CardRef, reads bool) sdui.Node {
	if len(cards) == 0 {
		return sdui.Empty("No cards yet")
	}
	items := make([]sdui.Item, 0, len(cards))
	for _, c := range cards {
		row := cardcall.Row(c)
		if reads {
			row.Menu = nil
		}
		items = append(items, row)
	}
	list := sdui.List(cardRowsNode, items, "").WithFocus("none").WithFilter("Filter cards", cardsFilter)
	list.On = map[string]sdui.Action{sdui.OnSelect: {Do: sdui.DoEvent, Action: actionOpenCard, Value: map[string]any{"card": sdui.X("item.id")}, Title: "Open card", Cant: "open this card"}}
	return sdui.Scroll(sdui.WithInset(sdui.VStack(sdui.Keys(cardKeysNode, nil, list)), sdui.InsetPage))
}

func historyView(d pageScreenData, h historyScreenData) sdui.Node {
	buttons := []sdui.Node{backButton(historyNode, "cmd+y")}
	if !d.Page.Report {
		act := pagePress(actionRestore, "Restore "+d.Page.Title, "restore this version", map[string]any{"page": d.ID, "change": h.Change})
		restore := sdui.WithVariant(onTap(sdui.Button(restoreNode, "Restore this version", "arrow.uturn.backward"), act), sdui.VariantSecondary)
		restore = sdui.WithConfirm(restore, "Restore "+d.Page.Path+" to this version? The current text stays in the history.")
		if !h.CanRestore {
			restore = sdui.WithDisabled(restore)
		}
		buttons = append(append(buttons, editing(restore)), editButton(d, sdui.VariantSecondary)...)
	}
	return sdui.VStack(pageHeader(d, d.Page.Title+" / History", historyMeta(h.Changes, h.Total), buttons...), historyBody(d, h))
}

func historyMeta(changes []Change, total int) string {
	if len(changes) == 0 {
		return ""
	}
	if total > len(changes) {
		return "latest " + strconv.Itoa(len(changes)) + " of " + plural.N(total, "change")
	}
	return plural.N(len(changes), "change") + " since " + changes[len(changes)-1].At.Local().Format(dayLayout)
}

func historyBody(d pageScreenData, h historyScreenData) sdui.Node {
	if len(h.Changes) == 0 {
		return sdui.Empty("No changes yet")
	}
	diff := sdui.Document(diffNode, sdui.DocumentProps{HTML: h.Diff, Path: d.Path + "@" + h.Change, Rev: rev([]byte(h.Change+h.Diff)) | 1, Size: sdui.SizeFill, Kind: sdui.DocumentMarkdown})
	changes := sdui.Tree(changesNode, historyItems(h.Changes), h.Change)
	changes.On = map[string]sdui.Action{sdui.OnSelect: {Do: sdui.DoReplace, Route: routeHistory, Params: map[string]any{"page": d.ID, "change": sdui.X("item.id")}}}
	return sdui.Split("horizontal", changes, diff)
}

func historyItems(changes []Change) []sdui.TreeItem {
	var days []sdui.TreeItem
	for i, c := range changes {
		at := c.At.Local()
		id := dayPrefix + at.Format(time.DateOnly)
		if len(days) == 0 || days[len(days)-1].ID != id {
			days = append(days, sdui.TreeItem{ID: id, Label: at.Format(dayLayout), HasChildren: true, Expanded: true, Action: true})
		}
		day := &days[len(days)-1]
		day.Count++
		detail := c.By + " · " + at.Format(clockLayout)
		if i == 0 {
			detail += " · current"
		}
		row := sdui.TreeItem{ID: c.Rev, Label: c.Summary, Detail: detail, Truncate: "tail", Changes: &sdui.Changes{Added: c.Added, Removed: c.Removed}}
		day.Children = append(day.Children, row)
	}
	return days
}

var leadingH1 = regexp.MustCompile(`(?s)^\s*<h1([^>]*)>(.*?)</h1>\s*`)

var idAttr = regexp.MustCompile(`\sid="([^"]*)"`)

var tags = regexp.MustCompile(`<[^>]*>`)

func dropTitle(body, title string) string {
	m := leadingH1.FindStringSubmatchIndex(body)
	if m == nil {
		return body
	}
	if strings.TrimSpace(html.UnescapeString(tags.ReplaceAllString(body[m[4]:m[5]], ""))) != strings.TrimSpace(title) {
		return body
	}
	if id := idAttr.FindStringSubmatch(body[m[2]:m[3]]); id != nil {
		return `<a id="` + id[1] + `"></a>` + body[m[1]:]
	}
	return body[m[1]:]
}

func meta(at time.Time, by string, now time.Time) string {
	if at.IsZero() {
		return "by " + by
	}
	return "updated " + stamp(at, now) + " by " + by
}

func stamp(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	layout := "Jan 2, 2006 15:04"
	switch {
	case at.Year() == now.Year() && at.YearDay() == now.YearDay():
		layout = "15:04"
	case at.Year() == now.Year():
		layout = timeLayout
	}
	return at.Format(layout)
}

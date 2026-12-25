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

	"clubmate/pkg/docext"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/plural"
)

const (
	sidebarSlot   = "wiki.sidebar"
	mainSlot      = "wiki.main"
	searchNode    = "search"
	pagesNode     = "pages"
	headerNode    = "header"
	docNode       = "page"
	changesNode   = "changes"
	newNode       = "new"
	editNode      = "edit"
	historyNode   = "history"
	restoreNode   = "restore"
	cardsNode     = "cards"
	cardKeysNode  = "cardKeys"
	cardsMark     = "cardsMark"
	cardRowsNode  = "cardList/"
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
	Projects   []projectView
	New        []recentRow
	Now        time.Time
	Query      string
	Hits       []hitRow
	AgentNotes bool
	Selected   string
	Collapsed  map[string]bool
}

type mainData struct {
	Mac         bool
	Home        bool
	Project     string
	Page        *Page
	HTML        string
	Path        string
	Kind        string
	Rev         int
	Anchor      string
	ShowHistory bool
	ShowCards   bool
	Cards       []factoryapi.CardRef
	History     []Change
	Now         time.Time
	Change      string
	Total       int
	Diff        string
	CanRestore  bool
	Folded      map[string]bool
	Index       bool
	Edit        string
}

func pageID(project, page string) string {
	return project + "/" + page
}

func splitID(id string) (string, string, bool) {
	return strings.Cut(id, "/")
}

func sidebarView(d sidebarData) sdui.Node {
	search := sdui.WithAction(sdui.WithLive(sdui.TextField(searchNode, d.Query, "Search wiki")), "search")
	items := pageItems(d)
	var body sdui.Node
	switch {
	case len(items) > 0:
		body = sdui.WithRowMenu(sdui.Tree(pagesNode, items, d.Selected), pageMenu()...)
	case d.Query != "":
		body = sdui.Empty("No match for \u201c" + d.Query + "\u201d")
	default:
		body = sdui.Empty("No pages yet")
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
		top = append(top, section(newSection, "New to you", len(d.New), d.Collapsed, newItems(d)))
	}
	var groups []sdui.TreeItem
	for _, p := range d.Projects {
		notesOpen := d.AgentNotes || strings.HasPrefix(d.Selected, pageID(p.Name, shadowDir+"/"))
		items := folderItems(p.Name, "", p.Pages, d.Collapsed, notesOpen, len(d.Projects) == 1, d.Now)
		if len(d.Projects) == 1 {
			return append(top, rootPages(items, len(top) > 0, d.Collapsed)...)
		}
		if len(items) == 0 {
			continue
		}
		id := projectPrefix + p.Name
		g := sdui.TreeItem{ID: id, Label: p.Name, Icon: "book.closed", HasChildren: true, Expanded: !d.Collapsed[id], Action: true}
		if g.Expanded {
			g.Children = items
		}
		groups = append(groups, g)
	}
	return append(top, groups...)
}

func section(id, label string, count int, collapsed map[string]bool, children []sdui.TreeItem) sdui.TreeItem {
	s := sdui.TreeItem{ID: id, Label: label, Detail: strconv.Itoa(count), HasChildren: true, Expanded: !collapsed[id], Action: true}
	if s.Expanded {
		s.Children = children
	}
	return s
}

func rootPages(items []sdui.TreeItem, labelled bool, collapsed map[string]bool) []sdui.TreeItem {
	n := 0
	for n < len(items) && !strings.HasPrefix(items[n].ID, dirPrefix) {
		n++
	}
	if !labelled || n == 0 {
		return items
	}
	pages := section(rootSection, "Pages", n, collapsed, items[:n])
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
			it.MenuOff = []string{deleteNode}
		}
		if isShadow(h.Hit.Page) {
			notes = append(notes, it)
			continue
		}
		pages = append(pages, it)
	}
	var out []sdui.TreeItem
	if len(pages) > 0 {
		out = append(out, section(hitsSection, "Pages", len(pages), d.Collapsed, pages))
	}
	if len(notes) > 0 {
		out = append(out, section(notesHits, notesLabel, len(notes), d.Collapsed, notes))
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

func folderItems(project, dir string, pages []Page, collapsed map[string]bool, notesOpen, labels bool, now time.Time) []sdui.TreeItem {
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
		g := sdui.TreeItem{ID: id, Label: name, HasChildren: true, Expanded: !collapsed[id], Action: true}
		if full == shadowDir {
			g.Label, g.Expanded = notesLabel, notesOpen
		}
		var first []sdui.TreeItem
		switch {
		case ok && labels && dir == "":
			first = []sdui.TreeItem{indexItem(project, idx, now)}
		case ok:
			page := indexItem(project, idx, now)
			g.Label, g.Icon, g.MirrorOf, g.Truncate, g.Badges, g.Action = page.Label, page.Icon, page.ID, page.Truncate, page.Badges, false
		}
		if g.Expanded {
			g.Children = append(first, folderItems(project, full+"/", inside, collapsed, notesOpen, labels, now)...)
		} else {
			g.Detail = strconv.Itoa(len(first) + len(inside))
		}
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
		it.MenuOff = []string{deleteNode}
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
	return sdui.WithAction(sdui.Button(newNode, "New page", "plus"), "new")
}

func editButton(d mainData, variant string) []sdui.Node {
	if d.Edit == "" || d.Page.Report {
		return nil
	}
	return []sdui.Node{sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(editNode, d.Edit, "pencil"), "edit"), variant), "e")}
}

func mainView(d mainData) sdui.Node {
	if d.Page == nil {
		action := sdui.WithVariant(newButton(), sdui.VariantPrimary)
		text := emptyText
		if d.Home {
			text = homeEmptyText
		}
		return sdui.EmptyState(text, sdui.EmptyProps{Title: "No wiki pages yet", Icon: "book.closed", Action: &action, Center: true})
	}
	p := *d.Page
	actions := []sdui.Node{
		sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(historyNode, "History", "clock.arrow.circlepath"), "history"), sdui.VariantSecondary), "cmd+y"),
		sdui.WithOverflow(sdui.WithCopy(sdui.Button(copyNode, "Copy path", "doc.on.doc"), d.Path)),
		sdui.WithOverflow(sdui.WithAction(sdui.Button(revealNode, "Reveal in Finder", "folder"), "reveal")),
		sdui.WithOverflow(sdui.WithConfirm(sdui.WithVariant(sdui.WithAction(sdui.Button(deleteNode, "Delete", "trash"), "delete"), sdui.VariantDanger), deleteAsk(p.Path))),
	}
	props := sdui.HeaderProps{Icon: pageIcon(p.Path), Meta: updatedLine(p, d.Now)}
	if p.Report {
		actions = actions[:len(actions)-1]
	}
	if d.Index {
		props.Icon = folderPageIcon
	}
	if p.Stale {
		props.Badges = []sdui.HeaderBadge{{Text: staleBadge, Tone: "warning"}}
	}
	if d.Mac {
		actions = actions[:1]
		props.Icon, props.Meta, props.Menu = "", d.Project, menuFor(p)
	}
	if d.ShowHistory {
		back := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(historyNode, "Back to page", "chevron.left"), "history"), sdui.VariantSecondary), "cmd+y")
		restore := sdui.WithConfirm(sdui.WithVariant(sdui.WithAction(sdui.Button(restoreNode, "Restore this version", "arrow.uturn.backward"), "restore"), sdui.VariantSecondary), "Restore "+p.Path+" to this version? The current text stays in the history.")
		if !d.CanRestore {
			restore = sdui.WithDisabled(restore)
		}
		props.Meta = historyMeta(d.History, d.Total)
		top := []sdui.Node{back}
		if !p.Report {
			top = append(append(top, restore), editButton(d, sdui.VariantSecondary)...)
		}
		header := sdui.WithID(sdui.Header(p.Title+" / History", props, append(top, actions[1:]...)...), headerNode)
		return sdui.VStack(header, historyBody(d))
	}
	if d.ShowCards {
		back := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(cardsNode, "Back to page", "chevron.left"), "cards"), sdui.VariantSecondary), "c")
		top := append([]sdui.Node{back}, editButton(d, sdui.VariantSecondary)...)
		props.Meta = plural.N(len(d.Cards), "card")
		header := sdui.WithID(sdui.Header(p.Title+" / Cards", props, append(top, actions[1:]...)...), headerNode)
		return sdui.VStack(header, cardList(pageID(d.Project, p.Path), d.Path, d.Cards))
	}
	if len(d.Cards) > 0 {
		label := "Cards"
		if docext.Kind(p.Path) != docext.KindMarkdown {
			label += " · " + strconv.Itoa(len(d.Cards))
		}
		cards := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(cardsNode, label, "square.grid.3x2"), "cards"), sdui.VariantSecondary), "c")
		actions = slices.Insert(actions, 1, cards)
	}
	header := sdui.WithID(sdui.Header(p.Title, props, append(editButton(d, sdui.VariantPrimary), actions...)...), headerNode)
	return sdui.VStack(header, sdui.Document(docNode, sdui.DocumentProps{HTML: d.HTML, Path: d.Path, Rev: d.Rev, Anchor: d.Anchor, Size: sdui.SizeFill, Kind: d.Kind, Column: d.column()}))
}

func (d mainData) column() int {
	if d.Mac && d.Kind == sdui.DocumentMarkdown {
		return pageColumn
	}
	return 0
}

func cardList(page, path string, cards []factoryapi.CardRef) sdui.Node {
	if len(cards) == 0 {
		return sdui.Empty("No cards yet")
	}
	items := make([]sdui.Item, 0, len(cards))
	for _, c := range cards {
		items = append(items, cardcall.Row(c))
	}
	list := sdui.Keys(cardKeysNode, nil, sdui.List(cardRowsNode+page, items, "").WithFocus("none").WithFilter("Filter cards", cardsFilter))
	mark := sdui.Document(cardsMark, sdui.DocumentProps{Path: path + "@cards", Rev: 1, Size: sdui.SizeFit, Kind: sdui.DocumentMarkdown})
	return sdui.Scroll(sdui.WithInset(sdui.VStack(list, mark), sdui.InsetPage))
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

func historyBody(d mainData) sdui.Node {
	if len(d.History) == 0 {
		return sdui.Empty("No changes yet")
	}
	diff := sdui.Document(diffNode, sdui.DocumentProps{HTML: d.Diff, Path: d.Path + "@" + d.Change, Rev: rev([]byte(d.Change+d.Diff)) | 1, Size: sdui.SizeFill, Kind: sdui.DocumentMarkdown})
	return sdui.Split("horizontal", sdui.Tree(changesNode, historyItems(d.History, d.Folded), d.Change), diff)
}

func historyItems(changes []Change, folded map[string]bool) []sdui.TreeItem {
	var days []sdui.TreeItem
	for i, c := range changes {
		at := c.At.Local()
		id := dayPrefix + at.Format(time.DateOnly)
		if len(days) == 0 || days[len(days)-1].ID != id {
			days = append(days, sdui.TreeItem{ID: id, Label: at.Format(dayLayout), HasChildren: true, Expanded: !folded[id], Action: true})
		}
		day := &days[len(days)-1]
		if !day.Expanded {
			day.Detail = strconv.Itoa(len(day.Children) + 1)
		}
		detail := c.By + " · " + at.Format(clockLayout)
		if i == 0 {
			detail += " · current"
		}
		row := sdui.TreeItem{ID: c.Rev, Label: c.Summary, Detail: detail, Truncate: "tail", Changes: &sdui.Changes{Added: c.Added, Removed: c.Removed}}
		day.Children = append(day.Children, row)
	}
	for i := range days {
		if !days[i].Expanded {
			days[i].Children = nil
		}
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

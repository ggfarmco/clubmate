package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
)

const (
	deleteConfirm = "Delete this agent session, its transcript and its checkpoints?"
	deleteTree    = "Delete this agent session and its %d child sessions, their transcripts and checkpoints?"

	menuFromLabel   = "From "
	menuForkedLabel = "Forked from "
	menuNextAside   = "Next Aside"
	menuTitleRunes  = 60
	actFolderMenu   = "folderMenu"
	actAsideMenu    = "asideMenu"
	actChainMenu    = "chainMenu"
	actShowSession  = "showSession"
	doneWord        = "Done"

	contextIcon    = "list.bullet.rectangle"
	transcriptIcon = "bubble.left"
	openReviewIcon = "checklist"
	linkIcon       = "link"
)

// menuIcons are the icons of the first level of the session menu on a phone and an iPad. An action that has an icon elsewhere keeps it.
var menuIcons = map[string]string{
	actStop:         "stop.fill",
	actNoReply:      noReplyIcon,
	actNoReplyBack:  needBackIcon,
	actHandoff:      handoffIcon,
	actOpenReview:   openReviewIcon,
	actCloseReviews: "xmark.rectangle",
	actFolderMenu:   folderIcon,
	actContext:      contextIcon,
	actTimes:        timesIcon,
	actBackToCard:   cardIcon,
	actShowSession:  linkIcon,
	actChainMenu:    linkIcon,
	actAsideNext:    asideIcon,
	actAsideMenu:    asideIcon,
	actNotifyAll:    "bell.and.waves.left.and.right",
	actNotifyNeeds:  "bell.badge",
	actNotifyMuted:  "speaker.slash",
	actClose:        "xmark.circle",
	actArchive:      "archivebox",
	actRestore:      "arrow.uturn.backward",
	actDelete:       "trash",
}

var menuPlaces = map[string]string{actArchive: sdui.MenuEnd, actRestore: sdui.MenuEnd, actDelete: sdui.MenuEnd, actClose: sdui.MenuLast}

var sessionMenuActions = []string{actNoReply, actNoReplyBack, actStop, actContext, actTimes, actOpenReview, actCloseReviews, actBackToCard, actAsideNext}

type notifyChoice struct {
	action string
	policy string
	label  string
}

type objectFacts struct {
	Rec         record
	CloseAsk    string
	CanArchive  bool
	Descendants int
	Review      *reviewProgress
	ContextOpen bool
	Place       string
	Folder      []sdui.MenuEntry
	Parent      string
	Forked      string
	Chain       []chainEntry
	Asides      []*record
	Subagents   int
}

type menuSources struct {
	kids    map[string][]*record
	asides  map[string][]*record
	tools   rowTools
	folders spaceFolders
}

func menuSourcesOf(recs []*record, tools rowTools, folders spaceFolders) menuSources {
	asides := map[string][]*record{}
	for _, rec := range recs {
		if rec.isAside() && !rec.closed() {
			asides[rec.ParentSession] = append(asides[rec.ParentSession], rec)
		}
	}
	for _, list := range asides {
		slices.SortFunc(list, func(x, y *record) int { return y.CreatedAt.Compare(x.CreatedAt) })
	}
	tools.byReal = map[string]string{}
	for _, f := range folders.list {
		tools.byReal[f.real] = f.Path
	}
	return menuSources{kids: kidsOf(recs), asides: asides, tools: tools, folders: folders}
}

func (m menuSources) descendants(id string, seen map[string]bool) int {
	seen[id] = true
	n := 0
	for _, kid := range m.kids[id] {
		if !seen[kid.ID] {
			n += 1 + m.descendants(kid.ID, seen)
		}
	}
	return n
}

func (m menuSources) place(root, branch string) string {
	name := filepath.Base(root)
	if at := m.folders.owner(root).At; at >= 0 {
		name = m.folders.list[at].name
	}
	if branch == "" || branch == name {
		return name
	}
	return name + folderJoin + branch
}

func (a *app) objectFacts(m menuSources, row sessionRow) *objectFacts {
	rec := *row.Rec
	title := func(id string) string {
		s := a.session(id)
		if id == "" || s == nil {
			return ""
		}
		return cmp.Or(s.snapshot().Title, newSessionLabel)
	}
	f := &objectFacts{
		Rec:         rec,
		CloseAsk:    a.closeAsk(rec, m.kids).Message,
		CanArchive:  canArchive(row) && !rec.isAside(),
		Descendants: m.descendants(rec.ID, map[string]bool{}),
		Review:      row.Review,
		Parent:      title(rec.ParentSession),
		Forked:      title(rec.ForkedFrom),
	}
	if s := a.session(rec.ID); s != nil {
		_, _, _, f.Subagents = s.handoffState()
	}
	if title(rec.HandoffFrom) == "" {
		f.Rec.HandoffFrom = ""
	} else {
		f.Chain = a.handoffChain(rec)
	}
	if asides := m.asides[rec.ID]; len(asides) > 0 && a.canAside(rec) {
		f.Asides = asides
	}
	if hasContext(rec) {
		st := a.sessionState(rec.Workspace, rec.ID)
		a.uiMu.Lock()
		f.ContextOpen = st.context
		a.uiMu.Unlock()
	}
	if f.Folder = m.tools.sessionMenu(rec.Worktree); len(f.Folder) > 0 {
		f.Place = m.place(rec.Worktree, row.Branch)
	}
	return f
}

func (r rowTools) sessionMenu(root string) []sdui.MenuEntry {
	if entries, ok := r.built[root]; ok {
		return entries
	}
	var out []sdui.MenuEntry
	if root != "" && pathExists(root) {
		folder := r.folderRoot(root)
		out = r.menu(folder)
		for i := range out {
			out[i].Item = groupPrefix + folder
		}
	}
	if r.built != nil {
		r.built[root] = out
	}
	return out
}

func (r rowTools) folderRoot(root string) string {
	return cmp.Or(r.byReal[gitrepo.Canonical(root)], root)
}

func (r sessionRow) menu() []sdui.MenuEntry {
	if r.Menu == nil {
		return nil
	}
	return objectMenu(*r.Menu)
}

func objectMenu(f objectFacts) []sdui.MenuEntry {
	confirm := deleteConfirm
	if f.Descendants > 0 {
		confirm = fmt.Sprintf(deleteTree, f.Descendants)
	}
	var menu []sdui.MenuEntry
	group := func(entries ...sdui.MenuEntry) {
		if len(entries) > 0 && len(menu) > 0 {
			entries[0].Divider = true
		}
		menu = append(menu, entries...)
	}
	if stopInMenu(f.Rec) {
		group(sdui.MenuEntry{Action: actStop, Label: "Stop", Key: stopKey})
	}
	switch noReplyWay(f.Rec) {
	case noReplyClear:
		group(sdui.MenuEntry{Action: actNoReply, Label: noReplyLabel, Swipe: &sdui.Swipe{Edge: sdui.SwipeTrailing, Icon: noReplyIcon, Tone: toneAccent, Tap: true}})
	case noReplyBack:
		group(sdui.MenuEntry{Action: actNoReplyBack, Label: needBackLabel, Swipe: &sdui.Swipe{Edge: sdui.SwipeTrailing, Icon: needBackIcon, Tone: toneAccent, Tap: true}})
	}
	group(f.workEntries()...)
	if len(f.Folder) > 0 {
		group(sdui.MenuEntry{Action: actFolderMenu, Label: f.Place, Children: f.Folder})
	}
	group(f.lookEntries()...)
	group(f.relatedEntries()...)
	var notify []sdui.MenuEntry
	for _, n := range notifyMenu {
		if n.policy != cmp.Or(f.Rec.Notify, notifyAll) {
			notify = append(notify, sdui.MenuEntry{Action: n.action, Label: n.label})
		}
	}
	group(notify...)
	group(f.endEntries()...)
	group(sdui.MenuEntry{Action: actDelete, Label: "Delete Session", Confirm: confirm, Key: removeKey})
	return menu
}

// headerMenu gives the entries what only the ••• of the open session needs. The rows of the list send the plain menu.
func headerMenu(entries []sdui.MenuEntry) []sdui.MenuEntry {
	out := slices.Clone(entries)
	for i := range out {
		e := &out[i]
		e.Icon, e.Place = menuIcons[e.Action], menuPlaces[e.Action]
		if e.Action == actContext && e.Label == transcriptLabel {
			e.Icon = transcriptIcon
		}
	}
	return out
}

func (f objectFacts) workEntries() []sdui.MenuEntry {
	var out []sdui.MenuEntry
	why := handoffReason(f.Rec, f.Subagents)
	out = append(out, sdui.MenuEntry{Action: actHandoff, Label: handoffLabel, Disabled: why != "", Detail: why})
	if f.Review != nil {
		out = append(out,
			sdui.MenuEntry{Action: actOpenReview, Label: openReviewLabel, Key: openReviewKey},
			sdui.MenuEntry{Action: actCloseReviews, Label: closeReviewsLabel(f.Review), Confirm: closeReviewsAsk(f.Review.Programs), Plain: true})
	}
	return out
}

func (f objectFacts) lookEntries() []sdui.MenuEntry {
	var out []sdui.MenuEntry
	if hasContext(f.Rec) {
		label := contextLabel
		if f.ContextOpen {
			label = transcriptLabel
		}
		out = append(out, sdui.MenuEntry{Action: actContext, Label: label, Key: contextKey})
	}
	if !f.Rec.isAside() && f.Rec.ImportedFrom == "" {
		out = append(out, sdui.MenuEntry{Action: actTimes, Label: timesTitle, Key: timesKey})
	}
	return out
}

func (f objectFacts) relatedEntries() []sdui.MenuEntry {
	var out []sdui.MenuEntry
	if f.Rec.aboutCard() != nil {
		out = append(out, sdui.MenuEntry{Action: actBackToCard, Label: backCardLabel, Key: backCardKey})
	}
	if f.Parent != "" {
		out = append(out, opensSession(menuFromLabel+f.Parent, f.Rec.ParentSession))
	}
	if f.Forked != "" {
		out = append(out, opensSession(menuForkedLabel+f.Forked, f.Rec.ForkedFrom))
	}
	switch {
	case len(f.Chain) > 0:
		chain := sdui.MenuEntry{Action: actChainMenu, Label: chainLabel}
		for i, e := range f.Chain {
			entry := opensSession(fmt.Sprintf("%d. %s", i+1, e.Title), e.Session)
			if e.Session == f.Rec.ID {
				entry.Label, entry.Disabled = entry.Label+" · "+chainThis, true
			}
			chain.Children = append(chain.Children, entry)
		}
		out = append(out, chain)
	case f.Rec.HandoffFrom != "":
		out = append(out, opensSession(handoffEarlier, f.Rec.HandoffFrom))
	}
	next := sdui.MenuEntry{Action: actAsideNext, Label: asideNextLabel, Key: asideNextKey}
	switch n := len(f.Asides); n {
	case 0:
	case 1:
		out = append(out, next)
	default:
		next.Label = menuNextAside
		asides := sdui.MenuEntry{Action: actAsideMenu, Label: fmt.Sprintf(asidesNextLabel, n), Children: []sdui.MenuEntry{next}}
		for i, rec := range f.Asides {
			entry := opensSession(cmp.Or(rec.Title, asidePrefix), rec.ID)
			entry.Divider = i == 0
			asides.Children = append(asides.Children, entry)
		}
		out = append(out, asides)
	}
	return out
}

func (f objectFacts) endEntries() []sdui.MenuEntry {
	var out []sdui.MenuEntry
	if !f.Rec.closed() {
		out = append(out, sdui.MenuEntry{Action: actClose, Label: "Close Session", Confirm: f.CloseAsk, Plain: f.CloseAsk != ""})
	}
	if f.CanArchive {
		out = append(out, sdui.MenuEntry{Action: actArchive, Label: archiveMenu})
	}
	if f.Rec.closed() && ownsTask(f.Rec) {
		out = append(out, sdui.MenuEntry{Action: actRestore, Label: restoreMenu})
	}
	return out
}

func menuEvent(ev pluginsdk.UIEvent) (pluginsdk.UIEvent, bool) {
	if strings.Contains(ev.NodeID, "/") || !slices.Contains(sessionMenuActions, ev.Action) {
		return ev, false
	}
	id, err := treeItemID(ev)
	if err != nil || id == "" {
		return ev, false
	}
	ev.NodeID, ev.Value = strings.TrimPrefix(id, mirrorPrefix)+"/"+ev.Action, nil
	return ev, true
}

func opensSession(label, id string) sdui.MenuEntry {
	return sdui.MenuEntry{Action: actShowSession, Label: clipRunes(label, menuTitleRunes), Item: id}
}

func stopInMenu(rec record) bool {
	return rec.Status == statusWaiting
}

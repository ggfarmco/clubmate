package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/wikiapi"
)

const (
	chatKey         = "chat/"
	codeChatPrefix  = "code:"
	wikiChatContext = "wiki"

	chatPickerNode   = "chat/picker"
	chatSessionsNode = "chat/sessions"
	chatNewNode      = "chat/new"
	chatBackNode     = "chat/back"
	chatHideNode     = "chat/hide"
	panelNode        = "panel"
	ctxChipPrefix    = "ctx/"
	suggestedRow     = "chat/section/suggested"
	openInRow        = "chat/section/open"

	actChatPick = "chatPick"
	actChatNew  = "chatNew"
	actChatBack = "chatBack"
	actChatOpen = "open"

	currentReviewTopic = editorapi.TopicCurrentReview
	reviewOpenCmd      = cmdid.EditorsReview

	reasonOpener    = "opened this review"
	reasonRecipient = "gets this review's comments"
	reasonLast      = "last used here"
	reasonNewest    = "newest"

	suggestedLabel  = "Suggested"
	openInLabel     = "Open in %s"
	newSessionLabel = "New session"
	newReviewLabel  = "New session for this review"
	backLabel       = "All sessions"
	backKey         = "cmd+["
	newKey          = "n"
	noOpenTitle     = "No open sessions in %s"
	noOpenInBranch  = "No open session in %s"
	closedStay      = "Closed sessions stay in Agents"
	pickerTitle     = "Chat"
	pickerSub       = "· pick a session"
	hideLabel       = "Hide chat"
	hideIcon        = "sidebar.right"
	hideKey         = "cmd+b"
	pickerGap       = 8
	filterHint      = "Filter sessions"
	filterMinRows   = 10
	pickerHints     = "↩ open · ↑↓ j k move · N new · / filter"
	emptyHints      = "↩ new session"
	needsYouBadge   = "needs you"
	reviewLabel     = "Review %s"
	pageLabel       = "%s page"
	reviewNote      = "The user has the review %s → %s open in Neovim (worktree %s)."
	pageNote        = "The user is reading the wiki page %s (%s) in Clubmate's Wiki."
)

var (
	reviewNoteRe = noteRe(reviewNote)
	pageNoteRe   = noteRe(pageNote)
)

func noteRe(format string) *regexp.Regexp {
	return regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(format), "%s", "(.+)") + "$")
}

func contextAttachment(text string) (sdui.Attachment, bool) {
	if m := reviewNoteRe.FindStringSubmatch(text); m != nil {
		return sdui.Attachment{Kind: "review", Path: fmt.Sprintf(reviewLabel, shortRev(m[2]))}, true
	}
	if m := pageNoteRe.FindStringSubmatch(text); m != nil {
		return sdui.Attachment{Kind: "page", Path: fmt.Sprintf(pageLabel, m[1])}, true
	}
	return sdui.Attachment{}, false
}

type chatContext struct {
	Slot    string
	Key     string
	Root    string
	Home    string
	Scratch bool
}

type openValue struct {
	Root    string `json:"root"`
	Session string `json:"session"`
	Focus   bool   `json:"focus"`
}

type chatEntry struct {
	Session string `json:"session,omitempty"`
	Picking bool   `json:"picking,omitempty"`
}

type reviewRef struct {
	ID        string
	Worktree  string
	Base      string
	Head      string
	Opener    string
	Recipient string
}

type contextChip struct {
	chip sdui.Attachment
	att  attachment
}

type chatPicker struct {
	Wiki      bool
	Workspace string
	Branch    string
	Root      string
	Recs      []record
	Children  map[string]string
	Suggested string
	Reason    string
	NewLabel  string
	NewNote   string
	Now       time.Time
}

func (cc chatContext) wiki() bool {
	return cc.Slot == wikiChatSlot
}

func (cc chatContext) section() string {
	if cc.wiki() {
		return wikiSection
	}
	return editorSection
}

func chatContextOf(slot string, workspace pluginsdk.Workspace, shown contract.UIScreen) (chatContext, error) {
	home, _, err := workRoot(workspace)
	if slot == wikiChatSlot {
		return chatContext{Slot: slot, Key: wikiChatContext, Root: home}, nil
	}
	if shown.ScratchRoot != "" {
		return chatContext{Slot: codeSlot, Key: codeChatPrefix + shown.ScratchRoot, Root: shown.ScratchRoot, Home: home, Scratch: true}, nil
	}
	if err != nil {
		return chatContext{}, err
	}
	return chatContext{Slot: codeSlot, Key: codeChatPrefix + home, Root: home}, nil
}

func chatSlot(slot string) bool {
	return slot == codeSlot || slot == wikiChatSlot
}

func sameTree(a, b string) bool {
	return a == b || gitrepo.Canonical(a) == gitrepo.Canonical(b)
}

func openRecord(recs []record, sid string) (record, bool) {
	i := slices.IndexFunc(recs, func(r record) bool { return r.ID == sid && !r.closed() })
	if sid == "" || i < 0 {
		return record{}, false
	}
	return recs[i], true
}

func (cc chatContext) holds(rec record) bool {
	return !cc.Scratch || sameTree(cmp.Or(rec.Worktree, cc.Home), cc.Root)
}

func (cc chatContext) sessions(recs []record) []record {
	out := slices.DeleteFunc(slices.Clone(recs), func(r record) bool { return r.closed() || r.isAside() || !cc.holds(r) })
	slices.SortStableFunc(out, func(x, y record) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
	return out
}

func successorOf(recs []record, sid string) string {
	for range continuedHops {
		i := slices.IndexFunc(recs, func(r record) bool { return r.ID == sid })
		if i < 0 || !recs[i].closed() || recs[i].HandoffTo == "" {
			break
		}
		sid = recs[i].HandoffTo
	}
	return sid
}

func columnPick(recs []record, cc chatContext, st chatEntry) (record, bool) {
	if st.Picking {
		return record{}, false
	}
	if st.Session != "" {
		if rec, ok := openRecord(recs, successorOf(recs, st.Session)); !ok || cc.holds(rec) {
			return rec, ok
		}
	}
	sid, _ := suggestChat(cc.sessions(recs), cc, chatEntry{}, nil)
	return openRecord(recs, sid)
}

func columnMenu(recs []record, cc chatContext, shown string, children map[string]string) []sdui.HeaderSession {
	var out []sdui.HeaderSession
	for _, rec := range cc.sessions(recs) {
		if serviceSession(rec) && rec.ID != shown {
			continue
		}
		it := chatPicker{Children: children}.item(rec, "")
		out = append(out, sdui.HeaderSession{ID: rec.ID, Label: it.Label, Icon: it.Icon, Tone: it.Tone})
	}
	return out
}

func suggestChat(recs []record, cc chatContext, st chatEntry, rev *reviewRef) (string, string) {
	if rev != nil && !cc.wiki() {
		if _, ok := openRecord(recs, rev.Opener); ok {
			return rev.Opener, reasonOpener
		}
		if _, ok := openRecord(recs, rev.Recipient); ok {
			return rev.Recipient, reasonRecipient
		}
	}
	if _, ok := openRecord(recs, st.Session); ok {
		return st.Session, reasonLast
	}
	var newest *record
	for i, rec := range recs {
		if !rec.closed() && !serviceSession(rec) && (newest == nil || rec.UpdatedAt.After(newest.UpdatedAt)) {
			newest = &recs[i]
		}
	}
	if newest == nil {
		return "", ""
	}
	return newest.ID, reasonNewest
}

func pickerView(pk chatPicker) sdui.Node {
	open := slices.DeleteFunc(slices.Clone(pk.Recs), func(r record) bool { return r.closed() || serviceSession(r) && r.ID != pk.Suggested })
	newButton := func(variant string) sdui.Node {
		return sdui.WithKeyCap(sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(chatNewNode, pk.NewLabel, "plus"), actChatNew), variant), newKey))
	}
	if len(open) == 0 {
		add := newButton(sdui.VariantPrimary)
		text := strings.TrimSuffix(pk.NewNote, ".") + "."
		props := sdui.EmptyProps{Title: fmt.Sprintf(noOpenTitle, pk.Workspace), Icon: "bubble.left.and.bubble.right", Note: closedStay, NoteSection: sectionID, Action: &add}
		if pk.Branch != "" {
			props.Title, props.Note, props.NoteSection = fmt.Sprintf(noOpenInBranch, pk.Branch), "", ""
		}
		empty := sdui.EmptyState("A new session "+lowerFirst(text), props)
		return sdui.WithHints(sdui.WithAction(sdui.Keys(chatPickerNode, []string{newKey}, sdui.VStack(pickerHeader(pk.Wiki), empty)), actChatNew), emptyHints)
	}
	slices.SortStableFunc(open, func(x, y record) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
	var items []sdui.Item
	if i := slices.IndexFunc(open, func(r record) bool { return r.ID == pk.Suggested }); i >= 0 {
		items = append(items, sdui.Item{ID: suggestedRow, Label: suggestedLabel, Section: true}, pk.item(open[i], pk.Reason))
		open = slices.Delete(open, i, i+1)
	}
	if len(open) > 0 {
		items = append(items, sdui.Item{ID: openInRow, Label: fmt.Sprintf(openInLabel, cmp.Or(pk.Branch, pk.Workspace)), Detail: strconv.Itoa(len(open)), Section: true})
		for _, rec := range open {
			items = append(items, pk.item(rec, pk.worktreeOf(rec)))
		}
	}
	list := sdui.WithAction(sdui.List(chatSessionsNode, items, ""), actChatPick).WithFocus(pk.Suggested).WithFilter(filterHint, filterMinRows)
	foot := sdui.WithInset(sdui.WithGap(sdui.VStack(sdui.WithFill(newButton(sdui.VariantSecondary)), sdui.MutedText(pk.NewNote)), 6), sdui.InsetFoot)
	return sdui.WithHints(sdui.WithAction(sdui.Keys(chatPickerNode, []string{newKey}, sdui.VStack(pickerHeader(pk.Wiki), list, sdui.Divider(), foot)), actChatNew), pickerHints)
}

func pickerHeader(wiki bool) sdui.Node {
	return sdui.WithNotes(chatBar(sdui.StrongText(pickerTitle), sdui.WithLines(sdui.MutedText(pickerSub), 1), sdui.Spacer(), hideButton(wiki)))
}

func chatBar(children ...sdui.Node) sdui.Node {
	return sdui.WithInset(sdui.WithGap(sdui.HStack(children...), pickerGap), sdui.InsetBar)
}

func hideButton(wiki bool) sdui.Node {
	b := sdui.WithIconOnly(sdui.WithVariant(sdui.Button(chatHideNode, hideLabel, hideIcon), sdui.VariantGhost))
	if wiki {
		b = sdui.WithHint(b, hideKey)
	}
	return sdui.WithClientAction(b, sdui.ClientHideChat)
}

func serviceSession(rec record) bool {
	return rec.restricted() || rec.Run != nil || rec.GateFor != nil
}

func (pk chatPicker) item(rec record, lead string) sdui.Item {
	display := displayStatus(rec, pk.Children[rec.ID])
	it := sdui.Item{
		ID:      rec.ID,
		Label:   cmp.Or(rec.Title, newSessionLabel),
		Icon:    cmp.Or(statusIcons[display], statusIcons[statusIdle]),
		Tone:    statusTones[display],
		Caption: strings.Join(nonEmpty(lead, agentsapi.AgeText(rec.UpdatedAt, pk.Now)), " · "),
	}
	if needsYou(rec) {
		it.Icon, it.Tone, it.Badge = statusIcons[statusWaiting], statusTones[statusWaiting], needsYouBadge
	}
	return it
}

func (pk chatPicker) worktreeOf(rec record) string {
	if rec.Worktree == "" || sameTree(rec.Worktree, pk.Root) {
		return ""
	}
	return filepath.Base(rec.Worktree)
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func reviewChipLabel(rev reviewRef, branch string) string {
	head := rev.Head
	if head == "" || commitID(head) {
		head = cmp.Or(branch, shortRev(head))
	}
	return fmt.Sprintf(reviewLabel, head)
}

func commitID(rev string) bool {
	return len(rev) == 40 && strings.Trim(rev, "0123456789abcdef") == ""
}

func shortRev(rev string) string {
	if commitID(rev) {
		return rev[:7]
	}
	return rev
}

func newSessionNote(branch, file string, rev *reviewRef, page *wikiapi.Page) string {
	starts := "Starts on " + cmp.Or(branch, "this worktree")
	switch {
	case rev != nil:
		return starts + " with this review"
	case page != nil:
		return starts + " and sees the page " + cmp.Or(page.Title, page.Page)
	case file != "":
		return starts + " and sees " + filepath.Base(file)
	}
	return starts
}

func (a *app) chatState(ctx context.Context, workspaceID, key string) (chatEntry, error) {
	all, err := a.chatStates(ctx, workspaceID)
	return all[key], err
}

func (a *app) chatStates(ctx context.Context, workspaceID string) (map[string]chatEntry, error) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	read, chat := p.chatRead, maps.Clone(p.chat)
	a.uiMu.Unlock()
	if read {
		return chat, nil
	}
	found, err := a.host.StorageGet(ctx, chatKey+workspaceID, &chat)
	if err != nil {
		return nil, err
	}
	if !found {
		if chat, err = a.legacyChat(ctx, workspaceID); err != nil {
			return nil, err
		}
	}
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if !p.chatRead {
		p.chat, p.chatRead = chat, true
	}
	return maps.Clone(p.chat), nil
}

func (a *app) legacyChat(ctx context.Context, workspaceID string) (map[string]chatEntry, error) {
	var old map[string]string
	found, err := a.host.StorageGet(ctx, codeKey+workspaceID, &old)
	if err != nil || !found {
		return nil, err
	}
	chat := make(map[string]chatEntry, len(old))
	for root, sid := range old {
		key := codeChatPrefix + root
		if root == wikiChatContext {
			key = wikiChatContext
		}
		chat[key] = chatEntry{Session: sid}
	}
	return chat, a.host.StorageSet(ctx, chatKey+workspaceID, chat)
}

func (a *app) setChatState(ctx context.Context, workspaceID, key string, change func(*chatEntry)) error {
	if _, err := a.chatStates(ctx, workspaceID); err != nil {
		return err
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	e := p.chat[key]
	change(&e)
	if p.chat[key] == e {
		a.uiMu.Unlock()
		return nil
	}
	if p.chat == nil {
		p.chat = map[string]chatEntry{}
	}
	p.chat[key] = e
	chat := maps.Clone(p.chat)
	a.uiMu.Unlock()
	return a.host.StorageSet(ctx, chatKey+workspaceID, chat)
}

func (a *app) chatContextFor(ctx context.Context, workspaceID, slot string) (chatContext, error) {
	workspace, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return chatContext{}, err
	}
	return chatContextOf(slot, workspace, a.shownScreen(workspaceID))
}

func (u *uiState) shownScreen(workspaceID string) contract.UIScreen {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	return u.screens[workspaceID]
}

func (a *app) bindChat(ctx context.Context, workspaceID, slot, sid string) error {
	cc, err := a.chatContextFor(ctx, workspaceID, slot)
	if err != nil {
		return err
	}
	return a.setChatState(ctx, workspaceID, cc.Key, func(e *chatEntry) { e.Session, e.Picking = sid, false })
}

func openArgs(ev pluginsdk.UIEvent) openValue {
	var v openValue
	if ev.Action != actChatOpen || json.Unmarshal(ev.Value, &v) != nil {
		return openValue{}
	}
	return v
}

func (a *app) chatEventContext(ctx context.Context, ev pluginsdk.UIEvent) (chatContext, error) {
	workspace, err := a.host.GetWorkspace(ctx, ev.WorkspaceID)
	if err != nil {
		return chatContext{}, err
	}
	shown := a.shownScreen(ev.WorkspaceID)
	shown.ScratchRoot = cmp.Or(openArgs(ev).Root, shown.ScratchRoot)
	return chatContextOf(ev.Slot, workspace, shown)
}

func (a *app) openColumn(ctx context.Context, ev pluginsdk.UIEvent, cc chatContext) error {
	sid := openArgs(ev).Session
	if sid == "" {
		return nil
	}
	s, err := a.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return err
	}
	if !cc.holds(s.snapshot()) {
		return fmt.Errorf("%w: %s", errOtherWorktree, sid)
	}
	return a.setChatState(ctx, ev.WorkspaceID, cc.Key, func(e *chatEntry) { e.Session, e.Picking = sid, false })
}

func (a *app) chatAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	cc, err := a.chatEventContext(ctx, ev)
	if err != nil {
		return err
	}
	switch ev.Action {
	case actChatOpen:
		return a.openColumn(ctx, ev, cc)
	case actChatBack:
		return a.setChatState(ctx, ev.WorkspaceID, cc.Key, func(e *chatEntry) { e.Picking = true })
	case actChatPick:
		id, err := itemID(ev)
		if err != nil {
			return err
		}
		if _, err := a.lookup(ev.WorkspaceID, id); err != nil {
			return err
		}
		return a.setChatState(ctx, ev.WorkspaceID, cc.Key, func(e *chatEntry) { e.Session, e.Picking = id, false })
	}
	rev := a.panelReview(ev.WorkspaceID, cc)
	start := newArgs{byUser: ev.ByUser(pluginsdk.ViaRemote)}
	if !cc.wiki() {
		start.root = cc.Root
	}
	res, err := a.newSession(ctx, a.host, ev.WorkspaceID, "", start)
	if err != nil {
		return err
	}
	if err := a.setChatState(ctx, ev.WorkspaceID, cc.Key, func(e *chatEntry) { e.Session, e.Picking = res.Session, false }); err != nil {
		return err
	}
	if rev == nil {
		return nil
	}
	args := map[string]string{"base": rev.Base, "head": rev.Head, "cwd": rev.Worktree, "from": editorcall.From(ev)}
	if err := a.host.RunCommandFor(ctx, res.Session, reviewOpenCmd, ev.WorkspaceID, args, nil); err != nil {
		fmt.Fprintln(os.Stderr, "agents: open the review for the new session:", err)
	}
	return nil
}

func (a *app) chatFocus(ctx context.Context, ev pluginsdk.UIEvent) error {
	cc, err := a.chatEventContext(ctx, ev)
	if err != nil {
		return err
	}
	st, err := a.chatState(ctx, ev.WorkspaceID, cc.Key)
	if err != nil {
		return err
	}
	sid := st.Session
	if cc.Scratch {
		rec, _ := columnPick(a.list(ev.WorkspaceID), cc, st)
		sid = rec.ID
	}
	if st.Picking || a.session(sid) == nil {
		return a.host.Focus(ctx, ev.WorkspaceID, cc.section(), cc.Slot)
	}
	return a.host.FocusNode(ctx, ev.WorkspaceID, cc.section(), cc.Slot, sid+"/composer")
}

func isChatAction(ev pluginsdk.UIEvent) bool {
	if !chatSlot(ev.Slot) {
		return false
	}
	switch ev.Action {
	case actChatPick, actChatNew, actChatBack:
		return true
	case actChatOpen:
		return ev.NodeID == panelNode
	}
	return false
}

func (u *uiState) setCurrentReview(c editorapi.CurrentReview) bool {
	tree := gitrepo.Canonical(c.Worktree)
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	byTree, ok := u.currentReviews[c.WorkspaceID]
	if u.goneWorkspaces[c.WorkspaceID] || ok && byTree[tree] == c.ID {
		return false
	}
	if !ok {
		byTree = map[string]string{}
		u.currentReviews[c.WorkspaceID] = byTree
	}
	if c.ID == "" {
		delete(byTree, tree)
		return true
	}
	byTree[tree] = c.ID
	return true
}

func (u *uiState) setWikiPage(p wikiapi.Page) bool {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	if u.goneWorkspaces[p.Workspace] || u.wikiPages[p.Workspace] == p {
		return false
	}
	u.wikiPages[p.Workspace] = p
	return true
}

func (a *app) panelReview(workspaceID string, cc chatContext) *reviewRef {
	if cc.wiki() {
		return nil
	}
	a.uiMu.Lock()
	id := a.currentReviews[workspaceID][gitrepo.Canonical(cc.Root)]
	a.uiMu.Unlock()
	if id == "" {
		return nil
	}
	rev, ok := a.reviews.ref(id)
	if !ok {
		return nil
	}
	return &rev
}

func (u *uiState) panelPage(workspaceID string, cc chatContext) *wikiapi.Page {
	if !cc.wiki() {
		return nil
	}
	u.uiMu.Lock()
	page, ok := u.wikiPages[workspaceID]
	u.uiMu.Unlock()
	if !ok || page.Page == "" {
		return nil
	}
	return &page
}

func (a *app) contextChips(workspaceID string, cc chatContext, rec record, branch string) []contextChip {
	if page := a.panelPage(workspaceID, cc); page != nil {
		label := fmt.Sprintf(pageLabel, cmp.Or(page.Title, page.Page))
		return []contextChip{{
			chip: sdui.Attachment{ID: ctxChipPrefix + "page", Kind: "page", Path: label, Context: true, Removable: true},
			att:  attachment{Kind: "page", Path: label, Text: fmt.Sprintf(pageNote, cmp.Or(page.Title, page.Page), page.Page)},
		}}
	}
	if cc.wiki() || !sameTree(rec.Worktree, cc.Root) {
		return nil
	}
	var chips []contextChip
	if file := a.editorFile(workspaceID, cc.Root); file != "" {
		chips = append(chips, contextChip{
			chip: sdui.Attachment{ID: ctxChipPrefix + "file", Kind: "file", Path: relPath(file, rec.Worktree), Context: true, Removable: true},
			att:  attachment{Kind: "file", Path: file},
		})
	}
	if rev := a.panelReview(workspaceID, cc); rev != nil {
		label := reviewChipLabel(*rev, branch)
		chips = append(chips, contextChip{
			chip: sdui.Attachment{ID: ctxChipPrefix + "review", Kind: "review", Path: label, Context: true, Removable: true},
			att:  attachment{Kind: "review", Path: label, Text: fmt.Sprintf(reviewNote, rev.Base, cmp.Or(rev.Head, branch), rev.Worktree)},
		})
	}
	return chips
}

func (c contextChip) content() string {
	return c.att.Path + "\n" + c.att.Text
}

func (a *app) shownChips(workspaceID string, cc chatContext, rec record, branch string) []contextChip {
	st := a.sessionState(workspaceID, rec.ID)
	a.uiMu.Lock()
	off := maps.Clone(st.contextOff)
	a.uiMu.Unlock()
	return slices.DeleteFunc(a.contextChips(workspaceID, cc, rec, branch), func(c contextChip) bool {
		content, ok := off[c.chip.ID]
		return ok && content == c.content()
	})
}

func (a *app) chipContext(ctx context.Context, ev pluginsdk.UIEvent, rec record) (chatContext, bool) {
	if chatSlot(ev.Slot) {
		cc, err := a.chatContextFor(ctx, ev.WorkspaceID, ev.Slot)
		return cc, err == nil
	}
	if kind, _, ok := parseViewSlot(ev.Slot); ok && kind == contract.ActivitySession {
		return viewChatContext(a.shownScreen(ev.WorkspaceID), rec.Worktree)
	}
	return chatContext{}, false
}

func (a *app) panelChips(ctx context.Context, ev pluginsdk.UIEvent, rec record, shown bool) []contextChip {
	cc, ok := a.chipContext(ctx, ev, rec)
	if !ok {
		return nil
	}
	if shown {
		return a.shownChips(ev.WorkspaceID, cc, rec, a.branchOf(ctx, rec))
	}
	return a.contextChips(ev.WorkspaceID, cc, rec, a.branchOf(ctx, rec))
}

func (a *app) panelAttachments(ctx context.Context, ev pluginsdk.UIEvent, rec record) []attachment {
	var atts []attachment
	for _, c := range a.panelChips(ctx, ev, rec, true) {
		atts = append(atts, c.att)
	}
	return atts
}

func (a *app) branchOf(ctx context.Context, rec record) string {
	if rec.Worktree == "" {
		return ""
	}
	return repocache.Label(a.branches.Name(ctx, rec.Workspace, rec.Worktree))
}

func (a *app) renderChat(ctx context.Context, p *workspaceUI, workspace pluginsdk.Workspace, all []record, children map[string]string, shown *screen, slot string) (string, error) {
	cc, err := chatContextOf(slot, workspace, a.shownScreen(workspace.ID))
	if err != nil {
		return "", a.push(ctx, p, workspace.ID, slot, sdui.Empty(err.Error()))
	}
	st, err := a.chatState(ctx, workspace.ID, cc.Key)
	if err != nil {
		return "", err
	}
	rec, ok := openRecord(all, st.Session)
	ok = ok && !st.Picking
	if cc.Scratch {
		rec, ok = columnPick(all, cc, st)
	}
	if s := a.session(rec.ID); ok && s != nil {
		if err := a.setChatState(ctx, workspace.ID, cc.Key, func(e *chatEntry) {
			if *e == st {
				e.Session = rec.ID
			}
		}); err != nil {
			return "", err
		}
		return rec.ID, a.push(ctx, p, workspace.ID, slot, a.panelChat(ctx, workspace, cc, all, s, children, shown))
	}
	recs := all
	if cc.Scratch {
		recs = cc.sessions(all)
	}
	rev := a.panelReview(workspace.ID, cc)
	page := a.panelPage(workspace.ID, cc)
	sid, reason := suggestChat(recs, cc, st, rev)
	branch := repocache.Label(a.branches.Name(ctx, workspace.ID, cc.Root))
	pk := chatPicker{
		Wiki: cc.wiki(), Workspace: workspace.Name, Root: cc.Root, Recs: recs, Children: children,
		Suggested: sid, Reason: reason, NewLabel: newSessionLabel, NewNote: newSessionNote(branch, a.panelFile(workspace.ID, cc), rev, page), Now: time.Now(),
	}
	if cc.Scratch {
		pk.Branch = cmp.Or(branch, filepath.Base(cc.Root))
	}
	if rev != nil {
		pk.NewLabel = newReviewLabel
	}
	return "", a.push(ctx, p, workspace.ID, slot, pickerView(pk))
}

func (a *app) panelChat(ctx context.Context, workspace pluginsdk.Workspace, cc chatContext, recs []record, s *session, children map[string]string, shown *screen) sdui.Node {
	rec := s.snapshot()
	sc := shown
	if sc == nil || sc.View.Session.ID != rec.ID {
		v := a.screen(ctx, workspace.ID, s, children[rec.ID])
		v.Workspace, v.Folders = workspace.Name, workspace
		sc = &v
	}
	branch := a.branchOf(ctx, rec)
	panel := codePanel{
		Wiki:     cc.wiki(),
		Back:     backButton(),
		Worktree: chatPicker{Root: cc.Root}.worktreeOf(rec),
		Chips:    a.shownChips(workspace.ID, cc, rec, branch),
	}
	if !cc.wiki() {
		panel.Sessions = columnMenu(recs, cc, rec.ID, children)
	}
	if sameTree(rec.Worktree, cc.Root) {
		panel.File = a.panelFile(workspace.ID, cc)
	}
	return codeView(recordRefs(recs), *sc, panel)
}

func backButton() sdui.Node {
	return sdui.WithKeyCap(sdui.WithIconOnly(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(chatBackNode, backLabel, "chevron.left"), actChatBack), sdui.VariantGhost), backKey)))
}

func (u *uiState) panelFile(workspaceID string, cc chatContext) string {
	if cc.wiki() {
		return ""
	}
	return u.editorFile(workspaceID, cc.Root)
}

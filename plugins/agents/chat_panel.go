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

func newSessionNote(branch, file string, rev *reviewRef) string {
	starts := "Starts on " + cmp.Or(branch, "this worktree")
	switch {
	case rev != nil:
		return starts + " with this review"
	case file != "":
		return starts + " and sees " + filepath.Base(file)
	}
	return starts
}

func (a *app) chatState(ctx context.Context, workspaceID, key string) (chatEntry, error) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return p.chat[key], nil
}

func (a *app) setChatState(ctx context.Context, workspaceID, key string, change func(*chatEntry)) error {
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
	a.uiMu.Unlock()
	return nil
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
	start := newArgs{byUser: ev.IsOwner()}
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

func pageAttachment(ctx context.Context, h wikiapi.Runner, workspaceID, page string) (attachment, error) {
	found, ok, err := wikiapi.Locate(ctx, h, workspaceID, wikiapi.Where{Page: page})
	if err != nil {
		return attachment{}, fmt.Errorf("check the wiki page %q: %w", page, err)
	}
	if !ok {
		return attachment{}, fmt.Errorf("the wiki has no page %q; nothing is sent", page)
	}
	title := cmp.Or(found.Title, found.Page)
	return attachment{Kind: "page", Path: fmt.Sprintf(pageLabel, title), Text: fmt.Sprintf(pageNote, title, found.Page)}, nil
}

func (a *app) contextChips(workspaceID string, cc chatContext, rec record, branch string) []contextChip {
	if cc.wiki() || !sameTree(rec.Worktree, cc.Root) {
		return nil
	}
	var chips []contextChip
	if file := a.editorFile(workspaceID, cc.Root); file != "" {
		chips = append(chips, fileChip(file, rec.Worktree))
	}
	if rev := a.panelReview(workspaceID, cc); rev != nil {
		chips = append(chips, reviewChip(*rev, branch))
	}
	return chips
}

func reviewChip(rev reviewRef, branch string) contextChip {
	label := reviewChipLabel(rev, branch)
	return contextChip{
		chip: sdui.Attachment{ID: ctxChipPrefix + "review", Kind: "review", Path: label, Context: true, Removable: true},
		att:  attachment{Kind: "review", Path: label, Text: fmt.Sprintf(reviewNote, rev.Base, cmp.Or(rev.Head, branch), rev.Worktree)},
	}
}

func columnReview(p sdui.Params, root string) *reviewRef {
	if p["owner"] != "editor-nvim" || p["base"] == "" {
		return nil
	}
	return &reviewRef{Base: p["base"], Head: cmp.Or(p["head"], "HEAD"), Worktree: root}
}

func columnChips(p sdui.Params, rec record) []contextChip {
	var chips []contextChip
	if file := columnFile(p, rec); file != "" {
		chips = append(chips, fileChip(file, rec.Worktree))
	}
	if rev := columnReview(p, rec.Worktree); rev != nil {
		chips = append(chips, reviewChip(*rev, ""))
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

func (a *app) chipContext(ctx context.Context, ev pluginsdk.UIEvent) (chatContext, bool) {
	if chatSlot(ev.Slot) {
		cc, err := a.chatContextFor(ctx, ev.WorkspaceID, ev.Slot)
		return cc, err == nil
	}
	return chatContext{}, false
}

func (a *app) panelChips(ctx context.Context, ev pluginsdk.UIEvent, rec record, shown bool) []contextChip {
	cc, ok := a.chipContext(ctx, ev)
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

func (a *app) panelChat(ctx context.Context, workspace pluginsdk.Workspace, cc chatContext, recs []record, s *session, children map[string]string) sdui.Node {
	rec := s.snapshot()
	sc := a.screen(ctx, workspace.ID, s, children[rec.ID])
	sc.Workspace, sc.Folders = workspace.Name, workspace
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
	return codeView(recordRefs(recs), sc, panel)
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

// Columns share the live transcript, row paging, attachments and rights with
// agents.session. The subscription retains its original address. Only the
// internal chat lookup uses the resolved child session.
func (d documentRoutes) addColumns(h *pluginsdk.Host) {
	c := &d.a.chatRoutes
	for _, route := range []string{routeAside, routeBeside, routeDiscuss} {
		h.Route(route, d.column)
		if route == routeDiscuss {
			h.OnClose(route, c.closed)
			for _, act := range discussActions {
				h.On(route, act, d.columnAction(c.act))
			}
			continue
		}
		c.registerChat(h, route, d.columnAction)
		h.OnClose(route, c.closed)
		h.Rows(route, func(ctx context.Context, r pluginsdk.RowsRequest) (pluginsdk.Rows, error) {
			p, err := d.columnSession(ctx, r.ScreenRequest)
			if err != nil {
				return pluginsdk.Rows{}, err
			}
			r.Params = p
			return c.rows(ctx, r)
		})
		h.Blob(route, func(ctx context.Context, r pluginsdk.ScreenRequest, ref string) (pluginsdk.Blob, error) {
			p, err := d.columnSession(ctx, r)
			if err != nil {
				return pluginsdk.Blob{}, err
			}
			r.Params = p
			return c.blob(ctx, r, ref)
		})
	}
	for _, act := range []string{actChatNew, actChatPick, actChatBack} {
		h.On(routeBeside, act, d.pickColumn)
	}
	h.On(routeBeside, actStarter, d.columnAction(c.act))
}

func (d documentRoutes) columnSession(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Params, error) {
	p := maps.Clone(r.Params)
	if r.Route == routeAside && p["aside"] != "" {
		p[paramSession] = p["aside"]
	}
	s, err := d.a.chatRoutes.find(ctx, r.WorkspaceID, p)
	if err != nil {
		return nil, err
	}
	rec := s.snapshot()
	switch r.Route {
	case routeAside:
		if !rec.isAside() || rec.closed() || r.Params["aside"] != "" && rec.ParentSession != r.Params[paramSession] {
			return nil, errNotAside
		}
	case routeDiscuss:
		if discussionItem(rec) == "" || discussionItem(rec) != p[paramItem] {
			return nil, errDiscussOver
		}
	case routeBeside:
		switch p["owner"] {
		case "factory":
			if p["ref"] == "" || !worksOnCard(d.a.refs(r.WorkspaceID), p["ref"], rec.ID) {
				return nil, pluginsdk.ErrGone
			}
		case "wiki", "editor-nvim":
			if p["ref"] == "" || p["root"] != "" && !sameTree(rec.Worktree, p["root"]) {
				return nil, pluginsdk.ErrGone
			}
		default:
			return nil, pluginsdk.ErrGone
		}
	}
	return p, nil
}

func (d documentRoutes) columnAction(fn pluginsdk.ActionFunc) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !composerOwner(ev.By, ev.IsOwner()) {
			return sdui.Result{}, errUserAction
		}
		p, err := d.columnSession(ctx, pluginsdk.ScreenRequest{WorkspaceID: ev.WorkspaceID, Route: ev.Route, Params: ev.Params})
		if err != nil {
			return sdui.Result{}, err
		}
		ev.Params = p
		return fn(ctx, ev)
	}
}

func (d documentRoutes) column(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if r.Route == routeBeside && r.Params[paramSession] == "" {
		return d.picker(ctx, r)
	}
	p, err := d.columnSession(ctx, r)
	if err != nil {
		return sdui.Screen{}, err
	}
	s, err := d.a.lookup(r.WorkspaceID, p[paramSession])
	if err != nil {
		return sdui.Screen{}, err
	}
	sc, w, err := d.a.chatRoutes.screenAt(ctx, r, s, p[paramSession])
	if err != nil {
		return sdui.Screen{}, err
	}
	rec := sc.View.Session
	switch r.Route {
	case routeAside:
		sc.Beside, sc.Pinned = true, nil
		if p["form"] == sendBackNode {
			sc.SendBack = d.a.returnForm(rec, sc.View, p)
		}
	case routeDiscuss:
		sc.DiscussBoard, sc.TalkDock = p["board"], columnDock(p, rec)
		node, ok := discussCard(sc, false)
		if !ok {
			return sdui.Screen{}, pluginsdk.ErrGone
		}
		return sdui.Screen{Tree: discussionEvents(node)}, nil
	case routeBeside:
		panel := codePanel{}
		switch p["owner"] {
		case "factory":
			entry := d.a.cardNeeds.asking(r.WorkspaceID, p["ref"])
			if entry.Session == rec.ID {
				sc.OnCard, sc.NoDocOnCard = entry.Request, entry.Doc == agentsapi.AskWaitNone
				sc.View = sc.View.onCard(entry.Request)
			}
		case "wiki":
			panel.Wiki, panel.Back = true, backButton()
		case "editor-nvim":
			panel.Back = backButton()
			panel.File = columnFile(p, rec)
			cc := chatContext{Root: rec.Worktree, Scratch: p["root"] != ""}
			refs := d.a.refs(r.WorkspaceID)
			panel.Sessions = columnMenu(recordValues(refs), cc, rec.ID, childStatuses(refs, d.a.gateRunOpen))
			panel.Chips = columnChips(p, rec)
		}
		sc.Code = &panel
	}
	return d.a.chatRoutes.drawChat(r, sc, w)
}

func columnFile(p sdui.Params, rec record) string {
	if p["owner"] != "editor-nvim" || p["ref"] == p["root"] {
		return ""
	}
	file, err := fileInside(rec.Worktree, p["ref"])
	if err != nil {
		return ""
	}
	return file
}

func (a *app) starterPath(ev pluginsdk.UIEvent, rec record) string {
	if ev.Route == routeBeside {
		return columnFile(ev.Params, rec)
	}
	return a.editorFile(ev.WorkspaceID, rec.Worktree)
}

func fileChip(file, root string) contextChip {
	return contextChip{chip: sdui.Attachment{ID: ctxChipPrefix + "file", Kind: "file", Path: relPath(file, root), Context: true, Removable: true}, att: attachment{Kind: "file", Path: file}}
}

func (d documentRoutes) picker(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	p := r.Params
	if p["owner"] == "factory" {
		return sdui.Screen{Tree: sdui.Empty("")}, nil
	}
	if p["ref"] == "" || p["owner"] != "wiki" && p["owner"] != "editor-nvim" {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	ws, err := d.a.host.GetWorkspace(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	refs := d.a.refs(r.WorkspaceID)
	cc := chatContext{Root: p["root"], Scratch: p["root"] != ""}
	recs := cc.sessions(recordValues(refs))
	rev := columnReview(p, cc.Root)
	sid, reason := suggestChat(recs, cc, chatEntry{}, rev)
	file := ""
	if p["owner"] == "editor-nvim" && p["ref"] != cc.Root {
		file = p["ref"]
	}
	pk := chatPicker{Wiki: p["owner"] == "wiki", Workspace: ws.Name, Root: cc.Root, Recs: recs, Children: childStatuses(refs, d.a.gateRunOpen), Suggested: sid, Reason: reason, NewLabel: newSessionLabel, NewNote: newSessionNote("", file, rev), Now: time.Now()}
	tree := onEach(pickerView(pk), func(n sdui.Node) sdui.Node {
		switch n.ID {
		case chatSessionsNode:
			return onEvent(n, sdui.OnSelect, sdui.Event(actChatPick))
		case chatNewNode, chatPickerNode:
			return onTap(n, sdui.Event(actChatNew))
		}
		return n
	})
	return sdui.Screen{Tree: tree}, nil
}

func (d documentRoutes) pickColumn(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !composerOwner(ev.By, ev.IsOwner()) {
		return sdui.Result{}, errUserAction
	}
	p := maps.Clone(ev.Params)
	if p["owner"] != "wiki" && p["owner"] != "editor-nvim" || p["ref"] == "" {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	switch ev.Action {
	case actChatNew:
		var v startForm
		if json.Unmarshal(ev.Value, &v) == nil && v.Session != "" {
			v.Root = p["root"]
			res, err := startPart(d.a).startOnce(ctx, ev, v)
			if err != nil {
				return sdui.Result{}, err
			}
			p[paramSession] = res.Nav.Replace.Params[paramSession]
			return replaceColumn(routeBeside, p), nil
		}
		return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: routeNew, Params: sdui.Params{"root": p["root"]}}}}, nil
	case actChatPick:
		id, err := itemID(ev)
		if err != nil {
			return sdui.Result{}, err
		}
		p[paramSession] = id
		if _, err = d.columnSession(ctx, pluginsdk.ScreenRequest{WorkspaceID: ev.WorkspaceID, Route: ev.Route, Params: p}); err != nil {
			return sdui.Result{}, err
		}
	case actChatBack:
		delete(p, paramSession)
	}
	return replaceColumn(routeBeside, p), nil
}

func replaceColumn(route string, p sdui.Params) sdui.Result {
	return sdui.Result{Nav: &sdui.Nav{Replace: &sdui.NavTarget{Route: route, Params: p}}}
}

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitrepo"
)

var errAskLinkOutside = errors.New("the file is outside the session's worktree")

const (
	actAskOpen     = "askOpen"
	actAskOpenFile = "openFile"
	actAskOp       = "askOp"
	actAskReopen   = "askReopen"
	askOpPrefix    = "op/"
	askNextOp      = "next"

	askOpenCard   = "card"
	askOpenBar    = "bar"
	askOpenRecord = "record"
	askPromptNode = "prompt"

	askBackLabel    = "Back to the session"
	askSendWord     = "Send answers"
	askCrumbLeaf    = "Ask doc"
	askToggleKey    = "opt+q"
	askBackKey      = "cmd+["
	askDocIcon      = "doc.text"
	askAskingIcon   = "questionmark.bubble"
	askPromptIcon   = "text.quote"
	askAnsweredIcon = "checkmark.circle"
	askClosedIcon   = "xmark.circle"
	askNoteIcon     = "note.text"
	askIconGap      = 6
	askCommentIcon  = "text.bubble"
	askNoteWord     = "note: "
	askDocNoteWord  = "Note for the doc: "
	askUndoIcon     = "arrow.uturn.backward"
	askChangeIcon   = "pencil"
	askUndoCombo    = "cmd+z"
	askNextCombo    = "opt+n"
	askCloseWord    = "Close"
	askWasFormat    = "~~%s~~"
	askArrow        = "→"
	askNextArrow    = "→ "
)

func askOwner(selected string) string {
	if sid, _, ok := parseAskNode(selected); ok {
		return sid
	}
	return selected
}

func askPageID(id string) bool {
	return strings.HasPrefix(id, askPrefix)
}

func (a *app) showsAskPage(workspace, sid string) bool {
	if ui := a.shownScreen(workspace); ui.HasViews() {
		return slices.ContainsFunc(ui.ViewLocals(sectionID), func(local string) bool {
			id, ok := strings.CutPrefix(local, pageLocal)
			return ok && askPageID(id) && askOwner(id) == sid
		})
	}
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return askPageID(p.selected) && askOwner(p.selected) == sid
}

func askOpenNode(sid, request, place string) string {
	return askNodeID(sid, request) + "/" + place
}

func parseAskOpen(node string) (sid, request string, ok bool) {
	sid, rest, ok := parseAskNode(node)
	if !ok {
		return "", "", false
	}
	request, _, ok = strings.Cut(rest, "/")
	return sid, request, ok && request != ""
}

func (a *app) askPageDead(workspace, id string) bool {
	sid, request, ok := parseAskNode(id)
	if !ok {
		return true
	}
	s := a.session(sid)
	if s == nil || s.snapshot().Workspace != workspace {
		return true
	}
	_, err := s.askSnapshot(request)
	return err != nil
}

func (a *app) askPage(ctx context.Context, workspace, id string, infos []sessionInfo) sdui.Node {
	doc, d, err := a.askDocument(ctx, workspace, id, infos)
	if err != nil {
		return sdui.Empty(err.Error())
	}
	s := a.session(askOwner(id))
	leaf := strings.Join(append([]string{askCrumbLeaf}, askWhich(d, askMany(s.askAll()))...), " · ")
	crumb := strings.Join([]string{"Agents", cmp.Or(texts.FirstLine(s.snapshot().Title), "New session"), leaf}, " / ")
	back := sdui.WithAltShortcut(sdui.WithShortcut(sdui.WithAction(sdui.Button(backNode, askBackLabel, "chevron.left"), actBack), askBackKey), askToggleKey)
	return sdui.VStack(sdui.HStack(back, sdui.MutedText(crumb), sdui.Spacer()), doc)
}

func (a *app) askDocument(ctx context.Context, workspace, id string, infos []sessionInfo) (sdui.Node, *askDocState, error) {
	sid, request, ok := parseAskNode(id)
	s := a.session(sid)
	if !ok || s == nil {
		return sdui.Node{}, nil, errAskNoDoc
	}
	d, err := s.askSnapshot(request)
	if err != nil {
		return sdui.Node{}, nil, err
	}
	state := a.askStateOf(ctx, s, d, infos)
	ui := s.askUIView()
	state.Toast, _ = ui.notice(d.Request)
	raw, err := json.Marshal(state)
	if err != nil {
		return sdui.Node{}, nil, err
	}
	focus := a.askFocusOf(workspace, id)
	return sdui.Document(id, sdui.DocumentProps{HTML: d.Doc.Body, Path: cmp.Or(d.Path, id), Size: sdui.SizeFill, Kind: sdui.DocumentAsk, Ask: string(raw), Action: actAsk, Anchor: focus.block, AnchorRev: focus.rev}), d, nil
}

func (a *app) askPageEvent(ctx context.Context, ev pluginsdk.UIEvent) (any, error) {
	if ev.Agent || a.session(ev.Caller) != nil {
		return nil, errUserAction
	}
	if reply, opens, err := a.fileAct(ctx, ev); opens {
		return reply, err
	}
	switch ev.Action {
	case actAsk:
		err := a.askAct(ctx, ev)
		a.kick(ev.WorkspaceID)
		return nil, err
	case actOpenDoc:
		return nil, a.askDocLink(ctx, ev)
	}
	return nil, nil
}

func (a *app) askLink(ev pluginsdk.UIEvent) (s *session, path string, err error) {
	sid, _, ok := parseAskNode(ev.NodeID)
	if !ok {
		return nil, "", errAskNoDoc
	}
	if s, err = a.lookup(ev.WorkspaceID, sid); err != nil {
		return nil, "", err
	}
	return s, path, decode(ev.Value, &path)
}

func (a *app) askDocLink(ctx context.Context, ev pluginsdk.UIEvent) error {
	s, path, err := a.askLink(ev)
	if err != nil {
		return err
	}
	return a.openDocLink(ctx, ev, s.snapshot().ID, path)
}

func fileInside(wt, path string) (string, error) {
	if !filepath.IsAbs(path) || wt == "" || !gitrepo.Within(filepath.Clean(path), filepath.Clean(wt)) {
		return "", fmt.Errorf("%w: %s", errAskLinkOutside, path)
	}
	return filepath.Clean(path), nil
}

func (a *app) openAskPage(ctx context.Context, workspace, sid, request, focus string) error {
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	rev := p.askFocus.rev
	if focus != "" {
		rev = max(rev+1, int(time.Now().UnixMilli()))
	}
	p.askFocus = askFocusAt{page: askNodeID(sid, request), block: focus, rev: rev}
	a.uiMu.Unlock()
	return a.open(ctx, workspace, askNodeID(sid, request))
}

func (a *app) askFocusOf(workspace, id string) askFocusAt {
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if p.askFocus.page != id || p.askFocus.block == "" {
		return askFocusAt{}
	}
	return p.askFocus
}

type askFocusAt struct {
	page  string
	block string
	rev   int
}

func (a *app) askOpenAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	sid, request, ok := parseAskOpen(ev.NodeID)
	if !ok {
		return errAskNoDoc
	}
	s, err := a.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return err
	}
	if _, err := s.askSnapshot(request); err != nil {
		return err
	}
	return a.openAskPage(ctx, ev.WorkspaceID, sid, request, "")
}

func (a *app) askOpAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	sid, request, ok := parseAskOpen(ev.NodeID)
	_, op, cut := strings.Cut(ev.NodeID, "/"+askOpPrefix)
	if !ok || !cut {
		return errAskNoDoc
	}
	s, err := a.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return err
	}
	if op == askNextOp {
		rec := s.snapshot()
		next := askNextOf(rec, a.infos(rec.Workspace))
		if next == nil {
			return errAskNoNext
		}
		return a.reveal(ctx, ev.WorkspaceID, next.Session, a.selectSession)
	}
	if op == askdoc.OpChange {
		copyID, err := a.askChange(s, request)
		if err != nil {
			return err
		}
		return a.openAskPage(ctx, ev.WorkspaceID, sid, copyID, "")
	}
	if err := a.askDispatch(ctx, s, request, askdoc.Event{Op: op}); err != nil {
		return err
	}
	switch op {
	case askdoc.OpUndo, askdoc.OpReopen:
		return a.openAskPage(ctx, ev.WorkspaceID, sid, request, "")
	}
	return nil
}

func (a *app) askReopenAct(ctx context.Context, workspace string, s *session) error {
	d := s.askRejected()
	if d == nil {
		return errAskNoReject
	}
	if err := a.askReopen(s, d.Request); err != nil {
		return err
	}
	return a.openAskPage(ctx, workspace, s.snapshot().ID, d.Request, "")
}

func askOpNode(sid, request, op string) string {
	return askOpenNode(sid, request, askOpPrefix+op)
}

func (a *app) askComposerSend(ctx context.Context, workspace string, s *session, request string) error {
	err := a.askSend(s, request)
	if !errors.Is(err, errAskOpen) {
		return err
	}
	d, snapErr := s.askSnapshot(request)
	if snapErr != nil {
		return snapErr
	}
	focus := ""
	if left := d.Open(); len(left) > 0 {
		focus = left[0].Block
	}
	return a.openAskPage(ctx, workspace, s.snapshot().ID, request, focus)
}

func askContinue(sc screen) string {
	if sc.View.AskBar == nil {
		return ""
	}
	return askSendWord
}

func askEntryNode(sid string, e *askDocEntry) (sdui.Node, bool) {
	switch {
	case e == nil:
		return sdui.Node{}, false
	case e.Card != nil:
		return askCardNode(sid, e.Request, *e.Card), true
	case e.Record != nil:
		return askRecordNode(sid, e.Request, *e.Record), true
	}
	return sdui.Node{}, false
}

func docOnCardNode(sid string, e askDocEntry) (sdui.Node, bool) {
	if e.Record != nil {
		r := *e.Record
		r.Actions = nil
		return askRecordNode(sid, e.Request, r), true
	}
	if e.Card == nil {
		return sdui.Node{}, false
	}
	return askingCard(askToneWarning, askAskingIcon, sdui.StrongText(e.Card.Title), sdui.Text(docOnCard)), true
}

func askBars(id string, bars []string) sdui.Node {
	done := 0
	for _, b := range bars {
		if b != askBarOpen {
			done++
		}
	}
	return sdui.Progress(id, done, len(bars), askToneWarning)
}

func askCardNode(sid, request string, c askCardView) sdui.Node {
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(askOpenNode(sid, request, askOpenCard), c.Open, askDocIcon), actAskOpen), sdui.VariantGhost)
	head := sdui.HStack(askingTitle(c.Head), sdui.Spacer(), open)
	row := sdui.WithGap(sdui.HStack(sdui.Icon(askDocIcon), sdui.VStack(sdui.WithLines(sdui.StrongText(c.Title), 1), sdui.WithLines(sdui.MutedText(c.Line), 2)), sdui.Spacer(), sdui.MutedText(c.Count)), askIconGap)
	n := askingCard(askToneWarning, askAskingIcon, head, row, askBars(askOpenNode(sid, request, askOpenCard)+"/bars", c.Bars))
	n.ID = askOpenNode(sid, request, "entry")
	return n
}

func askBarNode(sid string, b askBarView, keyed bool) sdui.Node {
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(askOpenNode(sid, b.Request, askOpenBar), b.Open, askDocIcon), actAskOpen), sdui.VariantSecondary)
	if keyed {
		open = sdui.WithShortcut(open, askToggleKey)
	}
	n := askingCard(askToneWarning, askAskingIcon, sdui.WithTwoRows(sdui.HStack(sdui.StrongText(b.Title), sdui.WithGap(sdui.HStack(sdui.Spacer(), sdui.MutedText(b.Line), open), askIconGap))))
	n.ID = askOpenNode(sid, b.Request, "dock")
	return n
}

func askActionNode(id string, act askActionView, variant string) sdui.Node {
	icon := ""
	switch act.Op {
	case askdoc.OpUndo:
		icon = askUndoIcon
	case askdoc.OpChange:
		icon = askChangeIcon
	case askdoc.OpReopen:
		icon = askDocIcon
	}
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id, act.Label, icon), actAskOp), variant)
}

func askRecordNode(sid, request string, r askRecordView) sdui.Node {
	icon, tone := askAnsweredIcon, ""
	switch r.State {
	case askdoc.Answered:
	case askdoc.Held:
		tone = askToneSuccess
	default:
		icon = askClosedIcon
	}
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(askOpenNode(sid, request, askOpenRecord), r.Open, askDocIcon), actAskOpen), sdui.VariantGhost)
	tail := []sdui.Node{sdui.Spacer()}
	for _, act := range r.Actions {
		tail = append(tail, askActionNode(askOpNode(sid, request+"/"+askOpenRecord, act.Op), act, sdui.VariantGhost))
	}
	if r.Prompt != "" {
		link := sdui.WithVariant(sdui.Button(askOpenNode(sid, request, askPromptNode), r.PromptLink, askPromptIcon), sdui.VariantGhost)
		tail = append(tail, sdui.WithPopover(link, sdui.Form(askOpenNode(sid, request, askPromptNode)+"/form", sdui.BlockText(r.Prompt))))
	}
	if r.State != askdoc.Held {
		tail = append(tail, open)
	}
	head := sdui.StrongText(r.Head)
	if r.State == askdoc.Held {
		head = sdui.WithGap(sdui.HStack(sdui.WithTone(sdui.Icon(statusIcons[statusRunning]), statusTones[statusRunning]), head), askIconGap)
	}
	children := []sdui.Node{sdui.WithTwoRows(sdui.HStack(head, sdui.HStack(tail...)))}
	for _, row := range r.Rows {
		text := row.Text
		if row.Prefix != "" {
			text = row.Prefix + " " + text
		}
		parts := []sdui.Node{sdui.MutedText(strconv.Itoa(row.Number)), sdui.Badge(row.Header, "")}
		if row.Was != "" {
			parts = append(parts, sdui.Markdown(fmt.Sprintf(askWasFormat, markdownEscaper.Replace(row.Was))), sdui.MutedText(askArrow))
		}
		line := sdui.HStack(append(parts, sdui.WithLines(sdui.Text(text), 2))...)
		if row.Was != "" {
			line = sdui.WithGap(line, askIconGap)
		}
		children = append(children, line)
		if row.Note != "" {
			children = append(children, sdui.WithGap(sdui.HStack(sdui.Icon(askNoteIcon), sdui.WithLines(sdui.MutedText(askNoteWord+row.Note), 2)), askIconGap))
		}
	}
	if r.Reason != "" {
		children = append(children, sdui.WithLines(sdui.Text(r.Reason), 3))
	}
	if r.Sent != "" {
		children = append(children, sdui.MutedText(r.Sent))
	}
	if r.Comments != "" {
		children = append(children, sdui.WithGap(sdui.HStack(sdui.Icon(askCommentIcon), sdui.WithLines(sdui.MutedText(r.Comments), 2)), askIconGap))
	}
	if r.DocNote != "" {
		children = append(children, sdui.WithGap(sdui.HStack(sdui.Icon(askNoteIcon), sdui.WithLines(sdui.MutedText(askDocNoteWord+r.DocNote), 2)), askIconGap))
	}
	n := sdui.WithRows(sdui.Card(tone, icon, children...))
	n.ID = askOpenNode(sid, request, "entry")
	return n
}

func askDockNode(sid string, d askDockView, now time.Time) sdui.Node {
	title := d.Title
	if d.Kind == askDockKindHeld {
		title = fmt.Sprintf(d.Title, agentsapi.AskHoldLeft(d.HoldUntil, now))
	}
	head := []sdui.Node{}
	tone, icon := askToneSuccess, askAnsweredIcon
	switch d.Kind {
	case askDockKindHeld:
		ring := sdui.WithCountdown(sdui.Progress(askOpenNode(sid, d.Request, "ring"), 0, int(d.HoldMs), askToneSuccess), d.HoldUntil, time.Duration(d.HoldMs)*time.Millisecond)
		head = append(head, ring)
		icon = ""
	case askDockKindReason:
		tone, icon = "", askClosedIcon
	}
	head = append(head, sdui.StrongText(title))
	if d.Line != "" {
		head = append(head, sdui.WithLines(sdui.MutedText(d.Line), 1))
	}
	head = append(head, sdui.Spacer())
	if d.Next != nil {
		label, variant := d.Next.Label, sdui.VariantGhost
		if rest, ok := strings.CutPrefix(label, askNextLead); ok {
			head = append(head, sdui.MutedText(strings.TrimSpace(askNextLead)))
			label, variant = askNextArrow+rest, sdui.VariantPrimary
		}
		next := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(askOpNode(sid, d.Request, askNextOp), label, ""), actAskOp), variant), askNextCombo)
		head = append(head, next)
	}
	for _, act := range d.Actions {
		b := askActionNode(askOpNode(sid, d.Request, act.Op), act, sdui.VariantGhost)
		if act.Op == askdoc.OpUndo {
			b = sdui.WithYieldsToText(sdui.WithShortcut(b, askUndoCombo))
		}
		head = append(head, b)
	}
	if d.Close {
		head = append(head, sdui.WithIconOnly(sdui.WithVariant(sdui.WithAction(sdui.Button(askOpNode(sid, d.Request, askdoc.OpSentSeen), askCloseWord, "xmark"), actAskOp), sdui.VariantGhost)))
	}
	n := sdui.Card(tone, icon, sdui.WithTwoRows(sdui.HStack(head...)))
	n.ID = askOpenNode(sid, d.Request, "dock")
	return n
}

func askComposerProps(p *sdui.ComposerProps, c *askComposerView) {
	if c == nil {
		return
	}
	p.SendLabel, p.Caption = c.Send, c.Caption
	if c.Chip != "" {
		p.Lead = &sdui.ComposerLead{Text: c.Chip, Action: actAskReopen, Help: askReopenWord}
	}
}

func (a *app) askLeftLoad(ctx context.Context, p *workspaceUI, workspace string) error {
	if p.askLeftSet {
		return nil
	}
	var stored map[string]string
	if _, err := a.host.StorageGet(ctx, askLeftKey+workspace, &stored); err != nil {
		return err
	}
	if stored == nil {
		stored = map[string]string{}
	}
	p.askLeft, p.askLeftSet = stored, true
	return nil
}

func (a *app) askWaits(workspace, id string) bool {
	sid, request, ok := parseAskNode(id)
	if !ok || a.askPageDead(workspace, id) {
		return false
	}
	d, err := a.session(sid).askSnapshot(request)
	return err == nil && d.Waits()
}

func (a *app) resumeAskPage(ctx context.Context, workspace, sid string) (string, error) {
	p := a.workspaceState(workspace)
	p.askLeftMu.Lock()
	defer p.askLeftMu.Unlock()
	if err := a.askLeftLoad(ctx, p, workspace); err != nil {
		return sid, err
	}
	a.uiMu.Lock()
	restored, old := p.restored, p.selected
	a.uiMu.Unlock()
	if !restored {
		if _, err := a.saved().Get(ctx, selectedKey+workspace, &old); err != nil {
			return sid, err
		}
	}
	before := maps.Clone(p.askLeft)
	if owner, _, ok := parseAskNode(old); ok && sid != old && askOwner(sid) != owner {
		p.askLeft[owner] = old
	} else if ok && sid == owner {
		delete(p.askLeft, owner)
	}
	for owner, page := range p.askLeft {
		if !a.askWaits(workspace, page) {
			delete(p.askLeft, owner)
		}
	}
	resume := ""
	if !pageID(sid) {
		resume = p.askLeft[sid]
	}
	if resume != "" {
		a.uiMu.Lock()
		p.back = sid
		a.uiMu.Unlock()
	}
	if maps.Equal(before, p.askLeft) {
		return cmp.Or(resume, sid), nil
	}
	if err := a.host.StorageSet(ctx, askLeftKey+workspace, p.askLeft); err != nil {
		return sid, err
	}
	return cmp.Or(resume, sid), nil
}

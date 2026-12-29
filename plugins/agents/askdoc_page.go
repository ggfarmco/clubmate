package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	askSendWord     = "Send answers"
	askToggleKey    = "opt+q"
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
	return a.askPageAt(ctx, workspace, id, infos, a.askFocusOf(workspace, id))
}
func (a *app) askPageAt(ctx context.Context, workspace, id string, infos []sessionInfo, focus askFocusAt) sdui.Node {
	doc, d, err := a.askDocument(ctx, workspace, id, infos, true)
	if err == nil && focus.block != "" {
		doc.Props["anchor"], doc.Props["anchorRev"] = focus.block, focus.rev
	}
	if err != nil {
		return sdui.Empty(err.Error())
	}
	s := a.session(askOwner(id))
	back := sdui.HeaderBack{ID: backNode, Label: cmp.Or(texts.FirstLine(s.snapshot().Title), newSessionLabel), Action: actBack}
	state, _ := doc.Props["ask"].(string)
	header, err := agentsapi.AskDocHeader(id, back, []byte(state), askWhich(d, askMany(s.askAll()))...)
	if err != nil {
		return sdui.Empty(err.Error())
	}
	return sdui.VStack(header, doc)
}

func (a *app) askDocument(ctx context.Context, workspace, id string, infos []sessionInfo, bar bool) (sdui.Node, *askDocState, error) {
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
	state.Bar = bar
	raw, err := json.Marshal(state)
	if err != nil {
		return sdui.Node{}, nil, err
	}
	return sdui.Document(id, sdui.DocumentProps{HTML: d.Doc.Body, Path: cmp.Or(d.Path, id), Size: sdui.SizeFill, Kind: sdui.DocumentAsk, Ask: string(raw), Action: actAsk}), d, nil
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
	params := sdui.Params{paramSession: sid, "doc": request}
	if focus != "" {
		params["anchor"] = focus
	}
	if goesTo(ctx, routeAskDoc, params) {
		return nil
	}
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
		copyID, err := a.askChange(ctx, s, request)
		if err != nil {
			return err
		}
		return a.openAskPage(ctx, ev.WorkspaceID, sid, copyID, "")
	}
	if err := a.askDispatch(ctx, s, request, askdoc.Event{Op: op, Key: ev.RequestID, Device: ev.By.Device}); err != nil {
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
	return a.submitDocument(ctx, workspace, s, request, "")
}

func (a *app) submitDocument(ctx context.Context, workspace string, s *session, request, key string) error {
	err := a.holdAnswers(ctx, s, request, key)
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
	return forPrompter(sdui.WithVariant(sdui.WithAction(sdui.Button(id, act.Label, icon), actAskOp), variant))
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

func (a *app) askWaits(workspace, id string) bool {
	sid, request, ok := parseAskNode(id)
	if !ok || a.askPageDead(workspace, id) {
		return false
	}
	d, err := a.session(sid).askSnapshot(request)
	return err == nil && d.Waits()
}

type documentRoutes struct{ a *app }

func (d documentRoutes) add(h *pluginsdk.Host) {
	h.Route(routeAskDoc, d.document)
	for _, route := range []string{routeSession, routeAside, routeBeside} {
		fn := d.a.chatRoutes.pressed(d.submit)
		if route != routeSession {
			fn = d.columnAction(fn)
		}
		h.On(route, actAskSend, fn)
	}
	for _, op := range []string{actAsk, askdoc.OpComment, askdoc.OpNote, actOpenDoc, actBack} {
		h.On(routeAskDoc, op, d.a.chatRoutes.pressed(d.press))
	}
	h.Route(routeMaterials, d.materials)
	h.On(routeMaterials, "material", d.a.chatRoutes.pressed(d.openMaterial))
	d.addColumns(h)
}

func (d documentRoutes) submit(ctx context.Context, e chatAct) (sdui.Result, error) {
	if !namedPerson(e.By, e.IsPerson()) {
		return sdui.Result{}, errAskUser
	}
	sid, doc, ok := parseAskOpen(e.NodeID)
	if !ok || sid != e.Params[paramSession] || e.RequestID == "" {
		return sdui.Result{}, errAskNoDoc
	}
	return sdui.Result{}, d.a.submitDocument(ctx, e.WorkspaceID, e.s, doc, e.RequestID)
}

func (d documentRoutes) document(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	s, err := d.a.chatRoutes.find(ctx, r.WorkspaceID, r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	doc := r.Params["doc"]
	snap, err := s.askSnapshot(doc)
	if err != nil {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	id := askNodeID(r.Params[paramSession], doc)
	asks := snap.Path != "" && d.a.cardNeeds.people.people.HasOthers(r.WorkspaceID, "")
	tree := d.a.askPageAt(ctx, r.WorkspaceID, id, nil, askFocusAt{block: r.Params["anchor"], rev: 1})
	tree = onEach(tree, func(n sdui.Node) sdui.Node {
		if n.ID == id && n.Type == "document" {
			n = agentsapi.AskDocument(n)
			n = onEvent(n, sdui.OnSelect, sdui.Event(actOpenDoc))
			if asks {
				n = sdui.WithAskPerson(n, r.Params[paramSession], snap.Path)
			}
		}
		return n
	})
	return sdui.Screen{Tree: tree}, nil
}

func (d documentRoutes) press(ctx context.Context, e chatAct) (sdui.Result, error) {
	if !namedPerson(e.By, e.IsPerson()) {
		return sdui.Result{}, errAskUser
	}
	sid, doc := e.Params[paramSession], e.Params["doc"]
	if e.Action == actBack {
		return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
	}
	if e.NodeID != askNodeID(sid, doc) {
		return sdui.Result{}, errAskNoDoc
	}
	if e.Action == actOpenDoc {
		return d.a.chatRoutes.openDoc(ctx, e)
	}
	var value askEventText
	if err := decode(e.Value, &value); err != nil {
		return sdui.Result{}, err
	}
	ev := askdoc.Event(value)
	action := agentsapi.AskAction(ev.Op)
	if e.Action != action || e.RequestID == "" {
		return sdui.Result{}, askdoc.ErrOp
	}
	ev.Key, ev.Device = e.RequestID, e.By.Device
	switch ev.Op {
	case askdoc.OpBack:
		return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
	case askdoc.OpOpenFile:
		snap, err := e.s.askSnapshot(doc)
		if err != nil {
			return sdui.Result{}, err
		}
		file, err := excerptFile(snap, ev.X)
		return sdui.Result{Value: file}, err
	}
	res, err := d.a.askHandle(ctx, e.WorkspaceID, sid, doc, ev)
	if err != nil {
		return sdui.Result{}, err
	}
	if err = d.a.host.Invalidate(ctx, e.WorkspaceID, routeAskDoc, nil); err != nil {
		return sdui.Result{}, err
	}
	if res.Request != "" {
		goesToPage(ctx, askNodeID(sid, res.Request))
	}
	switch ev.Op {
	case askdoc.OpSend, askdoc.OpSendNow, askdoc.OpReject, askdoc.OpCancelChange, askdoc.OpDismiss:
		d.a.flowNeedsMoved(e.WorkspaceID)
	}
	switch ev.Op {
	case askdoc.OpSend, askdoc.OpReject, askdoc.OpCancelChange:
		return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
	}
	return sdui.Result{}, nil
}

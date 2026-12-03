package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

var errAskLinkOutside = errors.New("the file is outside the session's worktree")

const (
	actAskOpen     = "askOpen"
	actAskOpenFile = "openFile"

	askOpenCard   = "card"
	askOpenBar    = "bar"
	askOpenRecord = "record"
	askPromptNode = "prompt"

	askBackLabel      = "Back to the session"
	askSendWord       = "Send answers"
	askCrumbLeaf      = "Ask doc"
	askTranscriptNode = "askTranscript"
	askTranscriptWord = "Transcript"
	askTranscriptIcon = "text.bubble"
	askTranscriptKey  = "opt+q"
	askBackKey        = "cmd+["
	askDocIcon        = "doc.text"
	askAskingIcon     = "questionmark.bubble"
	askPromptIcon     = "text.quote"
	askAnsweredIcon   = "checkmark.circle"
	askClosedIcon     = "xmark.circle"
	askNoteIcon       = "note.text"
	askIconGap        = 6
	askCommentIcon    = "text.bubble"
	askNoteWord       = "note: "
	askDocNoteWord    = "Note for the doc: "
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
	sid, request, ok := parseAskNode(id)
	s := a.session(sid)
	if !ok || s == nil {
		return sdui.Empty(errAskNoDoc.Error())
	}
	d, err := s.askSnapshot(request)
	if err != nil {
		return sdui.Empty(err.Error())
	}
	raw, err := json.Marshal(a.askStateOf(ctx, s, d, infos))
	if err != nil {
		return sdui.Empty(err.Error())
	}
	leaf := strings.Join(append([]string{askCrumbLeaf}, askWhich(d, askMany(s.askAll()))...), " · ")
	crumb := strings.Join([]string{"Agents", cmp.Or(firstLine(s.snapshot().Title), "New session"), leaf}, " / ")
	back := sdui.WithShortcut(sdui.WithAction(sdui.Button(backNode, askBackLabel, "chevron.left"), actBack), askBackKey)
	transcript := sdui.WithShortcut(sdui.WithIconOnly(sdui.WithVariant(sdui.WithAction(sdui.Button(askTranscriptNode, askTranscriptWord, askTranscriptIcon), actBack), sdui.VariantGhost)), askTranscriptKey)
	focus := a.askFocusOf(workspace, id)
	doc := sdui.Document(id, sdui.DocumentProps{HTML: d.Doc.Body, Path: cmp.Or(d.Path, id), Size: sdui.SizeFill, Kind: sdui.DocumentAsk, Ask: string(raw), Action: actAsk, Anchor: focus.block, AnchorRev: focus.rev})
	return sdui.VStack(sdui.HStack(back, sdui.MutedText(crumb), sdui.Spacer(), transcript), doc)
}

func (a *app) askPageEvent(ctx context.Context, ev pluginsdk.UIEvent) (any, error) {
	if ev.Agent || a.session(ev.Caller) != nil {
		return nil, errUserAction
	}
	switch ev.Action {
	case actAsk:
		err := a.askAct(ctx, ev)
		a.kick(ev.WorkspaceID)
		return nil, err
	case actOpenDoc, actAskOpenFile:
		return nil, a.askPageLink(ctx, ev)
	}
	return nil, nil
}

func (a *app) askPageLink(ctx context.Context, ev pluginsdk.UIEvent) error {
	sid, _, ok := parseAskNode(ev.NodeID)
	if !ok {
		return errAskNoDoc
	}
	s, err := a.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return err
	}
	var path string
	if err := decode(ev.Value, &path); err != nil {
		return err
	}
	if ev.Action == actOpenDoc {
		return a.openDocLink(ctx, ev.WorkspaceID, sid, path)
	}
	wt := s.snapshot().Worktree
	if !filepath.IsAbs(path) || wt == "" || !inWorktree(path, wt) {
		return fmt.Errorf("%w: %s", errAskLinkOutside, path)
	}
	return a.host.RunCommand(ctx, openCmd, ev.WorkspaceID, pathValue{Path: filepath.Clean(path), Focus: true}, nil)
}

func inWorktree(path, root string) bool {
	path, root = filepath.Clean(path), filepath.Clean(root)
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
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
	if left := d.open(); len(left) > 0 {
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
	head := sdui.HStack(sdui.StrongText(c.Head), sdui.Spacer(), open)
	row := sdui.HStack(sdui.Icon(askDocIcon), sdui.VStack(sdui.WithLines(sdui.StrongText(c.Title), 1), sdui.WithLines(sdui.MutedText(c.Line), 2)), sdui.Spacer(), sdui.MutedText(c.Count))
	n := sdui.Card(askToneWarning, askAskingIcon, head, row, askBars(askOpenNode(sid, request, askOpenCard)+"/bars", c.Bars))
	n.ID = askOpenNode(sid, request, "entry")
	return n
}

func askBarNode(sid string, b askBarView) sdui.Node {
	open := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(askOpenNode(sid, b.Request, askOpenBar), b.Open, askDocIcon), actAskOpen), sdui.VariantSecondary), askTranscriptKey)
	n := sdui.Card(askToneWarning, askAskingIcon, sdui.WithTwoRows(sdui.HStack(sdui.StrongText(b.Title), sdui.HStack(sdui.Spacer(), sdui.MutedText(b.Line), open))))
	n.ID = askOpenNode(sid, b.Request, "dock")
	return n
}

func askRecordNode(sid, request string, r askRecordView) sdui.Node {
	icon, tone := askAnsweredIcon, ""
	if r.State != askAnswered {
		icon = askClosedIcon
	}
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(askOpenNode(sid, request, askOpenRecord), r.Open, askDocIcon), actAskOpen), sdui.VariantGhost)
	tail := []sdui.Node{sdui.Spacer()}
	if r.Prompt != "" {
		link := sdui.WithVariant(sdui.Button(askOpenNode(sid, request, askPromptNode), r.PromptLink, askPromptIcon), sdui.VariantGhost)
		tail = append(tail, sdui.WithPopover(link, sdui.Form(askOpenNode(sid, request, askPromptNode)+"/form", sdui.BlockText(r.Prompt))))
	}
	children := []sdui.Node{sdui.WithTwoRows(sdui.HStack(sdui.StrongText(r.Head), sdui.HStack(append(tail, open)...)))}
	for _, row := range r.Rows {
		text := row.Text
		if row.Prefix != "" {
			text = row.Prefix + " " + text
		}
		line := sdui.HStack(sdui.MutedText(strconv.Itoa(row.Number)), sdui.Badge(row.Header, ""), sdui.WithLines(sdui.Text(text), 2))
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
	return err == nil && d.waits()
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
		if _, err := a.host.StorageGet(ctx, selectedKey+workspace, &old); err != nil {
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

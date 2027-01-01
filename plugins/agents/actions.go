package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	actNew         = "new"
	actNewWith     = "newWith"
	actSelect      = "select"
	actSearch      = "search"
	actExpand      = "expand"
	actCollapse    = "collapse"
	actClose       = "close"
	actDelete      = "delete"
	actHandoff     = "handoff"
	actNotifyAll   = "notifyAll"
	actNotifyNeeds = "notifyNeedsInput"
	actNotifyMuted = "notifyMuted"

	actSend            = "send"
	actStop            = "stop"
	stopKey            = "cmd+."
	actSibling         = "sibling"
	actFolderRemove    = "folderRemove"
	actPermission      = "permission"
	actConnectAnswer   = "connectAnswer"
	actLandAnswer      = "landAnswer"
	actMode            = "mode"
	actConfig          = "config"
	actAttachFile      = "attachFile"
	actAttachSelection = "attachSelection"
	actDetach          = "detach"
	actOpenLocation    = "openLocation"
	actOpenDoc         = "openDoc"
	actOpenSlotHolder  = "openSlotHolder"
	actReview          = "review"
	actReviewed        = "reviewed"
	actShowEarlier     = "showEarlier"
	actShowAll         = "showAll"
	actOpenOutput      = "openOutput"
	actRetry           = "retry"
	actLimitCancel     = "limitCancel"
	actRestore         = "restore"
	actContinue        = "continue"
	actOpenHandoff     = "openHandoff"
	actOpenLaterDoc    = "openLaterDoc"
	actAskSend         = "askSend"
	actSignIn          = "signIn"
	actFirst           = "first"
	actRefused         = "refusedStart"
	actSignInCancel    = "signInCancel"
	actUnqueue         = "unqueue"
	actSendQueued      = "sendQueued"
	actSendNow         = "sendNow"
	actStarter         = "starter"
	actSendAgain       = "sendAgain"
	actStopSubagent    = "stopSubagent"

	handoffToNode = "handoffTo"

	selectionCmd = cmdid.EditorsSelection
	openCmd      = cmdid.EditorOpen
	docsOpenCmd  = cmdid.DocsOpen
	diffviewCmd  = cmdid.EditorsDiffview

	outputDir = "output"
)

var (
	errUnknownAction = errors.New("unknown action")
	errNoSelection   = errors.New("no selection in the editor")
	errNoCheckpoint  = errors.New("no checkpoint to review yet")
	errNoOutput      = errors.New("tool has no output")
	errUserAction    = errors.New("only the user presses this")
	errOtherWorktree = errors.New("the session is not in that worktree")
)

var userActions = []string{actRewind, actPickSelect, actPickStart, actPickCreate, actPickKey, actSend, actAsidePick, actAsideAsk, actAsideQuote, actAsideFull, actAsideBeside, actAsideParent, actAsideNext, actAsideKeep, actAsideClose, actAsideHide, actSendBackOpen, actSendBackDraft, actSendBackFrom, actSendBackSend, actSendBackCancel, actSendBackKey, actPermission, actElicitation, actElicitPick, actElicitDecline, actElicitOpen, actElicitAskDoc, actElicitAskAgain, actElicitAnswerHere, actMode, actConfig, actDelete, actOpenKey, actOpenSendAll, actConnectAnswer, actLandAnswer, actFolderRemove, actFolderTick, actFolderCancel, actFolderConfirm, actRepoFix, actRepoLeave, actArchive, actArchiveTick, actArchiveFolder, actArchiveCancel, actArchiveConfirm, actArchiveClose, actRestore, actCleanupTick, actCleanupGroup, actCleanupShow, actCleanupFilter, actCleanupFolder, actCleanupCancel, actCleanupConfirm, actRemoveRun, actGateDelete, actPhoneNotNow, actSetupFix, actFirst, actRefused, actLast, actNeeds, actQueueUp, actQueueDown, actQueueSkip, actQueueRemove, actOpenLaterDoc, actAsk, actAskSend, actAskOpen, actAskOp, actAskReopen, actOpenLocation, actOpenOutput, actTimes, actCloseReviews, actShowSession, actNoReply, actNoReplyBack}

type sendValue struct {
	Text string    `json:"text"`
	Page *sentPage `json:"page"`
}

type sentPage struct {
	Page string `json:"page"`
}

type modeValue struct {
	Mode string `json:"mode"`
}

type configValue struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

type docsOpenArgs struct {
	Path    string `json:"path"`
	Session string `json:"session"`
}

type idValue struct {
	ID string `json:"id"`
}

type reviewValue struct {
	Turn int `json:"turn"`
}

func (a *app) press(ctx context.Context, ev pluginsdk.UIEvent) (reply any, mine bool, err error) {
	ev, _ = menuEvent(ev)
	if refusedPress(ev, a.session(ev.Caller) != nil) {
		return nil, true, errUserAction
	}
	for _, f := range families {
		if f.reply == nil {
			continue
		}
		if reply, mine, err := f.reply(a, ctx, ev); mine {
			return reply, true, err
		}
	}
	if fn := actFuncOf(ev); fn != nil {
		return nil, false, fn(a, ctx, ev)
	}
	return nil, false, a.sessionEvent(ctx, ev)
}

func (a *app) sessionEvent(ctx context.Context, ev pluginsdk.UIEvent) error {
	sid, rest, _ := strings.Cut(ev.NodeID, "/")
	s, err := a.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return err
	}
	fn := chatFuncOf(ev.Action)
	if fn == nil {
		return fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
	}
	return fn(a, ctx, ev, s, rest)
}

// filePress finds the file that a press opens in the editor.
type filePress struct{ app *app }

// fileFinders name a file for an action, or say that this press opens none.
var fileFinders = map[string]func(p filePress, ev pluginsdk.UIEvent) (file editorapi.OpenArgs, opens bool, err error){
	actOpenLocation: filePress.location,
	actOpenOutput:   filePress.output,
	actAsk:          filePress.excerpt,
	actAskOpenFile:  filePress.docLink,
}

func (a *app) fileAct(ctx context.Context, ev pluginsdk.UIEvent) (reply any, opens bool, err error) {
	find := fileFinders[ev.Action]
	if find == nil {
		return nil, false, nil
	}
	file, opens, err := find(filePress{a}, ev)
	if !opens || err != nil {
		return nil, opens, err
	}
	file.Focus = true
	reply, err = editorcall.Open(ctx, a.host, ev, file)
	return reply, true, err
}

func (p filePress) location(ev pluginsdk.UIEvent) (file editorapi.OpenArgs, opens bool, err error) {
	if err = decode(ev.Value, &file); err != nil || filepath.IsAbs(file.Path) {
		return file, true, err
	}
	sid, _, _ := strings.Cut(ev.NodeID, "/")
	s, err := p.app.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return file, true, err
	}
	file.Path = filepath.Join(s.snapshot().Worktree, file.Path)
	return file, true, nil
}

func (p filePress) output(ev pluginsdk.UIEvent) (file editorapi.OpenArgs, opens bool, err error) {
	sid, node, _ := strings.Cut(ev.NodeID, "/")
	tool, ok := strings.CutPrefix(node, "tool/")
	if !ok {
		return file, true, fmt.Errorf("%w: openOutput on %q", errUnknownAction, ev.NodeID)
	}
	s, err := p.app.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return file, true, err
	}
	file.Path, err = p.app.writeOutput(s, tool)
	return file, true, err
}

func (p filePress) excerpt(ev pluginsdk.UIEvent) (file editorapi.OpenArgs, opens bool, err error) {
	var ae askEventText
	if json.Unmarshal(ev.Value, &ae) != nil || ae.Op != askdoc.OpOpenFile {
		return file, false, nil
	}
	session, request, ok := parseAskNode(ev.NodeID)
	if !ok {
		return file, true, errAskNoDoc
	}
	s, err := p.app.lookup(ev.WorkspaceID, session)
	if err != nil {
		return file, true, err
	}
	d, err := s.askSnapshot(request)
	if err != nil {
		return file, true, err
	}
	file, err = excerptFile(d, ae.X)
	return file, true, err
}

func (p filePress) docLink(ev pluginsdk.UIEvent) (file editorapi.OpenArgs, opens bool, err error) {
	s, path, err := p.app.askLink(ev)
	if err != nil {
		return file, true, err
	}
	file.Path, err = fileInside(s.snapshot().Worktree, path)
	return file, true, err
}

func startAction(action string) bool {
	return action == actFirst || action == actRefused || action == actNew || action == actSetupFix
}

func refusedPress(ev pluginsdk.UIEvent, sessionCaller bool) bool {
	if askFamily.chat[ev.Action] != nil {
		return !namedPerson(ev.By, ev.IsPerson())
	}
	switch ev.Action {
	case actTook, actSendAgain, actUnqueue:
		return !namedPerson(ev.By, ev.IsPerson())
	}
	return (ev.Agent || sessionCaller) && userAction(ev)
}

func userAction(ev pluginsdk.UIEvent) bool {
	return isFolderAction(ev.Action) || slices.Contains(openActions, ev.Action) || slices.Contains(discussActions, verbOf(ev.Action)) || isChatAction(ev) || slices.Contains(userActions, ev.Action)
}

func itemID(ev pluginsdk.UIEvent) (string, error) {
	var id string
	if err := json.Unmarshal(ev.Value, &id); err != nil {
		return "", fmt.Errorf("%s value: %w", ev.Action, err)
	}
	return id, nil
}

func treeItemID(ev pluginsdk.UIEvent) (string, error) {
	id, err := itemID(ev)
	return undup(id), err
}

func (a *app) rowSession(ev pluginsdk.UIEvent) (*session, error) {
	id, err := treeItemID(ev)
	if err != nil {
		return nil, err
	}
	return a.lookup(ev.WorkspaceID, id)
}

func (a *app) start(ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
	number, name, _ := strings.Cut(strings.TrimPrefix(node, starterPrefix), "/")
	n, err := strconv.Atoi(number)
	rec := s.snapshot()
	file := a.starterPath(ev, rec)
	list := starters(file)
	if err != nil || n < 1 || n > len(list) {
		return fmt.Errorf("%w: starter %q", errUnknownAction, node)
	}
	if name != starterFile(file) {
		return pluginsdk.ErrGone
	}
	args := promptArgs{Session: rec.ID, Text: list[n-1].prompt, User: true, ID: ev.RequestID}
	if list[n-1].attach {
		args.Attachments = []attachment{{Kind: "file", Path: file}}
	}
	return a.prompt(ctx, ev.WorkspaceID, args)
}

func (a *app) show(ctx context.Context, ev pluginsdk.UIEvent, sid string) error {
	if chatSlot(ev.Slot) {
		return a.bindChat(ctx, ev.WorkspaceID, ev.Slot, sid)
	}
	return a.showSession(ctx, ev.WorkspaceID, sid)
}

func (a *app) showSession(ctx context.Context, workspaceID, sid string) error {
	if goesToPage(ctx, sid) {
		return nil
	}

	if err := a.openSession(ctx, workspaceID, sid); err != nil {
		return err
	}
	return nil
}

func (u *uiState) addAttachment(st *sessionUI, att attachment) {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	st.nextID++
	st.attachments = append(st.attachments, pendingAttachment{ID: "a" + strconv.Itoa(st.nextID), attachment: att})
}

// sentMessage is what the person sends from a composer. Request names the press, so the message is taken once.
type sentMessage struct {
	Text        string
	Attachments []attachment
	Request     string
	pane        bool
}

func (a *app) send(ctx context.Context, workspaceID string, s *session, m sentMessage) error {
	time.Sleep(a.takeHold)
	sid := s.snapshot().ID
	st := a.sessionState(workspaceID, sid)
	a.uiMu.Lock()
	if m.pane {
		for _, p := range st.attachments {
			m.Attachments = append(m.Attachments, p.attachment)
		}
	}
	a.uiMu.Unlock()
	if strings.TrimSpace(m.Text) == "" && len(m.Attachments) == 0 {
		return nil
	}
	s.userSpoke()
	err := a.prompt(ctx, workspaceID, promptArgs{Session: sid, Text: m.Text, Attachments: m.Attachments, User: true, ID: m.Request})
	if err != nil || !m.pane {
		return err
	}
	a.uiMu.Lock()
	st.attachments, st.contextOff = nil, nil
	st.gen++
	a.uiMu.Unlock()
	return nil
}

func (a *app) writeOutput(s *session, tool string) (string, error) {
	rec := s.snapshot()
	raw, ok := s.tool(tool)
	if !ok {
		return "", fmt.Errorf("%w: tool %q", errNoOutput, tool)
	}
	f, kind, command := parseTool(raw)
	body := toolBody(kind, command, rec.Worktree, f.Content)
	prompt, _ := f.RawInput["prompt"].(string)
	if body == nil && prompt == "" {
		return "", fmt.Errorf("%w: tool %q", errNoOutput, tool)
	}
	body = cmp.Or(body, &sdui.ToolBody{})
	ext := map[string]string{"diff": "diff", "terminal": "log"}[body.Format]
	name := rec.ID + "-" + tool + "." + cmp.Or(ext, "txt")
	if filepath.Base(name) != name {
		return "", fmt.Errorf("%w: tool %q", errNoOutput, tool)
	}
	dir := filepath.Join(a.stateDir, outputDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	text := body.Text
	if prompt != "" {
		text = strings.TrimRight(prompt+"\n\n"+text, "\n")
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func (a *app) review(ctx context.Context, workspaceID, from string, s *session, turn int) error {
	v := s.view(0)
	if turn == 0 {
		turn = firstCheckpoint(v.Turns).Turn
	}
	i := slices.IndexFunc(v.Turns, func(t turnInfo) bool { return t.Turn == turn && t.CheckpointSha != "" })
	if i < 0 {
		return errNoCheckpoint
	}
	args := editorapi.DiffviewArgs{Cwd: v.Session.Worktree, Rev: v.Turns[i].CheckpointSha, Session: v.Session.ID, Turn: turn, From: from}
	return editorcall.Plain(a.host.RunCommand(ctx, diffviewCmd, workspaceID, args, nil))
}

func (a *app) openDocLink(ctx context.Context, ev pluginsdk.UIEvent, sid, path string) error {
	task, isTask := docrender.TaskID(path)
	card, isCard := docrender.CardID(path)
	switch {
	case (isTask || isCard) && !ev.IsPerson():
		return errUserAction
	case isTask:
		return a.revealTask(ctx, ev.WorkspaceID, task)
	case isCard:
		return a.revealCard(ctx, ev.WorkspaceID, card)
	}
	return a.host.RunCommand(ctx, docsOpenCmd, ev.WorkspaceID, docsOpenArgs{Path: path, Session: sid}, nil)
}

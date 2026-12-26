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
	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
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

var userActions = []string{actRewind, actPickSelect, actPickStart, actPickCreate, actPickKey, actSend, actAsidePick, actAsideAsk, actAsideQuote, actAsideFull, actAsideBeside, actAsideParent, actAsideNext, actAsideKeep, actAsideClose, actAsideHide, actSendBackOpen, actSendBackDraft, actSendBackFrom, actSendBackSend, actSendBackCancel, actSendBackKey, actPermission, actElicitation, actElicitPick, actElicitDecline, actElicitOpen, actElicitAskDoc, actElicitAskAgain, actElicitAnswerHere, actMode, actConfig, actDelete, actOpenKey, actOpenSendAll, actConnectAnswer, actLandAnswer, actFolderRemove, actFolderTick, actFolderCancel, actFolderConfirm, actRepoFix, actRepoLeave, actArchive, actArchiveTick, actArchiveFolder, actArchiveCancel, actArchiveConfirm, actArchiveClose, actRestore, actCleanupTick, actCleanupGroup, actCleanupShow, actCleanupFilter, actCleanupFolder, actCleanupCancel, actCleanupConfirm, actRemoveRun, actGateDelete, actPhoneNotNow, actSetupFix, actFirst, actRefused, actJump, actLast, actNeeds, actQueueUp, actQueueDown, actQueueSkip, actQueueRemove, actOpenLaterDoc, actAsk, actAskSend, actAskOpen, actAskOp, actAskReopen, actOpenLocation, actOpenOutput, actTimes, actCloseReviews, actShowSession}

type textValue struct {
	Text string `json:"text"`
}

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

func (a *app) uiEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	select {
	case <-a.loaded:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if graphsSlot(ev.Slot) {
		return a.graphs.UIEvent(ctx, ev)
	}
	if ev.Slot == decideSlot {
		return a.flowEvent(ctx, ev, flowPhone)
	}
	if ev.Slot == awayMainSlot {
		return a.awayEvent(ctx, ev, true)
	}
	if kind, id, ok := parseViewSlot(ev.Slot); ok && kind == contract.ActivityPage && id != openPage && ev.Action != actBack && !startAction(ev.Action) {
		return a.pageEvent(ctx, ev, id)
	}
	if ev.Slot == mainSlot && ev.Action != actBack && !startAction(ev.Action) {
		if selected, ok := a.shownPage(ev.WorkspaceID); ok {
			return a.pageEvent(ctx, ev, selected)
		}
	}
	ev, picked := menuEvent(ev)
	switch ev.Slot {
	case timesSidebarSlot:
		return a.timesSidebarEvent(ev)
	case timesMainSlot:
		return a.timesEvent(ctx, ev, timesPlace{page: a.phoneTimesPage(ev.WorkspaceID), phone: true})
	}
	if (ev.Agent || a.session(ev.Caller) != nil) && userAction(ev) {
		return nil, errUserAction
	}
	if ev.Slot == startSlot {
		return a.phoneStartEvent(ctx, ev)
	}
	if ev.Slot == settingsSlot {
		return nil, a.settingsEvent(ctx, ev)
	}
	switch ev.Action {
	case actJump, actLast, actNeeds:
		return a.jumpEvent(ctx, ev)
	case actSelect:
		if reply := a.openSettings(ev); reply != nil {
			return reply, nil
		}
	}
	if reply, opens, err := a.fileAct(ctx, ev); opens {
		return reply, err
	}
	err := a.act(ctx, ev)
	if picked && err == nil && ev.Slot == sidebarSlot && (ev.Action == actContext || ev.Action == actAsideNext) {
		sid, _, _ := strings.Cut(ev.NodeID, "/")
		a.takeFocusNode(ev.WorkspaceID)
		err = a.showSession(ctx, ev.WorkspaceID, sid)
	}
	if errors.Is(err, errStartKept) {
		return keptReply{Kept: true}, nil
	}
	if a.focusDue(ev) {
		if rerr := a.render(ctx, ev.WorkspaceID); err == nil {
			err = rerr
		}
	} else {
		a.kick(ev.WorkspaceID)
	}
	switch {
	case err != nil:
	case isChatAction(ev) && (ev.Action != actChatOpen || openArgs(ev).Focus):
		err = a.chatFocus(ctx, ev)
	}
	if err != nil {
		return nil, err
	}
	if f := a.takeFocusNode(ev.WorkspaceID); f.node != "" {
		return nil, h.FocusNode(ctx, ev.WorkspaceID, f.section, f.slot, f.node)
	}
	switch focus, sid := a.takeFocusAfter(ev.WorkspaceID); focus {
	case focusQueue:
		return nil, h.Focus(ctx, ev.WorkspaceID, sectionID, pageViewSlot(openPage))
	case focusComposer:
		return nil, a.focusComposer(ctx, ev.WorkspaceID, sid)
	case focusSession:
		if pageID(sid) {
			return nil, h.Focus(ctx, ev.WorkspaceID, sectionID, pageViewSlot(sid))
		}
		return nil, h.FocusNode(ctx, ev.WorkspaceID, sectionID, sessionViewSlot(sid), sid+"/composer")
	}
	if (ev.Slot == gatesSidebarSlot || ev.Slot == gatesMainSlot) && (ev.Action == actGateReview || ev.Action == actGateLanding) {
		sid, err := gateOpens(ev)
		return agentcall.Open(sid, 0), err
	}
	return nil, nil
}

func (a *app) focusDue(ev pluginsdk.UIEvent) bool {
	if isChatAction(ev) && (ev.Action != actChatOpen || openArgs(ev).Focus) {
		return true
	}
	p := a.workspaceState(ev.WorkspaceID)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return p.focusNode.node != "" || p.focusAfter != ""
}

func (a *app) act(ctx context.Context, ev pluginsdk.UIEvent) error {
	if ev.Slot == gatesSidebarSlot || ev.Slot == gatesMainSlot {
		return a.gatesAct(ctx, ev)
	}
	if ev.Slot == sheetSlot {
		if isGateSheetAction(ev.Action) {
			return a.gateSheetAct(ctx, ev)
		}
		if isArchiveAction(ev.Action) {
			return a.archiveSheetAct(ev)
		}
		if isCleanupAction(ev.Action) {
			return a.cleanupSheetAct(ev)
		}
		if isAddReposAction(ev.Action) {
			return a.reposSheetAct(ev)
		}
		return a.folderSheetAct(ev)
	}
	if ev.NodeID == chatHideNode {
		return nil
	}
	if isChatAction(ev) {
		return a.chatAct(ctx, ev)
	}
	if sid, ok := isContextEvent(ev); ok {
		return a.contextAct(ev, sid)
	}
	if isFolderAction(ev.Action) {
		return a.folderAct(ctx, ev)
	}
	if ev.Slot == foldersSlot && ev.Action == actFoldersCheck {
		return nil
	}
	switch ev.Action {
	case actAsk:
		return a.askAct(ctx, ev)
	case actAskOpen:
		return a.askOpenAct(ctx, ev)
	case actAskOp:
		return a.askOpAct(ctx, ev)
	case actPhoneNotNow:
		return a.firstSteps.phoneNotNow(ctx, ev.Caller)
	case actSetupFix:
		return a.setupChecks.runShownFix(ctx, ev.WorkspaceID)
	case actFirst:
		return a.firstAct(ctx, ev)
	case actRefused:
		return a.refusedAct(ctx, ev)
	case actNew:
		if ev.Held(modifierOption) {
			a.openPicker(ev.WorkspaceID, "")
			return nil
		}
		args := newArgs{byUser: ev.IsOwner(), via: ev.Via}
		if args.byUser {
			var err error
			if args.Session, err = openedSession(ev); err != nil {
				return err
			}
		}
		return a.startIn(ctx, ev.WorkspaceID, args)
	case actOpenGraphs:
		sid, _, _ := strings.Cut(ev.NodeID, "/")
		s, err := a.lookup(ev.WorkspaceID, sid)
		if err != nil {
			return err
		}
		if run := s.snapshot().Run; run != nil {
			return a.showRun(ctx, ev.WorkspaceID, run.ID)
		}
		return nil
	case actNewWith, actPickSelect, actPickStart, actPickCreate, actPickAgent, actPickBack, actPickUse, actPickChoose, actPickKey:
		return a.pickerAct(ctx, ev)
	case actSelect:
		id, err := treeItemID(ev)
		if err != nil {
			return err
		}
		id = strings.TrimPrefix(id, mirrorPrefix)
		if card, ok := strings.CutPrefix(id, cardItemPrefix); ok {
			talk := talkSessionOf(a.cardNeeds.asking(ev.WorkspaceID, card))
			if talk == "" {
				return a.revealCard(ctx, ev.WorkspaceID, card)
			}
			id = talk
		}
		if key, ok := strings.CutPrefix(id, moreRowsID); ok {
			p := a.workspaceState(ev.WorkspaceID)
			a.uiMu.Lock()
			if p.more == nil {
				p.more = map[string]int{}
			}
			p.more[key] += closedBatch
			a.uiMu.Unlock()
			return nil
		}
		if section, ok := strings.CutPrefix(id, inboxMoreKey); ok {
			return a.toggleInboxMore(ctx, ev.WorkspaceID, section)
		}
		if strings.HasPrefix(id, groupPrefix) {
			return nil
		}
		if id == gatesMoreID {
			return a.toggleGatesMore(ctx, ev.WorkspaceID)
		}
		if qid, eid, ok := queueItemOf(id); ok {
			return a.openQueueItem(ctx, ev.WorkspaceID, qid, eid)
		}
		if repo, ok := strings.CutPrefix(id, gateRepoPrefix); ok {
			return a.openRepoGate(ctx, ev.WorkspaceID, repo)
		}
		if pageID(id) {
			return a.selectPage(ctx, ev.WorkspaceID, id)
		}
		if session, ok := hitSession(id); ok {
			id = session
		}
		if owner, ok := repoOwner(id); ok {
			id = owner
		}
		if _, err := a.lookup(ev.WorkspaceID, id); err != nil {
			return err
		}
		a.leaveQueue(ev.WorkspaceID, id)
		return a.openSession(ctx, ev.WorkspaceID, id)
	case actShowSession:
		s, err := a.rowSession(ev)
		if err != nil {
			return err
		}
		return a.showSession(ctx, ev.WorkspaceID, s.snapshot().ID)
	case actSearch:
		var query string
		if err := json.Unmarshal(ev.Value, &query); err != nil {
			return fmt.Errorf("%s value: %w", ev.Action, err)
		}
		p := a.workspaceState(ev.WorkspaceID)
		a.uiMu.Lock()
		p.query = strings.TrimSpace(query)
		a.uiMu.Unlock()
		return nil
	case actOpenKey:
		return a.openKey(ctx, ev)
	case actOpenSendAll:
		return a.sendAllOpen(ctx, ev.WorkspaceID)
	case actBackToCard:
		return a.backToCard(ctx, ev)
	case actBack:
		p := a.workspaceState(ev.WorkspaceID)
		a.uiMu.Lock()
		back := p.back
		trail, selected := p.reviewFrom, p.selected
		a.uiMu.Unlock()
		kind, id, view := parseViewSlot(ev.Slot)
		if view {
			selected = id
		}
		if owner, _, ok := parseAskNode(id); view && kind == contract.ActivityPage && ok {
			back = owner
		}
		if s := a.session(selected); s != nil && s.snapshot().GateFor != nil {
			back = reviewBack(s.snapshot(), trail)
		}
		if back == "" {
			return nil
		}
		a.uiMu.Lock()
		if view {
			p.selected, p.focusAfter = selected, focusSession
		}
		a.uiMu.Unlock()
		return a.selectSession(ctx, ev.WorkspaceID, back)
	case actRemoveRun:
		id, err := treeItemID(ev)
		if err != nil {
			return err
		}
		args, err := json.Marshal(map[string]string{"id": runOf(id)})
		if err != nil {
			return err
		}
		_, err = a.graphs.Command(ctx, pluginsdk.CommandRun{ID: graphCommandPrefix + "delete", WorkspaceID: ev.WorkspaceID, Args: args})
		return err
	case actGateDelete:
		id, err := treeItemID(ev)
		if err != nil {
			return err
		}
		return a.deleteGate(ctx, ev.WorkspaceID, strings.TrimPrefix(id, gatePrefix))
	case actExpand, actCollapse:
		if ev.NodeID == searchTree {
			return nil
		}
		id, err := treeItemID(ev)
		if err != nil {
			return err
		}
		p := a.workspaceState(ev.WorkspaceID)
		a.uiMu.Lock()
		key := cmp.Or(p.sourceRows[id], foldKey(id))
		if ev.Action == actCollapse {
			delete(p.more, key)
		}
		a.uiMu.Unlock()
		return a.setCollapsed(ctx, ev.WorkspaceID, map[string]bool{key: ev.Action == actCollapse})
	case actQueuePlace, actQueueUp, actQueueDown, actQueueSkip, actQueueOpen, actQueueRemove:
		return a.queueAct(ctx, ev)
	case actClose, actDelete, actHandoff:
		s, err := a.rowSession(ev)
		if err != nil {
			return err
		}
		switch ev.Action {
		case actDelete:
			return a.deleteTree(ctx, s)
		case actHandoff:
			return a.handoffAndSelect(ctx, ev, s)
		}
		a.closeTree(ctx, s)
		return nil
	case actRestore:
		if _, rest, ok := strings.Cut(ev.NodeID, "/"); ok && rest != "" {
			break
		}
		s, err := a.rowSession(ev)
		if err != nil {
			return err
		}
		return a.restoreAct(ctx, ev, s)
	case actArchive:
		if strings.HasSuffix(ev.NodeID, "/"+reposNode+"/archive") {
			s, err := a.lookup(ev.WorkspaceID, strings.SplitN(ev.NodeID, "/", 2)[0])
			if err != nil {
				return err
			}
			return a.openArchiveSheet(ctx, ev.WorkspaceID, s)
		}
		s, err := a.rowSession(ev)
		if err != nil {
			return err
		}
		return a.openArchiveSheet(ctx, ev.WorkspaceID, s)
	case actNotifyAll, actNotifyNeeds, actNotifyMuted:
		s, err := a.rowSession(ev)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(notifyMenu, func(n notifyChoice) bool { return n.action == ev.Action })
		a.setNotify(s, notifyMenu[i].policy)
		return nil
	}
	sid, rest, _ := strings.Cut(ev.NodeID, "/")
	s, err := a.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return err
	}
	return a.sessionAct(ctx, ev, s, rest)
}

func (a *app) fileAct(ctx context.Context, ev pluginsdk.UIEvent) (reply any, opens bool, err error) {
	file, opens, err := a.pressedFile(ev)
	if !opens || err != nil {
		return nil, opens, err
	}
	file.Focus = true
	reply, err = editorcall.Open(ctx, a.host, ev, file)
	return reply, true, err
}

func (a *app) pressedFile(ev pluginsdk.UIEvent) (file editorapi.OpenArgs, opens bool, err error) {
	switch ev.Action {
	case actOpenLocation:
		if err = decode(ev.Value, &file); err != nil || filepath.IsAbs(file.Path) {
			return file, true, err
		}
		sid, _, _ := strings.Cut(ev.NodeID, "/")
		s, err := a.lookup(ev.WorkspaceID, sid)
		if err != nil {
			return file, true, err
		}
		file.Path = filepath.Join(s.snapshot().Worktree, file.Path)
		return file, true, nil
	case actOpenOutput:
		sid, node, _ := strings.Cut(ev.NodeID, "/")
		tool, ok := strings.CutPrefix(node, "tool/")
		if !ok {
			return file, true, fmt.Errorf("%w: openOutput on %q", errUnknownAction, ev.NodeID)
		}
		s, err := a.lookup(ev.WorkspaceID, sid)
		if err != nil {
			return file, true, err
		}
		file.Path, err = a.writeOutput(s, tool)
		return file, true, err
	case actAsk:
		var ae askEventText
		if json.Unmarshal(ev.Value, &ae) != nil || ae.Op != askdoc.OpOpenFile {
			return file, false, nil
		}
		session, request, ok := parseAskNode(ev.NodeID)
		if !ok {
			return file, true, errAskNoDoc
		}
		s, err := a.lookup(ev.WorkspaceID, session)
		if err != nil {
			return file, true, err
		}
		d, err := s.askSnapshot(request)
		if err != nil {
			return file, true, err
		}
		file, err = excerptFile(d, ae.X)
		return file, true, err
	case actAskOpenFile:
		s, path, err := a.askLink(ev)
		if err != nil {
			return file, true, err
		}
		file.Path, err = fileInside(s.snapshot().Worktree, path)
		return file, true, err
	}
	return file, false, nil
}

func startAction(action string) bool {
	return action == actFirst || action == actRefused || action == actNew || action == actSetupFix
}

func userAction(ev pluginsdk.UIEvent) bool {
	return isFolderAction(ev.Action) || ev.Slot == settingsSlot || ev.Slot == gatesSidebarSlot || ev.Slot == gatesMainSlot || isGateSheetAction(ev.Action) || isOpenAction(ev.Action) || isDiscussAction(ev.Action) || isChatAction(ev) || slices.Contains(userActions, ev.Action)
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

func (a *app) sessionAct(ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
	sid := s.snapshot().ID
	st := a.sessionState(ev.WorkspaceID, sid)
	if isOpenAction(ev.Action) {
		return a.openAct(ctx, ev, s, st)
	}
	if isReposAction(ev.Action) {
		return a.reposAct(ctx, ev, s, st, node)
	}
	if isDiscussAction(ev.Action) {
		return a.discussAct(ctx, ev, s, st)
	}
	switch ev.Action {
	case actSend:
		var v sendValue
		if err := decode(ev.Value, &v); err != nil {
			return err
		}
		attachments := a.panelAttachments(ctx, ev, s.snapshot())
		if v.Page != nil && ev.Slot == wikiChatSlot {
			page, err := pageAttachment(ctx, a.host, ev.WorkspaceID, v.Page.Page)
			if err != nil {
				return err
			}
			attachments = append(attachments, page)
		}
		if request := s.askSendRequest(len(attachments)); request != "" && strings.TrimSpace(v.Text) == "" {
			return a.askComposerSend(ctx, ev.WorkspaceID, s, request)
		}
		return a.send(ctx, ev.WorkspaceID, s, st, v.Text, attachments)
	case actTimes:
		return a.open(ctx, ev.WorkspaceID, timesPrefix+sid)
	case actAskReopen:
		return a.askReopenAct(ctx, ev.WorkspaceID, s)
	case actAskSend:
		request := s.askSendRequest(0)
		if request == "" {
			return errAskNoDoc
		}
		return a.askComposerSend(ctx, ev.WorkspaceID, s, request)
	case actStop:
		a.cancel(s, true, uiStop(ev))
		return nil
	case actReviewed:
		a.setReviewed(s)
		return nil
	case actOpenReview:
		return a.openReview(ctx, ev.WorkspaceID, sid, a.cardReview(s, node), editorcall.From(ev))
	case actCloseReviews:
		return a.reviews.end(ctx, a.host, ev.WorkspaceID, sid)
	case actHeldReview:
		_, id, _ := strings.Cut(strings.TrimPrefix(node, heldReviewPrefix), "/")
		reviewer := a.session(id)
		if reviewer == nil || reviewer.snapshot().GateFor == nil || reviewer.snapshot().GateFor.Lander != sid {
			return nil
		}
		return a.openReviewer(ctx, ev.WorkspaceID, reviewer.snapshot().ID, sid)
	case actLandReview:
		l := a.landing(s.snapshot())
		if l == nil || l.Reviewer == "" {
			return nil
		}
		return a.openReviewer(ctx, ev.WorkspaceID, l.Reviewer, sid)
	case actSibling:
		c := a.repoCrumb(s)
		if c == nil {
			return nil
		}
		target := c.Next
		if node == siblingPrev {
			target = c.Prev
		}
		if target == "" {
			return nil
		}
		return a.show(ctx, ev, target)
	case actFolderRemove:
		path, ok := strings.CutPrefix(node, removeNode)
		if !ok {
			return fmt.Errorf("%w: folderRemove on %q", errUnknownAction, ev.NodeID)
		}
		return a.openFolderSheet(ctx, ev.WorkspaceID, path)
	case actPermission:
		var v agentsapi.PermissionArgs
		if err := decode(ev.Value, &v); err != nil {
			return err
		}
		if v.Session != "" {
			kid, err := a.lookup(ev.WorkspaceID, v.Session)
			if err != nil {
				return err
			}
			s = kid
		}
		if found, err := a.answerPluginAsk(ctx, s, v.Request, v.Option); found {
			return err
		}
		return s.answer(v.Request, v.Option, deviceOf(ev.Device != ""))
	case actConnectAnswer:
		var v connectAnswerArgs
		if err := decode(ev.Value, &v); err != nil {
			return err
		}
		return a.answerConnect(ctx, ev.WorkspaceID, v)
	case actLandAnswer:
		var v landAnswerArgs
		if err := decode(ev.Value, &v); err != nil {
			return err
		}
		return a.landAct(ctx, ev.WorkspaceID, editorcall.From(ev), v)
	case actElicitation, actElicitPick, actElicitDecline, actElicitOpen, actElicitDoc, actElicitAskDoc, actElicitAskAgain, actElicitAnswerHere:
		return a.elicitAct(ctx, ev, s, node)
	case actAsideFull, actAsideBeside, actAsideParent, actAsideNext, actAsideKeep, actAsideClose, actAsideHide:
		return a.asideAct(ctx, ev, s)
	case actSendBackOpen, actSendBackDraft, actSendBackFrom, actSendBackSend, actSendBackCancel, actSendBackKey:
		return a.sendBackAct(ctx, ev, s)
	case actAsideQuote:
		return a.askQuote(ctx, ev, s, node)
	case actAsideAsk:
		value, err := itemID(ev)
		if err != nil {
			return err
		}
		return a.askAside(ctx, s, node, value)
	case actAsidePick:
		value, err := itemID(ev)
		if err != nil {
			return err
		}
		return a.asidePick(ev.WorkspaceID, sid, value)
	case actMode:
		var v modeValue
		if err := decode(ev.Value, &v); err != nil {
			return err
		}
		return a.setMode(ctx, ev.WorkspaceID, modeArgs{Session: sid, Mode: v.Mode})
	case actConfig:
		var v configValue
		if err := decode(ev.Value, &v); err != nil {
			return err
		}
		return a.setConfig(ctx, ev.WorkspaceID, configArgs{Session: sid, ID: v.ID, Value: v.Value})
	case actAttachFile:
		var v editorapi.OpenArgs
		if err := decode(ev.Value, &v); err != nil || v.Path == "" {
			return errors.Join(err, errors.New("attachFile needs a path"))
		}
		att, err := attachedImage(v.Path)
		if err != nil {
			att = attachment{Kind: "file", Path: v.Path}
		}
		a.addAttachment(st, att)
		return nil
	case actAttachSelection:
		var sel editorapi.Selection
		if err := a.host.RunCommand(ctx, selectionCmd, ev.WorkspaceID, nil, &sel); err != nil {
			return err
		}
		if sel.Path == "" {
			return errNoSelection
		}
		a.addAttachment(st, attachment{Kind: "selection", Path: sel.Path, StartLine: sel.StartLine, EndLine: sel.EndLine, Text: sel.Text})
		return nil
	case actDetach:
		var v idValue
		if err := decode(ev.Value, &v); err != nil {
			return err
		}
		if strings.HasPrefix(v.ID, ctxChipPrefix) {
			chips := a.panelChips(ctx, ev, s.snapshot(), false)
			i := slices.IndexFunc(chips, func(c contextChip) bool { return c.chip.ID == v.ID })
			if i < 0 {
				return nil
			}
			content := chips[i].content()
			a.uiMu.Lock()
			defer a.uiMu.Unlock()
			if st.contextOff == nil {
				st.contextOff = map[string]string{}
			}
			st.contextOff[v.ID] = content
			return nil
		}
		a.uiMu.Lock()
		defer a.uiMu.Unlock()
		st.attachments = slices.DeleteFunc(st.attachments, func(p pendingAttachment) bool { return p.ID == v.ID })
		return nil
	case actOpenSlotHolder:
		var holder string
		if err := decode(ev.Value, &holder); err != nil {
			return err
		}
		if h := a.session(holder); h == nil || h.snapshot().Workspace != ev.WorkspaceID {
			return fmt.Errorf("%w: %q", errNoSession, holder)
		}
		return a.openSession(ctx, ev.WorkspaceID, holder)
	case actOpenDoc:
		var path string
		if err := decode(ev.Value, &path); err != nil {
			return err
		}
		return a.openDocLink(ctx, ev, sid, path)
	case actReview:
		var v reviewValue
		if err := decode(ev.Value, &v); err != nil {
			return err
		}
		return a.review(ctx, ev.WorkspaceID, editorcall.From(ev), s, v.Turn)
	case actShowEarlier:
		a.uiMu.Lock()
		st.window.showEarlier()
		a.uiMu.Unlock()
		return nil
	case actResultShow, actResultHide, actResultFold:
		open := ev.Action == actResultShow || ev.Action == actResultFold && node == resultPageNode
		a.foldResult(st, open)
		s.showTranscript(open, true)
		return nil
	case actResultMore:
		a.toggleResult(st, resultMore)
		return nil
	case actResultLine:
		a.toggleResult(st, node)
		return nil
	case actShowAll:
		tool, ok := strings.CutPrefix(node, "tool/")
		if !ok {
			return fmt.Errorf("%w: showAll on %q", errUnknownAction, ev.NodeID)
		}
		a.uiMu.Lock()
		st.expanded[tool] = true
		a.uiMu.Unlock()
		return nil
	case actStopSubagent:
		tool, ok := strings.CutPrefix(node, "tool/")
		if !ok {
			return fmt.Errorf("%w: stopSubagent on %q", errUnknownAction, ev.NodeID)
		}
		return s.stopSubagent(tool, 0)
	case actRetry:
		return a.reopenAct(ctx, ev, s)
	case actLimitCancel:
		a.limitWait.cancelLimitWait(s)
		return nil
	case actRewind:
		return a.rewindAct(ctx, s, ev)
	case actRestore:
		return a.restoreAct(ctx, ev, s)
	case actContinue:
		return a.handoffAndSelect(ctx, ev, s)
	case actOpenHandoff:
		next := a.continuedOf(s.snapshot())
		if next == nil || a.session(next.Session) == nil {
			return nil
		}
		return a.show(ctx, ev, next.Session)
	case actOpenLaterDoc:
		value, err := itemID(ev)
		if err != nil {
			return err
		}
		return a.openLaterDoc(s, value)
	case actSignIn:
		return a.signIn(ctx, ev.WorkspaceID, s, st)
	case actSignInCancel:
		a.setupChecks.work.CancelSignIn(agentOf(s.snapshot()).ID())
		return nil
	case actUnqueue:
		id, ok := strings.CutPrefix(node, queuePrefix)
		if !ok {
			return fmt.Errorf("%w: unqueue on %q", errUnknownAction, ev.NodeID)
		}
		s.unqueue(id)
		return nil
	case actSendQueued:
		return a.submit(s, nil)
	case actSendNow:
		id, ok := strings.CutPrefix(node, queuePrefix+"now/")
		if !ok {
			return fmt.Errorf("%w: send now on %q", errUnknownAction, ev.NodeID)
		}
		a.sendNow(s, id)
		return nil
	case actStarter:
		return a.start(ev.WorkspaceID, s, node)
	}
	return fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

func (a *app) start(workspaceID string, s *session, node string) error {
	n, err := strconv.Atoi(strings.TrimPrefix(node, starterPrefix))
	rec := s.snapshot()
	file := a.editorFile(workspaceID, rec.Worktree)
	list := starters(file)
	if err != nil || n < 1 || n > len(list) {
		return fmt.Errorf("%w: starter %q", errUnknownAction, node)
	}
	args := promptArgs{Session: rec.ID, Text: list[n-1].prompt, User: true}
	if list[n-1].attach {
		args.Attachments = []attachment{{Kind: "file", Path: file}}
	}
	return a.prompt(workspaceID, args)
}

func (a *app) show(ctx context.Context, ev pluginsdk.UIEvent, sid string) error {
	if chatSlot(ev.Slot) {
		return a.bindChat(ctx, ev.WorkspaceID, ev.Slot, sid)
	}
	return a.showSession(ctx, ev.WorkspaceID, sid)
}

func (a *app) showSession(ctx context.Context, workspaceID, sid string) error {
	a.leaveQueue(workspaceID, sid)
	if err := a.openSession(ctx, workspaceID, sid); err != nil {
		return err
	}
	a.focusNext(workspaceID, focusSession, sid)
	return nil
}

func (a *app) handoffAndSelect(ctx context.Context, ev pluginsdk.UIEvent, s *session) error {
	next, err := a.handoff(ctx, s, handoffArgs{}, "")
	if err != nil {
		return err
	}
	if chatSlot(ev.Slot) {
		return a.bindChat(ctx, ev.WorkspaceID, ev.Slot, next.snapshot().ID)
	}
	return a.selectSession(ctx, ev.WorkspaceID, next.snapshot().ID)
}

func (u *uiState) addAttachment(st *sessionUI, att attachment) {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	st.nextID++
	st.attachments = append(st.attachments, pendingAttachment{ID: "a" + strconv.Itoa(st.nextID), attachment: att})
}

func (a *app) send(ctx context.Context, workspaceID string, s *session, st *sessionUI, text string, panel []attachment) error {
	time.Sleep(a.takeHold)
	a.uiMu.Lock()
	pending := st.attachments
	a.uiMu.Unlock()
	if strings.TrimSpace(text) == "" && len(pending) == 0 {
		return nil
	}
	atts := make([]attachment, 0, len(panel)+len(pending))
	atts = append(atts, panel...)
	for _, p := range pending {
		atts = append(atts, p.attachment)
	}
	sid := s.snapshot().ID
	items := s.openList()
	a.uiMu.Lock()
	open := st.open.args(sid, items)
	a.uiMu.Unlock()
	s.userSpoke()
	var err error
	if open.picked() > 0 {
		open.Note = text
		_, err = a.answerOpen(ctx, s, workspaceID, open, atts)
	} else {
		err = a.prompt(workspaceID, promptArgs{Session: sid, Text: text, Attachments: atts, User: true})
	}
	if err != nil {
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
	return a.host.RunCommand(ctx, diffviewCmd, workspaceID, args, nil)
}

func (a *app) openDocLink(ctx context.Context, ev pluginsdk.UIEvent, sid, path string) error {
	task, isTask := docrender.TaskID(path)
	card, isCard := docrender.CardID(path)
	switch {
	case (isTask || isCard) && !ev.IsOwner():
		return errUserAction
	case isTask:
		return a.revealTask(ctx, ev.WorkspaceID, task)
	case isCard:
		return a.revealCard(ctx, ev.WorkspaceID, card)
	}
	return a.host.RunCommand(ctx, docsOpenCmd, ev.WorkspaceID, docsOpenArgs{Path: path, Session: sid}, nil)
}

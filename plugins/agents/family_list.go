package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
)

// The list of sessions, New, the first start and the sheets of the list.
var listFamily = family{
	reply: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) (any, bool, error) {
		switch {
		case ev.Slot == startSlot:
			reply, err := a.phoneStartEvent(ctx, ev)
			return reply, true, err
		case ev.Action == actJump, ev.Action == actLast, ev.Action == actNeeds:
			reply, err := a.jumpEvent(ctx, ev)
			return reply, true, err
		case ev.Action == actSelect:
			reply := a.openSettings(ev)
			return reply, reply != nil, nil
		}
		return nil, false, nil
	},
	slot: func(ev pluginsdk.UIEvent) actFunc {
		switch {
		case ev.Slot == sheetSlot && isArchiveAction(ev.Action):
			return onlyEvent((*app).archiveSheetAct)
		case ev.Slot == sheetSlot && isCleanupAction(ev.Action):
			return onlyEvent((*app).cleanupSheetAct)
		case ev.Slot == sheetSlot && isAddReposAction(ev.Action):
			return onlyEvent((*app).reposSheetAct)
		case ev.Slot == sheetSlot:
			return onlyEvent((*app).folderSheetAct)
		case isFolderAction(ev.Action):
			return (*app).folderAct
		}
		return nil
	},
	acts: joined(
		each[actFunc]((*app).pickerAct, actNewWith, actPickSelect, actPickStart, actPickCreate, actPickAgent, actPickBack, actPickUse, actPickChoose, actPickKey),
		each[actFunc]((*app).foldAct, actExpand, actCollapse),
		each[actFunc](func(a *app, _ context.Context, ev pluginsdk.UIEvent) error {
			s, err := a.rowSession(ev)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(notifyMenu, func(n notifyChoice) bool { return n.action == ev.Action })
			a.setNotify(s, notifyMenu[i].policy)
			return nil
		}, actNotifyAll, actNotifyNeeds, actNotifyMuted),
		map[string]actFunc{
			actFoldersCheck: func(*app, context.Context, pluginsdk.UIEvent) error { return nil },
			actPhoneNotNow: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				return a.firstSteps.phoneNotNow(ctx, ev.Caller)
			},
			actSetupFix: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				return a.setupChecks.runShownFix(ctx, ev.WorkspaceID)
			},
			actFirst:  (*app).firstAct,
			actNew:    (*app).newAct,
			actSelect: (*app).selectAct,
			actShowSession: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				s, err := a.rowSession(ev)
				if err != nil {
					return err
				}
				return a.showSession(ctx, ev.WorkspaceID, s.snapshot().ID)
			},
			actSearch: func(a *app, _ context.Context, ev pluginsdk.UIEvent) error {
				var query string
				if err := json.Unmarshal(ev.Value, &query); err != nil {
					return fmt.Errorf("%s value: %w", ev.Action, err)
				}
				p := a.workspaceState(ev.WorkspaceID)
				a.uiMu.Lock()
				p.query = strings.TrimSpace(query)
				a.uiMu.Unlock()
				return nil
			},
			actBackToCard: (*app).backToCard,
			actBack:       (*app).backAct,
			actClose: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				s, err := a.rowSession(ev)
				if err != nil {
					return err
				}
				a.closeTree(ctx, s)
				return nil
			},
			actDelete: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				s, err := a.rowSession(ev)
				if err != nil {
					return err
				}
				return a.deleteTree(ctx, s)
			},
			actHandoff: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				s, err := a.rowSession(ev)
				if err != nil {
					return err
				}
				return a.handoffAndSelect(ctx, ev, s)
			},
			actRestore: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				if _, rest, ok := strings.Cut(ev.NodeID, "/"); ok && rest != "" {
					return a.sessionEvent(ctx, ev)
				}
				s, err := a.rowSession(ev)
				if err != nil {
					return err
				}
				return a.restoreAct(ctx, ev, s)
			},
			actArchive: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				find := a.rowSession
				if strings.HasSuffix(ev.NodeID, "/"+reposNode+"/archive") {
					find = func(ev pluginsdk.UIEvent) (*session, error) {
						return a.lookup(ev.WorkspaceID, strings.SplitN(ev.NodeID, "/", 2)[0])
					}
				}
				s, err := find(ev)
				if err != nil {
					return err
				}
				return a.openArchiveSheet(ctx, ev.WorkspaceID, s)
			},
		},
	),
	chat: map[string]chatFunc{
		actFolderRemove: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, _ *session, node string) error {
			path, ok := strings.CutPrefix(node, removeNode)
			if !ok {
				return fmt.Errorf("%w: folderRemove on %q", errUnknownAction, ev.NodeID)
			}
			return a.openFolderSheet(ctx, ev.WorkspaceID, path)
		},
	},
}

func onlyEvent(fn func(*app, pluginsdk.UIEvent) error) actFunc {
	return func(a *app, _ context.Context, ev pluginsdk.UIEvent) error { return fn(a, ev) }
}

func (a *app) newAct(ctx context.Context, ev pluginsdk.UIEvent) error {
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
}

func (a *app) foldAct(ctx context.Context, ev pluginsdk.UIEvent) error {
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
}

func (a *app) selectAct(ctx context.Context, ev pluginsdk.UIEvent) error {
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

	return a.openSession(ctx, ev.WorkspaceID, id)
}

func (a *app) backAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	p := a.workspaceState(ev.WorkspaceID)
	a.uiMu.Lock()
	back, trail, selected := p.back, p.reviewFrom, p.selected
	a.uiMu.Unlock()
	_, id, view := parseViewSlot(ev.Slot)
	if view {
		selected = id
	}
	if owner, _, ok := parseAskNode(id); view && ok {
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
}

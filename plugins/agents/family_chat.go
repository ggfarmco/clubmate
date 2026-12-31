package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
)

// The chat itself. The chats beside a wiki page and Neovim and the aside still press these through the old panes; the session
// has its own route (chat_route.go), and what only a pane keeps for its client (the half of the entries marked "pane") goes
// with the last of them.
var chatFamily = family{
	reply: (*app).fileAct,
	slot: func(ev pluginsdk.UIEvent) actFunc {
		sid, ok := isContextEvent(ev)
		if !ok {
			return nil
		}
		return func(a *app, _ context.Context, ev pluginsdk.UIEvent) error { return a.contextAct(ev, sid) }
	},
	chat: joined(
		each[chatFunc](func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, node string) error { // pane
			open := ev.Action == actResultShow || ev.Action == actResultFold && node == resultPageNode
			a.foldResult(a.sessionState(ev.WorkspaceID, s.snapshot().ID), open)
			return nil
		}, actResultShow, actResultHide, actResultFold),
		map[string]chatFunc{
			actSend: (*app).sendAct,
			actStop: func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				a.cancel(s, true, uiStop(ev))
				return nil
			},
			actReviewed: func(a *app, _ context.Context, _ pluginsdk.UIEvent, s *session, _ string) error {
				a.setReviewed(s)
				return nil
			},
			actNoReply: func(a *app, ctx context.Context, _ pluginsdk.UIEvent, s *session, _ string) error {
				return a.noReply(ctx, s, false)
			},
			actNoReplyBack: func(a *app, ctx context.Context, _ pluginsdk.UIEvent, s *session, _ string) error {
				return a.noReply(ctx, s, true)
			},
			actOpenReview: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
				return a.openReview(ctx, ev.WorkspaceID, s.snapshot().ID, a.cardReview(s, node), editorcall.From(ev))
			},
			actCloseReviews: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				return a.reviews.end(ctx, a.host, ev.WorkspaceID, s.snapshot().ID)
			},
			actHeldReview: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
				_, id, _ := strings.Cut(strings.TrimPrefix(node, heldReviewPrefix), "/")
				reviewer := a.session(id)
				if reviewer == nil || reviewer.snapshot().GateFor == nil || reviewer.snapshot().GateFor.Lander != s.snapshot().ID {
					return nil
				}
				return a.openReviewer(ctx, ev.WorkspaceID, id, s.snapshot().ID)
			},
			actLandReview: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				l := a.landing(s.snapshot())
				if l == nil || l.Reviewer == "" {
					return nil
				}
				return a.openReviewer(ctx, ev.WorkspaceID, l.Reviewer, s.snapshot().ID)
			},
			actSibling: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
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
			},
			actMode: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				var v modeValue
				if err := decode(ev.Value, &v); err != nil {
					return err
				}
				return a.setMode(ctx, ev.WorkspaceID, modeArgs{Session: s.snapshot().ID, Mode: v.Mode})
			},
			actConfig: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				var v configValue
				if err := decode(ev.Value, &v); err != nil {
					return err
				}
				return a.setConfig(ctx, ev.WorkspaceID, configArgs{Session: s.snapshot().ID, ID: v.ID, Value: v.Value})
			},
			actAttachFile: func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, _ string) error { // pane
				var v editorapi.OpenArgs
				if err := decode(ev.Value, &v); err != nil || v.Path == "" {
					return errors.Join(err, errors.New("attachFile needs a path"))
				}
				att, err := attachedImage(v.Path)
				if err != nil {
					att = attachment{Kind: "file", Path: v.Path}
				}
				a.addAttachment(a.sessionState(ev.WorkspaceID, s.snapshot().ID), att)
				return nil
			},
			actAttachSelection: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error { // pane
				sel, err := selectionOf(ctx, a.host, ev.WorkspaceID, "")
				if err != nil {
					return err
				}
				a.addAttachment(a.sessionState(ev.WorkspaceID, s.snapshot().ID), sel)
				return nil
			},
			actDetach: (*app).detachAct, // pane
			actOpenSlotHolder: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, _ *session, _ string) error {
				var holder string
				if err := decode(ev.Value, &holder); err != nil {
					return err
				}
				if h := a.session(holder); h == nil || h.snapshot().Workspace != ev.WorkspaceID {
					return fmt.Errorf("%w: %q", errNoSession, holder)
				}
				return a.openSession(ctx, ev.WorkspaceID, holder)
			},
			actOpenDoc: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				var path string
				if err := decode(ev.Value, &path); err != nil {
					return err
				}
				return a.openDocLink(ctx, ev, s.snapshot().ID, path)
			},
			actReview: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				var v reviewValue
				if err := decode(ev.Value, &v); err != nil {
					return err
				}
				return a.review(ctx, ev.WorkspaceID, editorcall.From(ev), s, v.Turn)
			},
			actShowEarlier: func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, _ string) error { // pane
				st := a.sessionState(ev.WorkspaceID, s.snapshot().ID)
				a.uiMu.Lock()
				defer a.uiMu.Unlock()
				st.window.showEarlier()
				return nil
			},
			actResultMore: func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, _ string) error { // pane
				a.toggleResult(a.sessionState(ev.WorkspaceID, s.snapshot().ID), resultMore)
				return nil
			},
			actResultLine: func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, node string) error { // pane
				a.toggleResult(a.sessionState(ev.WorkspaceID, s.snapshot().ID), node)
				return nil
			},
			actShowAll: func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, node string) error { // pane
				tool, err := toolOf(ev, node)
				if err != nil {
					return err
				}
				st := a.sessionState(ev.WorkspaceID, s.snapshot().ID)
				a.uiMu.Lock()
				defer a.uiMu.Unlock()
				st.expanded[tool] = true
				return nil
			},
			actStopSubagent: func(_ *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
				tool, err := toolOf(ev, node)
				if err != nil {
					return err
				}
				return s.stopSubagent(ctx, tool, 0)
			},
			actRetry: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				return a.reopenAct(ctx, ev, s)
			},
			actLimitCancel: func(a *app, _ context.Context, _ pluginsdk.UIEvent, s *session, _ string) error {
				a.limitWait.cancelLimitWait(s)
				return nil
			},
			actRewind: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				return a.rewindAct(ctx, s, ev)
			},
			actRestore: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				return a.restoreAct(ctx, ev, s)
			},
			actContinue: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				return handoffForm{a}.goOn(ctx, ev, s)
			},
			actOpenHandoff: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				next := a.continuedOf(s.snapshot())
				if next == nil || a.session(next.Session) == nil {
					return nil
				}
				return a.show(ctx, ev, next.Session)
			},
			actUnqueue: func(_ *app, _ context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
				id, ok := strings.CutPrefix(node, queuePrefix)
				if !ok {
					return fmt.Errorf("%w: unqueue on %q", errUnknownAction, ev.NodeID)
				}
				s.unqueue(id)
				return nil
			},
			actSendQueued: func(a *app, _ context.Context, _ pluginsdk.UIEvent, s *session, _ string) error {
				return a.submit(s, nil)
			},
			actSendNow: func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
				id, ok := strings.CutPrefix(node, queuePrefix+"now/")
				if !ok {
					return fmt.Errorf("%w: send now on %q", errUnknownAction, ev.NodeID)
				}
				a.sendNow(s, id)
				return nil
			},
			actSendAgain: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
				return a.sendAgain(ctx, s, strings.TrimPrefix(node, queuePrefix+"again/"), ev.RequestID)
			},
			actStarter: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
				return a.start(ctx, ev, s, node)
			},
		},
	),
	dock: map[dockPlace]func(screen) []sdui.Node{
		dockQueue: func(sc screen) []sdui.Node {
			if len(sc.Queue)+len(sc.View.Session.Unsure) == 0 {
				return nil
			}
			return []sdui.Node{queueView(sc)}
		},
	},
}

func selectionOf(ctx context.Context, h *pluginsdk.Host, workspace, root string) (attachment, error) {
	var sel editorapi.Selection
	if err := h.RunCommand(ctx, selectionCmd, workspace, map[string]string{"root": root}, &sel); err != nil {
		return attachment{}, err
	}
	if sel.Path == "" {
		return attachment{}, errNoSelection
	}
	return attachment{Kind: "selection", Path: sel.Path, StartLine: sel.StartLine, EndLine: sel.EndLine, Text: sel.Text}, nil
}

func (a *app) detachAct(ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
	var v idValue
	if err := decode(ev.Value, &v); err != nil {
		return err
	}
	st := a.sessionState(ev.WorkspaceID, s.snapshot().ID)
	if !strings.HasPrefix(v.ID, ctxChipPrefix) {
		a.uiMu.Lock()
		defer a.uiMu.Unlock()
		st.attachments = slices.DeleteFunc(st.attachments, func(p pendingAttachment) bool { return p.ID == v.ID })
		return nil
	}
	chips := a.panelChips(ctx, ev, s.snapshot(), false)
	i := slices.IndexFunc(chips, func(c contextChip) bool { return c.chip.ID == v.ID })
	if i < 0 {
		return nil
	}
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if st.contextOff == nil {
		st.contextOff = map[string]string{}
	}
	st.contextOff[v.ID] = chips[i].content()
	return nil
}

func (a *app) sendAct(ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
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
	return a.send(ctx, ev.WorkspaceID, s, sentMessage{Text: v.Text, Attachments: attachments, Request: ev.RequestID, pane: true})
}

// sendAgain sends a prompt that the agent may have got before a cut. Only the person decides that, so it is a new message.
func (a *app) sendAgain(ctx context.Context, s *session, id, request string) error {
	var args promptArgs
	if err := args.sign(ctx); err != nil {
		return err
	}
	by := args.By
	s.mu.Lock()
	q, ok := s.rec.takeUnsure(id)
	if !ok {
		done := s.rec.applied(request)
		s.mu.Unlock()
		if done {
			return nil
		}
		return pluginsdk.ErrGone
	}
	args = q.args()
	args.ID, args.By = request, by
	s.enqueueLocked(args)
	s.mu.Unlock()
	if err := a.notes.save(ctx, s); err != nil {
		return err
	}
	s.changed(changeUpdate, true)
	return a.submitQueued(s)
}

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

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/plural"
)

const (
	sendReviewCmd   = cmdid.AgentsSendReview
	cardSendCmd     = cmdid.FactoryReviewSend
	sessionsCmd     = cmdid.AgentsSessions
	sendSheetID     = "review/sendSheet"
	sendToNode      = sendSheetID + "/to"
	sendNoteNode    = sendSheetID + "/note"
	newRecipient    = "new"
	statusClosed    = "closed"
	recipientAgent  = "Claude"
	newSessionTitle = "a new session"
	sendToOpener    = "To the session that made these changes:"
	sendToOther     = "To"

	actionSendCard = "sendCard"
	actionCardStep = "cardStep"
	choiceBack     = "back"
	choicePost     = "post"
	modeSendBack   = "sendBack"
	modePost       = "post"
	cardRecipient  = "the card's thread"
)

var commentGlyphs = map[string][2]string{
	"issue":      {"●", "warning"},
	"question":   {"?", "neutral"},
	"suggestion": {"◆", "neutral"},
	"":           {"○", "neutral"},
}

var errNotRecipient = errors.New("send review: not one of the offered recipients")

type sendSheet struct {
	Gen     int64
	Options []sdui.Option
	Default string
	Titles  map[string]string
	Level   int
	Picked  string
	Err     string
}

type cardSendResult struct {
	Moved bool `json:"moved"`
}

func (a *app) sendAt(ctx context.Context, h reviewHost, ws, root string, tab int) error {
	a.reviewMu.Lock()
	r := a.reviewAtLocked(ws, root, tab)
	a.reviewMu.Unlock()
	if r == nil {
		return errUnknownReview
	}
	return a.openSendSheet(ctx, h, r.ID)
}

func (a *app) openSendSheet(ctx context.Context, h reviewHost, id string) error {
	sheet, err := a.offerRecipients(ctx, h, id)
	if err != nil {
		return err
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	r := a.reviews[id]
	if r == nil {
		return errUnknownReview
	}
	a.adoptRecipientsLocked(r, sheet)
	if err := r.refresh(true); err != nil {
		logError("review comments", err)
	}
	a.publishReviewLocked(ctx, h, r, false)
	if len(r.openComments()) == 0 {
		return nil
	}
	for _, o := range a.workspaceReviewsLocked(r.Workspace) {
		o.Sheet = nil
	}
	a.sheetSeq = max(a.sheetSeq+1, time.Now().UnixNano())
	sheet.Gen = a.sheetSeq
	r.Sheet = sheet
	a.reviewSel[r.Workspace] = r.ID
	a.renderReviewsLocked(ctx, h, r.Workspace)
	return nil
}

func (a *app) refreshMeta(ctx context.Context, h reviewHost, id string) {
	a.reviewMu.Lock()
	if r := a.reviews[id]; r != nil && r.Card != nil {
		defer a.reviewMu.Unlock()
		a.adoptRecipientsLocked(r, nil)
		return
	}
	a.reviewMu.Unlock()
	sheet, err := a.offerRecipients(ctx, h, id)
	if err != nil {
		return
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	if r := a.reviews[id]; r != nil {
		a.adoptRecipientsLocked(r, sheet)
	}
}

func (a *app) offerRecipients(ctx context.Context, h reviewHost, id string) (*sendSheet, error) {
	a.reviewMu.Lock()
	r := a.reviews[id]
	if r == nil {
		a.reviewMu.Unlock()
		return nil, errUnknownReview
	}
	ws, worktree, opener, card := r.Workspace, r.Key.Worktree, r.Opener, r.Card
	a.reviewMu.Unlock()
	if card != nil {
		fresh := a.readCard(ctx, h, ws, *card)
		a.reviewMu.Lock()
		defer a.reviewMu.Unlock()
		if r := a.reviews[id]; r != nil && r.Card != nil {
			r.Card = fresh
		}
		return &sendSheet{}, nil
	}
	var list []agentsapi.Session
	if err := h.RunCommand(ctx, sessionsCmd, ws, map[string]string{}, &list); err != nil {
		logError("review recipients", err)
	}
	return recipients(list, worktree, opener), nil
}

func (a *app) readCard(ctx context.Context, h reviewHost, ws string, card editorapi.ReviewCard) *editorapi.ReviewCard {
	var fresh editorapi.ReviewCard
	if err := h.RunCommand(ctx, cmdid.FactoryReviewCard, ws, map[string]string{"card": card.ID}, &fresh); err != nil {
		logError("review card", err)
		return &card
	}
	return &fresh
}

func (a *app) adoptRecipientsLocked(r *review, sheet *sendSheet) {
	if r.Card != nil {
		r.DefaultTitle = cardRecipient
		r.sendMetaLocked()
		return
	}
	r.DefaultTitle = cmp.Or(sheet.Titles[sheet.Default], newSessionTitle)
	r.sendMetaLocked()
}

func (r *review) meta() reviewMeta {
	m := reviewMeta{Base: r.baseLabel(), Changes: r.changesLabel(), Recipient: r.DefaultTitle, Sent: r.Sent}
	if r.OpenerTitle != "" {
		m.Subtitle = recipientAgent + " · " + r.OpenerTitle
	}
	return m
}

func (r *review) baseLabel() string {
	label := cmp.Or(r.Info.Labels.Left, r.Key.Base)
	if base := r.Info.Base; shaPattern.MatchString(base) && !strings.HasPrefix(base, label) {
		return label + " · " + base[:7]
	}
	return label
}

func (r *review) changesLabel() string {
	if r.Key.Head != "" {
		return cmp.Or(r.Info.Labels.Right, r.Key.Head)
	}
	return cmp.Or(r.Branch, filepath.Base(r.Key.Worktree)) + " · working tree"
}

func (r *review) sendMetaLocked() {
	m := r.meta()
	if r.metaSent != nil && *r.metaSent == m {
		return
	}
	if err := r.nv.reviewMeta(r.Tab, m); err != nil {
		logError("review meta", err)
		return
	}
	r.metaSent = &m
}

func recipients(list []agentsapi.Session, worktree, opener string) *sendSheet {
	open := slices.DeleteFunc(slices.Clone(list), func(s agentsapi.Session) bool {
		return s.Worktree != worktree || s.Status == statusClosed || s.Service
	})
	slices.SortStableFunc(open, func(x, y agentsapi.Session) int {
		if (x.ID == opener) != (y.ID == opener) {
			if x.ID == opener {
				return -1
			}
			return 1
		}
		return y.UpdatedAt.Compare(x.UpdatedAt)
	})
	sheet := &sendSheet{Default: newRecipient, Titles: map[string]string{}}
	for _, s := range open {
		title := cmp.Or(s.Title, "New session")
		sheet.Titles[s.ID] = title
		sheet.Options = append(sheet.Options, sdui.Option{Value: s.ID, Label: title + " · " + s.Status})
	}
	if len(open) > 0 {
		sheet.Default = open[0].ID
	}
	sheet.Options = append(sheet.Options, sdui.Option{Value: newRecipient, Label: "New session in " + filepath.Base(worktree)})
	return sheet
}

func (a *app) submitSend(ctx context.Context, h reviewHost, ws string, raw json.RawMessage) error {
	var values map[string]string
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("send review: %w", err)
	}
	a.reviewMu.Lock()
	r := a.reviews[a.reviewSel[ws]]
	if r == nil || r.Workspace != ws || r.Sheet == nil {
		a.reviewMu.Unlock()
		return errUnknownReview
	}
	to := cmp.Or(values[sendToNode], r.Sheet.Default)
	title, offered := r.Sheet.Titles[to]
	if !offered && to != newRecipient {
		a.reviewMu.Unlock()
		return fmt.Errorf("%w: %s", errNotRecipient, to)
	}
	done, total := r.progress()
	args := editorapi.SendReviewArgs{
		Worktree: r.Key.Worktree, Review: r.ID, Base: r.Info.Labels.Left, Head: r.Info.Labels.Right,
		Reviewed: done, Total: total, Comments: r.openComments(), Note: values[sendNoteNode], Nrev: a.nrev,
	}
	if to != newRecipient {
		args.Session = to
	}
	id := r.ID
	a.reviewMu.Unlock()
	if len(args.Comments) == 0 {
		return a.closeSendSheet(ctx, h, ws)
	}
	var res editorapi.SendReviewResult
	if err := h.RunCommand(ctx, sendReviewCmd, ws, args, &res); err != nil {
		return err
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	if r = a.reviews[id]; r == nil {
		return nil
	}
	r.Recipient, r.RecipientTitle, r.Sent, r.Sheet = res.Session, cmp.Or(title, newSessionTitle), len(args.Comments), nil
	r.sendMetaLocked()
	a.persistReview(ctx, h, r)
	a.reviewChangedLocked(ctx, h, r)
	return nil
}

func (a *app) pickCardStep(ctx context.Context, h reviewHost, ws string, raw json.RawMessage) error {
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("send review: %w", err)
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	r := a.reviews[a.reviewSel[ws]]
	if r == nil || r.Workspace != ws || r.Sheet == nil || r.Card == nil {
		return errUnknownReview
	}
	list := r.returns()
	if to, ok := list.Of(values); ok {
		r.Sheet.Picked = to.ID
		return nil
	}
	if list.More(values) {
		r.Sheet.Level++
		a.renderReviewsLocked(ctx, h, ws)
	}
	return nil
}

func (a *app) submitCardSend(ctx context.Context, h reviewHost, ws, node string, raw json.RawMessage) error {
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("send review: %w", err)
	}
	a.reviewMu.Lock()
	r := a.reviews[a.reviewSel[ws]]
	if r == nil || r.Workspace != ws || r.Sheet == nil || r.Card == nil {
		a.reviewMu.Unlock()
		return errUnknownReview
	}
	args := factoryapi.SendReviewArgs{Card: r.Card.ID, From: r.Card.Step, Mode: modePost}
	switch node {
	case r.sheetID() + choicePost:
	case r.sheetID() + choiceBack:
		to, ok := r.returns().Of(values)
		if !ok {
			a.reviewMu.Unlock()
			return errNotRecipient
		}
		args.Mode, args.Step = modeSendBack, to.ID
	default:
		a.reviewMu.Unlock()
		return fmt.Errorf("%w: %s", errNotRecipient, node)
	}
	for _, c := range r.openComments() {
		args.Comments = append(args.Comments, factoryapi.ReviewComment{File: c.File, Line: c.LineStart, Text: c.Text})
	}
	id := r.ID
	a.reviewMu.Unlock()
	if len(args.Comments) == 0 {
		return a.closeSendSheet(ctx, h, ws)
	}
	var res cardSendResult
	if err := h.RunCommand(ctx, cardSendCmd, ws, args, &res); err != nil {
		return a.cardRefused(ctx, h, id, err)
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	if r = a.reviews[id]; r == nil {
		return nil
	}
	r.RecipientTitle, r.Sent, r.Sheet = cardRecipient, len(args.Comments), nil
	r.sendMetaLocked()
	a.persistReview(ctx, h, r)
	a.reviewChangedLocked(ctx, h, r)
	return nil
}

func (a *app) cardRefused(ctx context.Context, h reviewHost, id string, refused error) error {
	if err := a.openSendSheet(ctx, h, id); err != nil {
		return refused
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	if r := a.reviews[id]; r != nil && r.Sheet != nil {
		r.Sheet.Err = refused.Error()
		if pe, ok := pluginsdk.PluginErrorOf(refused); ok {
			r.Sheet.Err = pe.Message
		}
		a.renderReviewsLocked(ctx, h, r.Workspace)
	}
	return nil
}

func (a *app) closeSendSheet(ctx context.Context, h reviewHost, ws string) error {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	if r := a.reviews[a.reviewSel[ws]]; r != nil && r.Sheet != nil {
		r.Sheet = nil
		a.renderReviewsLocked(ctx, h, ws)
	}
	return nil
}

func commentRows(open []editorapi.ReviewComment) []sdui.Node {
	var rows []sdui.Node
	for _, c := range open {
		g, ok := commentGlyphs[c.Type]
		if !ok {
			g = commentGlyphs[""]
		}
		rows = append(rows, sdui.Divider(), sdui.VStack(
			sdui.HStack(sdui.WithTone(sdui.Text(g[0]), g[1]), sdui.MutedText(fmt.Sprintf("%s · %s:%d", cmp.Or(c.Type, "comment"), c.File, c.LineStart))),
			sdui.Text(c.Text),
		))
	}
	return rows
}

func (r *review) sheetID() string {
	return fmt.Sprintf("%s/%d/", sendSheetID, r.Sheet.Gen)
}

func (r *review) returns() agentsapi.ReturnList {
	return agentsapi.ReturnList{ID: r.sheetID() + "steps", Places: r.Card.BackSteps, Earlier: r.Card.Earlier, Level: r.Sheet.Level, Picked: r.Sheet.Picked, Action: actionCardStep}
}

func (r *review) cardName() string {
	if r.Card.Number == 0 {
		return "the card"
	}
	return "#" + strconv.Itoa(r.Card.Number)
}

func cardSendSheetView(r *review) sdui.Node {
	id, open := r.sheetID(), r.openComments()
	list, picked := r.returns().Node()
	children := []sdui.Node{
		sdui.HStack(sdui.WithTone(sdui.Icon("bubble.left"), "accent"), textStyled("Send the review to "+r.cardName()+"?", "title")),
	}
	if r.Sheet.Err != "" {
		children = append(children, sdui.WithTone(sdui.Text(r.Sheet.Err), "danger"))
	}
	children = append(children, commentRows(open)...)
	children = append(children, sdui.Divider())
	post := sdui.WithForm(sdui.WithAction(sdui.Button(id+choicePost, "Post to thread", ""), actionSendCard))
	buttons := []sdui.Node{
		sdui.WithVariant(sdui.WithAction(sdui.Button(id+"cancel", "Cancel", ""), "cancel"), sdui.VariantGhost),
	}
	if picked.ID == "" {
		post = sdui.WithShortcut(sdui.WithVariant(post, sdui.VariantPrimary), "cmd+return")
		buttons = append(buttons, post)
	} else {
		label := fmt.Sprintf("Send back with %d %s", len(open), plural.Word(len(open), "comment", "comments"))
		back := sdui.WithForm(sdui.WithAction(sdui.Button(id+choiceBack, label, ""), actionSendCard))
		children = append(children, textStyled("Send back to", "strong"), list)
		buttons = append(buttons,
			sdui.WithShortcut(sdui.WithVariant(post, sdui.VariantSecondary), "opt+return"),
			sdui.WithShortcut(sdui.WithVariant(back, sdui.VariantPrimary), "cmd+return"),
		)
	}
	posting := "Posting keeps " + r.cardName()
	if r.Card.StepTitle != "" {
		posting += " at " + r.Card.StepTitle
	}
	children = append(children, sdui.MutedText(posting+" and notifies no agent."), sdui.HStack(buttons...))
	form := sdui.Form(strings.TrimSuffix(id, "/"), children...)
	form.Props = map[string]any{"sheet": true}
	return form
}

func sendSheetView(r *review) sdui.Node {
	if r.Card != nil {
		return cardSendSheetView(r)
	}
	s := r.Sheet
	id := fmt.Sprintf("%s/%d", sendSheetID, s.Gen)
	open := r.openComments()
	to := sdui.HStack(sdui.MutedText(sendToOther), sdui.Select(sendToNode, s.Options, s.Default))
	if r.Opener != "" && s.Default == r.Opener {
		to = sdui.HStack(sdui.Text(sendToOpener), sdui.Select(sendToNode, s.Options, s.Default))
	}
	children := []sdui.Node{
		sdui.HStack(sdui.WithTone(sdui.Icon("bubble.left"), "accent"), textStyled("Send review to "+recipientAgent+"?", "title")),
		to,
	}
	children = append(children, commentRows(open)...)
	children = append(children,
		sdui.TextField(sendNoteNode, "", "Anything else for "+recipientAgent+"? (optional)"),
		sdui.MutedText("Resolved comments stay as notes and aren't sent. Files "+recipientAgent+" changes again turn ● here."),
		sdui.HStack(
			sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/cancel", "Cancel", ""), "cancel"), sdui.VariantSecondary),
			sdui.WithShortcut(sdui.WithVariant(sdui.Button(id+"/send", fmt.Sprintf("Send %d %s", len(open), plural.Word(len(open), "comment", "comments")), "bubble.left"), sdui.VariantPrimary), "cmd+return"),
		),
	)
	form := sdui.WithAction(sdui.Form(id, children...), "sendReview")
	form.Props["sheet"] = true
	return form
}

func (a *app) sendFromStatus(ctx context.Context, h reviewHost, ws string) error {
	for _, e := range a.host.Workspace(ws) {
		if a.host.IsCurrent(e) {
			return a.sendAt(ctx, h, ws, e.Root, e.X.tab())
		}
	}
	return errUnknownReview
}

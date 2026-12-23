package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorapi"
)

const (
	reviewIDBytes = 4
	layoutInline  = "inline"
	layoutSplit   = "split"
	categoryTest  = "test"
	categoryGen   = "generated"
	reviewDB      = "review.db"
	reviewDBDelay = 150 * time.Millisecond
	nrevTimeout   = 2 * time.Second
	nrevWaitDelay = time.Second
)

var (
	errUnknownReview = errors.New("unknown review")
	errBadLayout     = errors.New("layout must be inline or split")
)

type reviewKey struct{ Worktree, Base, Head, Scope string }

type commentReader func(worktree string) ([]editorapi.ReviewComment, error)

type nrevComment struct {
	ID        int64          `json:"id"`
	File      string         `json:"file"`
	Side      string         `json:"side"`
	LineStart int            `json:"line_start"`
	LineEnd   int            `json:"line_end"`
	Type      string         `json:"type"`
	Text      string         `json:"text"`
	Status    string         `json:"status"`
	LineText  string         `json:"line_text"`
	Replies   []commentReply `json:"replies"`
	Rev       string         `json:"rev"`
	Scope     string         `json:"scope"`
	UpdatedAt string         `json:"updated_at"`
}

type commentReply struct {
	Author string `json:"author"`
	Text   string `json:"text"`
}

type review struct {
	ID             string
	Workspace      string
	Key            reviewKey
	Root           string
	Tab            int
	Opener         string
	OpenerTitle    string
	Recipient      string
	RecipientTitle string
	Sent           int
	Info           reviewInfo
	Branch         string
	Entries        []reviewEntry
	Comments       []editorapi.ReviewComment
	All            []editorapi.ReviewComment
	Held           heldComments
	Scope          *editorapi.Scope
	Filters        reviewFilters
	DefaultTitle   string
	Sheet          *sendSheet
	Card           *editorapi.ReviewCard
	metaSent       *reviewMeta
	seq            int
	nv             reviewer
	readComments   commentReader
}

type reviewHost interface {
	Render(ctx context.Context, workspaceID, slot string, n sdui.Node) (int64, error)
	Publish(ctx context.Context, topic string, payload any) (pluginsdk.Event, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
}

func reviewID(k reviewKey) string {
	name := k.Worktree + "\x00" + k.Base + "\x00" + k.Head
	if k.Scope != "" {
		name = k.Worktree + "\x00\x00\x00" + k.Scope
	}
	sum := sha256.Sum256([]byte(name))
	return fmt.Sprintf("rv_%x", sum[:reviewIDBytes])
}

func newReview(ws, root string, key reviewKey, tab int, nv reviewer, read commentReader) *review {
	return &review{
		ID:           reviewID(key),
		Workspace:    ws,
		Key:          key,
		Root:         root,
		Tab:          tab,
		Filters:      defaultFilters(),
		nv:           nv,
		readComments: read,
	}
}

func defaultFilters() reviewFilters {
	return reviewFilters{Code: reviewFilter{Shown: true}, Reviewed: reviewFilter{Shown: true}}
}

func nrevComments(nrev string) commentReader {
	return func(worktree string) ([]editorapi.ReviewComment, error) {
		out, err := runNrev(context.Background(), nrev, worktree, nrevTimeout, "list", "--json", "--status", "all")
		if err != nil {
			return nil, err
		}
		var rows []nrevComment
		if err := json.Unmarshal(out, &rows); err != nil {
			return nil, fmt.Errorf("nrev list: %w", err)
		}
		list := make([]editorapi.ReviewComment, len(rows))
		for i, c := range rows {
			list[i] = editorapi.ReviewComment{
				ID: c.ID, File: c.File, Side: c.Side, LineStart: c.LineStart, LineEnd: c.LineEnd, Type: c.Type, Text: c.Text, Status: c.Status, LineText: c.LineText,
				Rev: c.Rev, Scope: c.Scope, UpdatedAt: c.UpdatedAt,
			}
			for _, r := range c.Replies {
				list[i].Replies = append(list[i].Replies, r.Author+": "+r.Text)
			}
		}
		return list, nil
	}
}

func runNrev(ctx context.Context, nrev, worktree string, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, nrev, args...)
	cmd.Dir = worktree
	cmd.WaitDelay = nrevWaitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && len(exit.Stderr) > 0 {
		return nil, fmt.Errorf("nrev %s: %w: %s", args[0], err, strings.TrimSpace(string(exit.Stderr)))
	}
	return nil, fmt.Errorf("nrev %s: %w", args[0], err)
}

func (r *review) categoryShown(e reviewEntry) bool {
	switch e.Category {
	case categoryTest:
		return r.Filters.Tests.Shown
	case categoryGen:
		return r.Filters.Generated.Shown
	}
	return r.Filters.Code.Shown
}

func (r *review) shownEntries() []reviewEntry {
	var out []reviewEntry
	for _, e := range r.Entries {
		if r.categoryShown(e) {
			out = append(out, e)
		}
	}
	return out
}

func reviewedNow(e reviewEntry) bool {
	return e.Reviewed && !e.Stale
}

func (r *review) progress() (int, int) {
	shown := r.shownEntries()
	done := 0
	for _, e := range shown {
		if reviewedNow(e) {
			done++
		}
	}
	return done, len(shown)
}

func (r *review) openComments() []editorapi.ReviewComment {
	return stillOpen(r.Comments, r.Held)
}

func (r *review) sendable() []editorapi.ReviewComment {
	if r.Card == nil {
		return r.openComments()
	}
	return stillOpen(r.All, r.Held)
}

func (r *review) payload(closed bool) editorapi.Review {
	done, total := r.progress()
	var states []editorapi.CommentState
	for _, c := range r.Comments {
		states = append(states, editorapi.CommentState{ID: c.ID, Status: c.Status})
	}
	return editorapi.Review{
		WorkspaceID: r.Workspace, ID: r.ID, Worktree: r.Key.Worktree, Base: r.Key.Base, Head: r.Key.Head,
		Opener: r.Opener, Recipient: r.Recipient, Reviewed: done, Total: total, Open: len(r.openComments()), Sent: r.Sent, Closed: closed,
		Comments: states, Scope: r.Key.Scope,
	}
}

func (r *review) refresh(comments bool) error {
	if filters, err := r.nv.reviewFilters(r.Tab); err == nil {
		r.Filters = filters
	} else {
		logError("review filters", err)
	}
	entries, err := r.nv.reviewEntries(r.Tab)
	if err != nil {
		return err
	}
	r.Entries = entries
	if comments {
		list, err := r.readComments(r.Key.Worktree)
		if err != nil {
			return err
		}
		r.All = list
		r.Comments = slices.DeleteFunc(slices.Clone(list), func(c editorapi.ReviewComment) bool { return c.Scope != r.Key.Scope })
	}
	return nil
}

func (a *app) reviewEvent(h reviewHost, e *editor, ev nvimEvent) {
	go a.applyReviewEvent(context.Background(), h, e.ID, e.Root, ev)
}

func (a *app) applyReviewEvent(ctx context.Context, h reviewHost, ws, root string, ev nvimEvent) {
	if ev.Kind == "send" {
		if err := a.sendAt(ctx, h, ws, root, ev.Tab); err != nil {
			logError("review send", err)
		}
		return
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	r := a.reviewAtLocked(ws, root, ev.Tab)
	if r == nil {
		return
	}
	if ev.Kind == "closed" {
		a.removeReviewLocked(ctx, h, r)
		a.renderReviewsLocked(ctx, h, ws)
		return
	}
	if err := r.refresh(ev.Kind != "file_open"); err != nil {
		logError("review "+ev.Kind, err)
	}
	a.reviewChangedLocked(ctx, h, r)
}

func (a *app) reviewAtLocked(ws, root string, tab int) *review {
	for _, r := range a.reviews {
		if r.Workspace == ws && r.Root == root && r.Tab == tab {
			return r
		}
	}
	return nil
}

func (a *app) workspaceReviewsLocked(ws string) []*review {
	var out []*review
	for _, r := range a.reviews {
		if r.Workspace == ws {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(x, y *review) int { return cmp.Compare(x.seq, y.seq) })
	return out
}

func (a *app) addReviewLocked(r *review) {
	a.reviewSeq++
	r.seq = a.reviewSeq
	a.reviews[r.ID] = r
	a.reviewSel[r.Workspace] = r.ID
}

func (a *app) removeReviewLocked(ctx context.Context, h reviewHost, r *review) {
	delete(a.reviews, r.ID)
	if a.reviewSel[r.Workspace] == r.ID {
		delete(a.reviewSel, r.Workspace)
		if rest := a.workspaceReviewsLocked(r.Workspace); len(rest) > 0 {
			a.reviewSel[r.Workspace] = rest[len(rest)-1].ID
		}
	}
	a.publishReviewLocked(ctx, h, r, true)
	delete(a.reviewPublished, r.ID)
	a.publishCurrentLocked(ctx, h, r.Workspace, r.Root)
}

func (a *app) reviewChangedLocked(ctx context.Context, h reviewHost, r *review) {
	a.publishReviewLocked(ctx, h, r, false)
	a.publishCurrentLocked(ctx, h, r.Workspace, r.Root)
	a.renderReviewsLocked(ctx, h, r.Workspace)
}

func editorTabKey(ws, root string) string {
	return ws + "\x00" + root
}

type nvimConn struct{ _ byte }

type editorTab struct {
	tab  int
	conn *nvimConn
}

func (a *app) setTab(ws, root string, tab int, conn *nvimConn) {
	a.tabMu.Lock()
	defer a.tabMu.Unlock()
	a.reviewTabs[editorTabKey(ws, root)] = editorTab{tab: tab, conn: conn}
}

func (a *app) clearTabOnExit(h reviewHost, ws, root string, c *client, conn *nvimConn) {
	<-c.done
	a.clearTab(context.Background(), h, ws, root, conn)
}

func (a *app) clearTab(ctx context.Context, h reviewHost, ws, root string, conn *nvimConn) {
	key := editorTabKey(ws, root)
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	a.tabMu.Lock()
	cur, ok := a.reviewTabs[key]
	if ok && cur.conn == conn {
		delete(a.reviewTabs, key)
	}
	a.tabMu.Unlock()
	if !ok || cur.conn != conn {
		return
	}
	last, ok := a.currentSent[key]
	delete(a.currentSent, key)
	if !ok || last.ID == "" {
		return
	}
	if _, err := h.Publish(ctx, currentReviewTopic, editorapi.CurrentReview{WorkspaceID: ws, Worktree: root}); err != nil {
		logError("publish current review", err)
	}
}

func (a *app) publishCurrent(ctx context.Context, h reviewHost, ws, root string) {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	a.publishCurrentLocked(ctx, h, ws, root)
}

func (a *app) publishCurrentLocked(ctx context.Context, h reviewHost, ws, root string) {
	key := editorTabKey(ws, root)
	a.tabMu.Lock()
	cur, ok := a.reviewTabs[key]
	a.tabMu.Unlock()
	if !ok {
		return
	}
	p := editorapi.CurrentReview{WorkspaceID: ws, Worktree: root}
	if r := a.reviewAtLocked(ws, root, cur.tab); r != nil {
		p.ID = r.ID
	}
	if last, sent := a.currentSent[key]; sent && last == p {
		return
	}
	a.currentSent[key] = p
	if _, err := h.Publish(ctx, currentReviewTopic, p); err != nil {
		logError("publish current review", err)
	}
}

func (a *app) publishReviewLocked(ctx context.Context, h reviewHost, r *review, closed bool) {
	p := r.payload(closed)
	if last, ok := a.reviewPublished[r.ID]; ok && reflect.DeepEqual(last, p) {
		return
	}
	a.reviewPublished[r.ID] = p
	if _, err := h.Publish(ctx, editorapi.TopicReview, p); err != nil {
		logError("publish review", err)
	}
}

func (a *app) renderReviewsLocked(ctx context.Context, h reviewHost, ws string) {
	rs := a.workspaceReviewsLocked(ws)
	if _, err := h.Render(ctx, ws, reviewSlot, reviewView(rs)); err != nil {
		logError("render review", err)
	}
	if hint := a.reviewStatusHint; hint != nil {
		hint(ws)
	}
}

func isReviewDB(path string) bool {
	return strings.HasPrefix(filepath.Base(path), reviewDB)
}

func (a *app) scheduleReviewDB(h reviewHost, ws string) {
	a.reviewDBMu.Lock()
	defer a.reviewDBMu.Unlock()
	if a.reviewDBPending[ws] {
		return
	}
	if a.reviewDBPending == nil {
		a.reviewDBPending = map[string]bool{}
	}
	a.reviewDBPending[ws] = true
	time.AfterFunc(a.reviewDBDelay, func() {
		a.reviewDBMu.Lock()
		delete(a.reviewDBPending, ws)
		a.reviewDBMu.Unlock()
		a.syncReviews(context.Background(), h, ws)
	})
}

func (a *app) syncReviews(ctx context.Context, h reviewHost, ws string) {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	for _, r := range a.workspaceReviewsLocked(ws) {
		if err := r.refresh(true); err != nil {
			logError("review comments", err)
		}
		a.publishReviewLocked(ctx, h, r, false)
	}
	a.renderReviewsLocked(ctx, h, ws)
}

func (a *app) reviewStatus(ws, root string, tab int) (bool, int) {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	r := a.reviewAtLocked(ws, root, tab)
	if r == nil {
		return false, 0
	}
	return true, len(r.sendable())
}

func (a *app) dropReviewsOf(ctx context.Context, h reviewHost, nv reviewer) {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	touched := map[string]bool{}
	for _, r := range a.reviews {
		if r.nv == nv {
			a.removeReviewLocked(ctx, h, r)
			touched[r.Workspace] = true
		}
	}
	for ws := range touched {
		a.renderReviewsLocked(ctx, h, ws)
	}
}

func (a *app) reviewUIEvent(ctx context.Context, h reviewHost, ev pluginsdk.UIEvent) error {
	switch ev.Action {
	case "sendReview":
		return a.submitSend(ctx, h, ev.WorkspaceID, ev.Value)
	case actionSendCard:
		return a.submitCardSend(ctx, h, ev.WorkspaceID, ev.NodeID, ev.Value)
	case actionCardStep:
		return a.pickCardStep(ctx, h, ev.WorkspaceID, ev.Value)
	case "cancel":
		return a.closeSendSheet(ctx, h, ev.WorkspaceID)
	case "layout":
		a.reviewMu.Lock()
		defer a.reviewMu.Unlock()
		return a.setReviewLayoutLocked(ev.WorkspaceID, decodeString(ev.Value))
	}
	return fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

func (a *app) selectReviewLocked(r *review) error {
	a.reviewSel[r.Workspace] = r.ID
	return r.nv.reviewFocus(r.Tab)
}

func (a *app) showReview(ctx context.Context, h *pluginsdk.Host, ws, id string) error {
	a.reviewMu.Lock()
	r := a.reviews[id]
	if r == nil || r.Workspace != ws {
		a.reviewMu.Unlock()
		return fmt.Errorf("%w: %s", errUnknownReview, id)
	}
	err := a.selectReviewLocked(r)
	if err == nil {
		a.reviewChangedLocked(ctx, h, r)
	}
	a.reviewMu.Unlock()
	if err != nil {
		return err
	}
	a.host.FocusMain(ctx, h, ws, contract.OpenedForReview, r.Root)
	return nil
}

func (a *app) setReviewLayoutLocked(ws, layout string) error {
	if layout != layoutInline && layout != layoutSplit {
		return errBadLayout
	}
	a.reviewLayouts[ws] = layout
	var errs []error
	for _, r := range a.workspaceReviewsLocked(ws) {
		errs = append(errs, r.nv.reviewLayout(r.Tab, layout))
	}
	return errors.Join(errs...)
}

func decodeString(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
)

const (
	sendStorePrefix = "review-send/"
	sendKeyBytes    = 16
	sendSettles     = time.Minute
	sendAskTimeout  = 10 * time.Second
	sendKeepTimeout = 5 * time.Second
)

var errSendBusy = errors.New("The last send still runs. Try again in a moment.")

type heldComments map[int64]string

type sentComment struct {
	ID        int64  `json:"id"`
	UpdatedAt string `json:"updatedAt"`
}

type sendRecord struct {
	Key      string        `json:"key"`
	Worktree string        `json:"worktree"`
	Card     string        `json:"card"`
	Name     string        `json:"name"`
	At       time.Time     `json:"at"`
	Comments []sentComment `json:"comments"`
	Answered bool          `json:"answered,omitempty"`
	Done     bool          `json:"done,omitempty"`
}

type commentGroup = editorapi.ViewComments[editorapi.ReviewComment]

func newSendRecord(worktree string, card editorapi.ReviewCard, comments []editorapi.ReviewComment, at time.Time) sendRecord {
	rec := sendRecord{Worktree: worktree, Card: card.ID, Name: cardName(&card), At: at, Key: strconv.FormatInt(at.UnixNano(), 36)}
	for _, c := range comments {
		rec.Comments = append(rec.Comments, sentComment{ID: c.ID, UpdatedAt: c.UpdatedAt})
	}
	return rec
}

func sendStoreKey(worktree string) string {
	sum := sha256.Sum256([]byte(worktree))
	return fmt.Sprintf("%s%x", sendStorePrefix, sum[:sendKeyBytes])
}

func (rec sendRecord) held() heldComments {
	out := heldComments{}
	for _, c := range rec.Comments {
		out[c.ID] = c.UpdatedAt
	}
	return out
}

func (rec sendRecord) unknown() error {
	return fmt.Errorf("Can't tell if the last send reached %s. Try again in a moment.", rec.Name)
}

func stillOpen(list []editorapi.ReviewComment, held heldComments) []editorapi.ReviewComment {
	var out []editorapi.ReviewComment
	for _, c := range list {
		if at, ok := held[c.ID]; c.Status == "open" && (!ok || at != c.UpdatedAt) {
			out = append(out, c)
		}
	}
	return out
}

func (a *app) takeSend(ctx context.Context, worktree string) (func(), error) {
	a.reviewMu.Lock()
	turn := a.sendTurns[worktree]
	if turn == nil {
		turn = make(chan struct{}, 1)
		a.sendTurns[worktree] = turn
	}
	a.reviewMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, sendAskTimeout)
	defer cancel()
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, nil
	case <-ctx.Done():
		return nil, errSendBusy
	}
}

func (a *app) settleReview(ctx context.Context, h reviewHost, ws, worktree string) error {
	release, err := a.takeSend(ctx, worktree)
	if err != nil {
		return err
	}
	defer release()
	_, err = a.settleSend(ctx, h, ws, worktree)
	return err
}

func (a *app) settleSend(ctx context.Context, h reviewHost, ws, worktree string) (bool, error) {
	var rec sendRecord
	ok, err := a.sendRecordOf(ctx, h, worktree, &rec)
	if err != nil {
		return false, err
	}
	if !ok {
		a.hold(worktree, nil)
		return false, nil
	}
	if !rec.Done {
		arrived, err := a.askSent(ctx, h, ws, rec)
		if err != nil {
			logError("review send", err)
			return false, rec.unknown()
		}
		if !arrived && !rec.Answered && a.sinceSend(rec) < sendSettles {
			return false, rec.unknown()
		}
		if !arrived {
			return false, a.dropSend(ctx, h, worktree)
		}
	}
	return true, a.markSent(ctx, h, worktree, rec)
}

func (a *app) askSent(ctx context.Context, h reviewHost, ws string, rec sendRecord) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, sendAskTimeout)
	defer cancel()
	var card editorapi.ReviewCard
	err := h.RunCommand(ctx, cmdid.FactoryReviewCard, ws, editorapi.ReviewCardArgs{Card: rec.Card, Send: rec.Key}, &card)
	return card.Sent, err
}

func (a *app) markSent(ctx context.Context, h reviewHost, worktree string, rec sendRecord) error {
	a.hold(worktree, rec.held())
	if !rec.Done {
		rec.Done = true
		if err := a.keepSend(ctx, h, worktree, rec); err != nil {
			return err
		}
	}
	call := []string{"sent"}
	for _, c := range rec.Comments {
		call = append(call, fmt.Sprintf("%d@%s", c.ID, c.UpdatedAt))
	}
	if _, err := runNrev(ctx, a.nrev, worktree, nrevTimeout, append(call, "--to", rec.Name)...); err != nil {
		return err
	}
	return a.dropSend(ctx, h, worktree)
}

func (a *app) sendRecordOf(ctx context.Context, h reviewHost, worktree string, rec *sendRecord) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, sendKeepTimeout)
	defer cancel()
	return h.StorageGet(ctx, sendStoreKey(worktree), rec)
}

func (a *app) keepSend(ctx context.Context, h reviewHost, worktree string, rec sendRecord) error {
	ctx, cancel := context.WithTimeout(ctx, sendKeepTimeout)
	defer cancel()
	return h.StorageSet(ctx, sendStoreKey(worktree), rec)
}

func (a *app) dropSend(ctx context.Context, h reviewHost, worktree string) error {
	keep, cancel := context.WithTimeout(ctx, sendKeepTimeout)
	defer cancel()
	if err := h.StorageDelete(keep, sendStoreKey(worktree)); err != nil {
		return err
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	delete(a.held, worktree)
	for _, r := range a.reviews {
		if r.Key.Worktree != worktree {
			continue
		}
		r.Held = nil
		if err := r.refresh(true); err != nil {
			logError("review comments", err)
		}
		a.reviewChangedLocked(ctx, h, r)
	}
	return nil
}

func (a *app) hold(worktree string, held heldComments) {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	a.held[worktree] = held
	for _, r := range a.reviews {
		if r.Key.Worktree == worktree {
			r.Held = held
		}
	}
}

func (a *app) sinceSend(rec sendRecord) time.Duration {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	if at, ok := a.sentAt[rec.Worktree]; ok {
		return time.Since(at)
	}
	return time.Since(rec.At)
}

func (a *app) sendToCard(ctx context.Context, h reviewHost, ws, worktree string, rec sendRecord, args any) error {
	a.reviewMu.Lock()
	a.sentAt[worktree] = time.Now()
	a.reviewMu.Unlock()
	if err := a.keepSend(ctx, h, worktree, rec); err != nil {
		return err
	}
	var res cardSendResult
	refused := h.RunCommand(ctx, cardSendCmd, ws, args, &res)
	after := context.WithoutCancel(ctx)
	if refused == nil {
		if err := a.markSent(after, h, worktree, rec); err != nil {
			logError("review send", err)
		}
		return nil
	}
	if _, ok := pluginsdk.PluginErrorOf(refused); ok {
		rec.Answered = true
		if err := a.keepSend(after, h, worktree, rec); err != nil {
			logError("review send", err)
		}
	}
	arrived, err := a.settleSend(after, h, ws, worktree)
	switch {
	case arrived:
		return nil
	case err != nil:
		return err
	}
	return refused
}

func (a *app) markSentReviewsLocked(ctx context.Context, h reviewHost, worktree, card string, n int) {
	for _, r := range a.reviews {
		if r.Key.Worktree != worktree || r.Card == nil || r.Card.ID != card {
			continue
		}
		r.RecipientTitle, r.Sent, r.Sheet = cardName(r.Card), n, nil
		r.sendMetaLocked()
		a.persistReview(ctx, h, r)
		a.reviewChangedLocked(ctx, h, r)
	}
}

func groupsOf(card *editorapi.ReviewCard, comments []editorapi.ReviewComment) []commentGroup {
	return editorapi.ByView(card.Views, comments, func(c editorapi.ReviewComment) string { return c.Scope })
}

func (a *app) pruneSends(ctx context.Context, h reviewStateStore, now time.Time) {
	keys, err := h.StorageList(ctx, sendStorePrefix)
	if err != nil {
		logError("prune sends", err)
		return
	}
	for _, key := range keys {
		var rec sendRecord
		if ok, err := h.StorageGet(ctx, key, &rec); err != nil || !ok {
			continue
		}
		if now.Sub(rec.At) <= reviewStateTTL && !worktreeGone(rec.Worktree) {
			continue
		}
		if err := h.StorageDelete(ctx, key); err != nil {
			logError("prune sends", err)
		}
	}
}

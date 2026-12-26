package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
)

const (
	handedKey   = "reviews-handed"
	handTimeout = 20 * time.Second
)

var errNoReview = errors.New("invalid_params: send needs the id of the review")

var handedPrefixes = []string{"review/", "review-send/"}

type frontReviews struct {
	mu  sync.Mutex
	all map[frontKey]editorapi.CurrentReview
}

type frontKey struct {
	workspace string
	root      string
}

func (f *frontReviews) at(workspace, root string) (review string, open int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.all[frontKey{workspace: workspace, root: root}]
	return r.ID, r.Open
}

func (f *frontReviews) set(r editorapi.CurrentReview) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.all == nil {
		f.all = map[frontKey]editorapi.CurrentReview{}
	}
	f.all[frontKey{workspace: r.WorkspaceID, root: r.Worktree}] = r
}

func (a *app) reviewInFront(h *pluginsdk.Host, payload json.RawMessage) {
	var r editorapi.CurrentReview
	if err := json.Unmarshal(payload, &r); err != nil {
		logError(editorapi.TopicCurrentReview, err)
		return
	}
	a.fronts.set(r)
	a.refreshStatus(h, r.WorkspaceID)
}

func (a *app) sendReview(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	review, ok := strings.CutPrefix(ev.NodeID, sendNode+"/")
	if !ok || review == "" {
		return errNoReview
	}
	return h.RunCommand(ctx, cmdid.EditorsReviewSendOpen, ev.WorkspaceID, map[string]string{"review": review}, nil)
}

func (a *app) handReviews(ctx context.Context, h *pluginsdk.Host) {
	ctx, cancel := context.WithTimeout(ctx, handTimeout)
	defer cancel()
	logError("hand over the reviews", handReviews(ctx, h))
}

func handReviews(ctx context.Context, h *pluginsdk.Host) error {
	var handed bool
	if ok, err := h.StorageGet(ctx, handedKey, &handed); err != nil || ok {
		return err
	}
	reviews := map[string]json.RawMessage{}
	for _, prefix := range handedPrefixes {
		keys, err := h.StorageList(ctx, prefix)
		if err != nil {
			return err
		}
		for _, key := range keys {
			var raw json.RawMessage
			if _, err := h.StorageGet(ctx, key, &raw); err != nil {
				return err
			}
			reviews[key] = raw
		}
	}
	if err := h.RunCommand(ctx, cmdid.EditorsReviewsImport, "", map[string]any{"reviews": reviews}, nil); err != nil {
		return err
	}
	return h.StorageSet(ctx, handedKey, true)
}

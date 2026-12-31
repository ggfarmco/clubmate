package reviews

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

type world struct {
	mu      sync.Mutex
	kept    map[string][]byte
	comment editorapi.ReviewComment
	entries []string
	offline bool
	crashes bool
	now     time.Time
}

func TestReviewCommentReachesItsCardOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		crashes bool
		later   time.Duration
		review  string
	}{
		"the reply was lost":                                 {review: "rv_one"},
		"the Factory crashed before the entry":               {crashes: true, later: 2 * sendSettles, review: "rv_one"},
		"a second workspace has a review of the same folder": {later: 2 * sendSettles, review: "rv_two"},
	} {
		t.Run(name, func(t *testing.T) {
			tree := t.TempDir()
			w := &world{
				kept:    map[string][]byte{},
				comment: editorapi.ReviewComment{ID: 7, File: "a.go", Text: "why", Status: statusOpen, UpdatedAt: "t1"},
				offline: true, crashes: tc.crashes, now: time.Now(),
			}
			require.NoError(t, w.StorageSet(t.Context(), recordPrefix+"rv_one", Record{ID: "rv_one", Workspace: "one", Worktree: tree, Card: &editorapi.ReviewCard{ID: "fc_1", Number: 48}}))
			require.NoError(t, w.StorageSet(t.Context(), recordPrefix+"rv_two", Record{ID: "rv_two", Workspace: "two", Worktree: tree}))
			before := newSends(w.ports(t))
			require.NoError(t, before.open(t.Context(), "rv_one", ""))
			require.EqualError(t, post(t, before, "rv_one"), "Can't tell if the last send reached #48. Try again in a moment.")

			w.offline, w.crashes, w.now = false, false, w.now.Add(tc.later)
			after := newSends(w.ports(t))
			if err := after.open(t.Context(), tc.review, ""); err == nil {
				require.NoError(t, post(t, after, tc.review))
			}

			assert.Len(t, w.entries, 1)
			assert.Equal(t, "sent", w.comment.Status)
			assert.NotContains(t, w.kept, sendStoreKey(tree))
		})
	}
}

func post(t *testing.T, s *sends, id string) error {
	t.Helper()
	rec, ok := s.ports.Records.ByID(id)
	require.True(t, ok)
	return s.submitToCard(t.Context(), rec, sendInput{Mode: modePost, Seen: seenOf(rec, s.sendable(rec))})
}

func (w *world) ports(t *testing.T) sendPorts {
	t.Helper()
	records := newRecords(w, func() time.Time { return w.now }, func(string) {})
	require.NoError(t, records.load(t.Context()))
	return sendPorts{
		Records: records, Editor: w, Comments: w, Agents: w, Factory: w, Store: w, Screen: w,
		Branch: func(context.Context, string) string { return "main" }, Now: func() time.Time { return w.now },
	}
}

func (w *world) SendToCard(_ context.Context, ws string, args factoryapi.SendReviewArgs) error {
	if w.crashes {
		return context.DeadlineExceeded
	}
	w.entries = append(w.entries, ws+"/"+args.Key)
	if w.offline {
		return context.DeadlineExceeded
	}
	return nil
}

func (w *world) ReviewCard(_ context.Context, ws string, args editorapi.ReviewCardArgs) (editorapi.ReviewCard, error) {
	if w.offline && args.Send != "" {
		return editorapi.ReviewCard{}, context.DeadlineExceeded
	}
	return editorapi.ReviewCard{ID: args.Card, Number: 48, Sent: slices.Contains(w.entries, ws+"/"+args.Send)}, nil
}

func (w *world) List(context.Context, string) ([]editorapi.ReviewComment, error) {
	return []editorapi.ReviewComment{w.comment}, nil
}

func (w *world) MarkSent(_ context.Context, _ string, sent []sentComment, _ string) error {
	if slices.Contains(sent, sentComment{ID: w.comment.ID, UpdatedAt: w.comment.UpdatedAt}) {
		w.comment.Status = "sent"
	}
	return nil
}

func (w *world) About(context.Context, string, About) error { return nil }

func (w *world) Sessions(context.Context, string) ([]agentsapi.Session, error) { return nil, nil }

func (w *world) SendToSession(context.Context, string, editorapi.SendReviewArgs) (editorapi.SendReviewResult, error) {
	return editorapi.SendReviewResult{}, nil
}

func (w *world) Invalidate(context.Context, string, string, sdui.Params) error { return nil }

func (w *world) OpenPlace(context.Context, contract.ClientOpenParams) (contract.ClientOpenResult, error) {
	return contract.ClientOpenResult{Delivered: true}, nil
}

func (w *world) StorageGet(_ context.Context, key string, out any) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	raw, ok := w.kept[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (w *world) StorageSet(_ context.Context, key string, v any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	raw, err := json.Marshal(v)
	w.kept[key] = raw
	return err
}

func (w *world) StorageDelete(_ context.Context, key string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.kept, key)
	return nil
}

func (w *world) StorageList(_ context.Context, prefix string) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.DeleteFunc(slices.Collect(maps.Keys(w.kept)), func(k string) bool { return !strings.HasPrefix(k, prefix) }), nil
}

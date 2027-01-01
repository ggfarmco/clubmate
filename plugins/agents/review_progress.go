package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	reviewShowCmd   = cmdid.EditorsReviewShow
	actOpenReview   = "openReview"
	actCloseReviews = "closeReviews"
	openReviewLabel = "Open review"
	openReviewKey   = "cmd+r"
	openReviewNode  = "openReview"
	reviewBoardKey  = "reviews"
)

type savedBoard struct {
	Seq    int64                       `json:"seq"`
	Open   []editorapi.Review          `json:"open,omitempty"`
	States map[string]map[int64]string `json:"states,omitempty"`
}

type reviewProgress struct {
	ID       string   `json:"id"`
	Reviewed int      `json:"reviewed"`
	Total    int      `json:"total"`
	Open     int      `json:"open"`
	Sent     int      `json:"sent"`
	Text     string   `json:"text"`
	Short    string   `json:"short"`
	Counted  bool     `json:"-"`
	Reviews  int      `json:"-"`
	Programs []string `json:"-"`
}

type reviewBoard struct {
	mu       sync.Mutex
	open     map[string]editorapi.Review
	seq      map[string]int
	states   map[string]map[int64]string
	closedIn map[string]string
	next     int
}

func newReviewBoard() *reviewBoard {
	return &reviewBoard{open: map[string]editorapi.Review{}, seq: map[string]int{}, states: map[string]map[int64]string{}, closedIn: map[string]string{}}
}

func (b *reviewBoard) apply(raw json.RawMessage) (string, []string, bool) {
	var p editorapi.Review
	if json.Unmarshal(raw, &p) != nil || p.ID == "" {
		return "", nil, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	last := b.open[p.ID]
	people := slices.Compact(slices.Sorted(slices.Values([]string{p.Opener, p.Recipient, last.Opener, last.Recipient})))
	people = slices.DeleteFunc(people, func(id string) bool { return id == "" })
	if p.Comments != nil {
		states := map[int64]string{}
		for _, c := range p.Comments {
			states[c.ID] = c.Status
		}
		b.states[p.ID] = states
	}
	if p.Closed {
		b.closedIn[p.ID] = cmp.Or(p.Worktree, last.Worktree)
		delete(b.open, p.ID)
		delete(b.seq, p.ID)
		return p.WorkspaceID, people, true
	}
	b.next++
	b.open[p.ID], b.seq[p.ID] = p, b.next
	return p.WorkspaceID, people, true
}

func (b *reviewBoard) keepOnly(raw json.RawMessage) map[string][]string {
	var ready editorapi.ReviewsReady
	if json.Unmarshal(raw, &ready) != nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	people := map[string][]string{}
	for _, p := range b.open {
		if slices.Contains(ready.Reviews, p.ID) {
			continue
		}
		b.closedIn[p.ID] = p.Worktree
		delete(b.open, p.ID)
		delete(b.seq, p.ID)
		for _, id := range []string{p.Opener, p.Recipient} {
			if id != "" && !slices.Contains(people[p.WorkspaceID], id) {
				people[p.WorkspaceID] = append(people[p.WorkspaceID], id)
			}
		}
	}
	for _, ids := range people {
		slices.Sort(ids)
	}
	return people
}

func (b *reviewBoard) save(ctx context.Context, kv sessionStore, seq int64) error {
	b.mu.Lock()
	saved := savedBoard{Seq: seq, Open: slices.SortedFunc(maps.Values(b.open), func(x, y editorapi.Review) int { return b.seq[x.ID] - b.seq[y.ID] }), States: b.states}
	raw, err := json.Marshal(saved)
	b.mu.Unlock()
	if err != nil {
		return err
	}
	return kv.StorageSet(ctx, reviewBoardKey, json.RawMessage(raw))
}

func (b *reviewBoard) takeClosed() (map[string]map[int64]string, map[string]bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	closed, worktrees := map[string]map[int64]string{}, map[string]bool{}
	for id, states := range b.states {
		if _, ok := b.open[id]; ok {
			continue
		}
		closed[id] = states
		if wt := b.closedIn[id]; wt != "" {
			worktrees[wt] = true
		}
		delete(b.states, id)
	}
	clear(b.closedIn)
	return closed, worktrees
}

func (b *reviewBoard) load(ctx context.Context, kv sessionStore) (int64, error) {
	var saved savedBoard
	if found, err := kv.StorageGet(ctx, reviewBoardKey, &saved); err != nil || !found {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range saved.Open {
		b.next++
		b.open[p.ID], b.seq[p.ID] = p, b.next
	}
	maps.Copy(b.states, saved.States)
	return saved.Seq, nil
}

func (a *app) loadReviews(ctx context.Context, kv sessionStore) (int64, error) {
	seq, err := a.reviews.load(ctx, kv)
	if err != nil || !a.freezeClosedReviews(nil, true) {
		return seq, err
	}
	return seq, a.reviews.save(ctx, kv, seq)
}

func (a *app) freezeClosedReviews(people []*session, everyone bool) bool {
	closed, worktrees := a.reviews.takeClosed()
	if len(closed) == 0 {
		return false
	}
	for _, s := range a.allSessions() {
		if everyone || slices.Contains(people, s) || worktrees[s.snapshot().Worktree] {
			s.freezeReviews(closed)
		}
	}
	return true
}

func (a *app) reviewsChanged(ctx context.Context, seq int64, people map[string][]string) {
	var sessions []*session
	for _, ids := range people {
		for _, id := range ids {
			if s := a.session(id); s != nil {
				sessions = append(sessions, s)
			}
		}
	}
	a.freezeClosedReviews(sessions, false)
	if err := a.reviews.save(ctx, a.host, seq); err != nil {
		fmt.Fprintln(os.Stderr, "agents: save reviews:", err)
	}
	for _, s := range sessions {
		a.notes.mark(s, changeReview, false)
	}
	for ws := range people {
		a.kick(ws)
	}
}

func (b *reviewBoard) ref(id string) (reviewRef, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, ok := b.open[id]
	return reviewRef{ID: p.ID, Worktree: p.Worktree, Base: p.Base, Head: p.Head, Opener: p.Opener, Recipient: p.Recipient}, ok
}

func (b *reviewBoard) progress(session string) *reviewProgress {
	all := b.of(session)
	if len(all) == 0 {
		return nil
	}
	best := all[0]
	out := &reviewProgress{
		ID: best.ID, Reviewed: best.Reviewed, Total: best.Total, Open: best.Open, Sent: best.Sent,
		Text: "review", Short: "review", Counted: best.HasCount(), Reviews: len(all),
	}
	for _, p := range all {
		if p.Program != "" {
			out.Programs = append(out.Programs, p.Program)
		}
	}
	if out.Counted {
		out.Text = fmt.Sprintf("review %d/%d · %d", best.Reviewed, best.Total, best.Open)
		out.Short = shortProgress(best.Reviewed, best.Total, best.Open)
	}
	return out
}

func (b *reviewBoard) shown(session string, editors editorapi.State) *reviewProgress {
	if editors.Review == nil {
		return nil
	}
	return b.progress(session)
}

func (b *reviewBoard) of(session string) []editorapi.Review {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []editorapi.Review
	for _, p := range b.open {
		if p.Opener == session || p.Recipient == session {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(x, y editorapi.Review) int {
		return cmp.Or(y.UsedAt.Compare(x.UsedAt), b.seq[y.ID]-b.seq[x.ID])
	})
	return out
}

func shortProgress(reviewed, total, open int) string {
	if open == 0 {
		return fmt.Sprintf("%d/%d", reviewed, total)
	}
	return fmt.Sprintf("%d/%d · %d", reviewed, total, open)
}

func (b *reviewBoard) cards(frozen map[string]map[int64]string) (map[string]map[int64]string, map[string]bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	states := make(map[string]map[int64]string, len(frozen)+len(b.states))
	maps.Copy(states, frozen)
	maps.Copy(states, b.states)
	open := make(map[string]bool, len(b.open))
	for id := range b.open {
		open[id] = true
	}
	return states, open
}

func reviewBadge(p *reviewProgress) sdui.HeaderBadge {
	if !p.Counted {
		return sdui.HeaderBadge{Text: "Review"}
	}
	tone := ""
	if p.Total > 0 && p.Reviewed == p.Total {
		tone = "success"
	}
	if p.Sent > 0 {
		return sdui.HeaderBadge{Text: fmt.Sprintf("Review %d/%d · %d %s sent", p.Reviewed, p.Total, p.Sent, plural(p.Sent, "comment", "comments")), Tone: tone}
	}
	return sdui.HeaderBadge{Text: fmt.Sprintf("Review %d/%d · %d %s", p.Reviewed, p.Total, p.Open, plural(p.Open, "comment", "comments")), Tone: tone}
}

func openReviewButton(sid string, st editorapi.State) sdui.Node {
	return sdui.WithShortcut(openReviewAt(sid+"/"+openReviewNode, st), openReviewKey)
}

// openReviewAt has the action twice: the core takes a button that this device may not press away only by its `on`, and the header of the Mac finds the button by the prop.
func openReviewAt(id string, st editorapi.State) sdui.Node {
	n := sdui.WithHelp(sdui.WithVariant(sdui.WithAction(sdui.Button(id, openReviewLabel, openReviewIcon), actOpenReview), sdui.VariantGhost), st.ReviewHint())
	return onEvent(n, sdui.OnTap, sdui.Event(actOpenReview))
}

func closeReviewsLabel(p *reviewProgress) string {
	if p.Reviews > 1 {
		return fmt.Sprintf("Close %d reviews", p.Reviews)
	}
	return "Close review"
}

func closeReviewsAsk(programs []string) string {
	switch len(programs) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("“%s” is running. Close the terminal?", programs[0])
	}
	return fmt.Sprintf("%d programs are running. Close their terminals?", len(programs))
}

func (b *reviewBoard) end(ctx context.Context, host *pluginsdk.Host, workspaceID, session string) error {
	var errs []error
	for _, p := range b.of(session) {
		errs = append(errs, host.RunCommand(ctx, cmdid.EditorsReviewEnd, workspaceID, map[string]string{"id": p.ID}, nil))
	}
	return errors.Join(errs...)
}

func (a *app) openReview(ctx context.Context, workspaceID, sid, id, from string) error {
	if id == "" {
		p := a.reviews.progress(sid)
		if p == nil {
			return nil
		}
		id = p.ID
	}
	return editorcall.Plain(a.host.RunCommand(ctx, reviewShowCmd, workspaceID, editorapi.ReviewShow{ID: id, From: from}, nil))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

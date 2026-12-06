package main

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"time"

	"clubmate/plugins/internal/cmdid"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

const (
	worktreeIndexCmd = cmdid.GitWorktreeIndex
	codeRootCmd      = cmdid.EditorCodeRoot
	codeRootWait     = time.Second
	staleAfter       = 30 * 24 * time.Hour
	recentWithin     = 7 * 24 * time.Hour

	groupNow    = "now"
	groupLive   = "live"
	groupRecent = "recent"
	groupTask   = "task"
	groupOther  = "other"
	groupHand   = "byHand"
	groupStale  = "stale"
)

var worktreeGroups = []string{groupNow, groupLive, groupRecent, groupTask, groupOther, groupHand, groupStale}

type gitWorktree struct {
	Repo       string    `json:"repo"`
	Path       string    `json:"path"`
	Branch     string    `json:"branch"`
	Head       string    `json:"head"`
	Committed  time.Time `json:"committed"`
	Main       bool      `json:"main"`
	Current    bool      `json:"current"`
	Created    time.Time `json:"created,omitzero"`
	LastOpened time.Time `json:"lastOpened,omitzero"`
	MadeBy     string    `json:"madeBy,omitempty"`
	Merged     bool      `json:"merged"`
	RemoteGone bool      `json:"remoteGone"`
	Locked     bool      `json:"locked,omitempty"`
	LockWhy    string    `json:"lockWhy,omitempty"`
}

type worktreeRow struct {
	gitWorktree
	Now     bool                `json:"now"`
	Live    bool                `json:"live"`
	Active  time.Time           `json:"active,omitzero"`
	Task    *worktreeTask       `json:"task,omitempty"`
	Session *worktreeSessionRef `json:"session,omitempty"`
	ByHand  bool                `json:"byHand"`
	Stale   bool                `json:"stale"`
	Group   string              `json:"group"`
	Folder  string              `json:"folder"`
	Detail  string              `json:"detail"`
	Icon    string              `json:"icon"`
	Tone    string              `json:"tone,omitempty"`
	landing taskRepo
}

type worktreeTask struct {
	Session string `json:"session,omitempty"`
	Title   string `json:"title"`
	State   string `json:"state"`
}

type worktreeSessionRef struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

type sessionFact struct {
	rec  record
	live bool
}

type taskLink struct {
	owner record
	look  repoLook
	repo  taskRepo
}

func (a *app) codeFolder(ctx context.Context, workspaceID string) string {
	ctx, cancel := context.WithTimeout(ctx, codeRootWait)
	defer cancel()
	var out editorroot.CodeRoot
	if err := a.host.RunCommand(ctx, codeRootCmd, workspaceID, struct{}{}, &out); err != nil {
		return ""
	}
	return out.Folder
}

func joinWorktrees(index []gitWorktree, facts []sessionFact, code string, now time.Time) []worktreeRow {
	rows := make([]worktreeRow, len(index))
	byPath := make(map[string][]int, len(index))
	if code == "" && len(index) > 0 {
		code = index[0].Repo
	}
	for i, w := range index {
		rows[i].gitWorktree = w
		rows[i].Now = w.Current && w.Repo == code
		rows[i].Folder = filepath.Base(w.Repo)
		path := gitrepo.Canonical(w.Path)
		byPath[path] = append(byPath[path], i)
	}
	best := make([]*sessionFact, len(rows))
	links := taskLinks(facts, now)
	for i := range facts {
		fact := &facts[i]
		for _, row := range rowsHolding(byPath, fact.rec.Worktree) {
			rows[row].Live = rows[row].Live || fact.live
			if fact.rec.UpdatedAt.After(rows[row].Active) {
				rows[row].Active = fact.rec.UpdatedAt
			}
			if best[row] == nil || betterSession(fact, best[row]) {
				best[row] = fact
			}
		}
	}
	for i := range rows {
		rows[i].attach(best[i], links)
		rows[i].classify(now)
	}
	slices.SortStableFunc(rows, func(x, y worktreeRow) int {
		return cmp.Or(cmp.Compare(groupRank(x.Group), groupRank(y.Group)), y.lastTouched().Compare(x.lastTouched()))
	})
	return rows
}

func (w *worktreeRow) attach(fact *sessionFact, links map[string]taskLink) repoLook {
	if fact == nil {
		return repoLook{}
	}
	rec := fact.rec
	w.Session = &worktreeSessionRef{ID: rec.ID, Title: rec.Title, Status: rec.Status}
	if link, ok := links[rec.ID]; ok {
		w.Task = &worktreeTask{Session: link.owner.ID, Title: link.owner.Title, State: link.look.word}
		w.landing = link.repo
		return link.look
	}
	look := w.sessionLook(rec)
	w.Task = &worktreeTask{Title: rec.Title, State: look.word}
	return look
}

func (w *worktreeRow) sessionLook(rec record) repoLook {
	switch {
	case w.Live && (rec.Status == statusRunning || rec.Status == statusWaiting):
		return repoLook{word: rec.Status, icon: statusIcons[rec.Status], tone: statusTones[rec.Status]}
	case w.Live:
		return repoLook{word: wordQueued, icon: statusIcons[statusIdle]}
	case w.Merged:
		return repoLook{word: wordMerged, icon: statusIcons[statusDone]}
	}
	return repoLook{word: wordOnBranch, icon: statusIcons[statusDone]}
}

func (w *worktreeRow) classify(now time.Time) {
	w.ByHand = w.Session == nil && !w.Main && w.MadeBy == ""
	w.Stale = !w.Live && !w.Current && !w.Now && !w.Main && (w.Merged || now.Sub(w.lastTouched()) >= staleAfter)
	recent := !w.LastOpened.IsZero() && now.Sub(w.LastOpened) <= recentWithin
	switch {
	case w.Now:
		w.Group = groupNow
	case w.Live:
		w.Group = groupLive
	case recent:
		w.Group = groupRecent
	case w.ByHand:
		w.Group = groupHand
	case w.Stale:
		w.Group = groupStale
	case w.Task != nil && !w.Main:
		w.Group = groupTask
	default:
		w.Group = groupOther
	}
}

func (w *worktreeRow) lastTouched() time.Time {
	return slices.MaxFunc([]time.Time{w.Committed, w.LastOpened, w.Active, w.Created}, time.Time.Compare)
}

func taskLinks(facts []sessionFact, now time.Time) map[string]taskLink {
	links := map[string]taskLink{}
	for _, fact := range facts {
		if !ownsTask(fact.rec) {
			continue
		}
		for _, e := range fact.rec.repoEntries() {
			if e.repo.Session != "" {
				links[e.repo.Session] = taskLink{owner: fact.rec, look: lookOf(e, nil, now), repo: e.repo}
			}
		}
	}
	return links
}

func rowsHolding(byPath map[string][]int, worktree string) []int {
	if worktree == "" {
		return nil
	}
	for dir := gitrepo.Canonical(worktree); ; dir = filepath.Dir(dir) {
		if rows, ok := byPath[dir]; ok {
			return rows
		}
		if dir == filepath.Dir(dir) || filepath.Base(dir) == worktreesDir {
			return nil
		}
	}
}

func betterSession(x, y *sessionFact) bool {
	if x.live != y.live {
		return x.live
	}
	return x.rec.UpdatedAt.After(y.rec.UpdatedAt)
}

func ownsTask(rec record) bool {
	return rec.Task != nil && rec.HandoffTo == ""
}

func groupRank(group string) int {
	return slices.Index(worktreeGroups, group)
}

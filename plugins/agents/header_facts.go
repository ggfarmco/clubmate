package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/limits"
)

const (
	detailActivity = "Activity"
	detailBranch   = "Branch"
	detailLanding  = "Landing"
	detailContext  = "Context"
	detailHandoff  = "Handoff"
	detailLimits   = "Limits"
	detailCard     = "Card"
	detailStep     = "Step"
	detailBoard    = "Board"

	noWorktree   = "no worktree"
	sinceWord    = "since "
	resetsWord   = "resets "
	queueLineFmt = "%d/%d → %s · %s"
)

var limitLabels = map[string]string{limits.FiveHour: "5 h", limits.SevenDay: "7 d"}

func headerDetails(sc screen) []sdui.HeaderDetail {
	var out []sdui.HeaderDetail
	add := func(label, value string) {
		if value != "" {
			out = append(out, sdui.HeaderDetail{Label: label, Value: value})
		}
	}
	rec := sc.View.Session
	row := sc.Row
	row.Rec, row.Children, row.Review = &rec, sc.Children, sc.Review
	if c := rec.aboutCard(); c != nil {
		add(detailCard, cardFact(c))
		add(detailStep, c.StepTitle)
		add(detailBoard, c.BoardTitle)
	}
	add(detailActivity, activityFact(relativeActivity(row, sc.Now), rec.CreatedAt, sc.Now))
	add(detailBranch, branchFact(sc.Branch, rec.Worktree, sc.Linked))
	add(detailLanding, sc.QueueLine)
	add(detailContext, contextFact(sc.View.Usage))
	if finishes(rec) {
		add(detailHandoff, handoffRow(rec, sc.View.Usage, sc.HandoffRule))
	}
	add(detailLimits, limitsFact(sc.Share, sc.WeekResets, sc.Now))
	return out
}

func relativeActivity(row sessionRow, now time.Time) string {
	if displayStatus(*row.Rec, row.Children) == statusRunning {
		return activity(row, now)
	}
	if row.Rec.UpdatedAt.IsZero() {
		return ""
	}
	return ago(row.Rec.UpdatedAt, now)
}

func activityFact(activity string, start, now time.Time) string {
	if start.IsZero() {
		return activity
	}
	return strings.Join(nonEmpty(activity, sinceWord+startClock(start, now)), " · ")
}

func startClock(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch {
	case sameDay(t, now):
		return t.Format("15:04")
	case now.Sub(t) < 6*24*time.Hour:
		return t.Format("Mon 15:04")
	}
	return t.Format("Jan 2")
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func branchFact(branch, worktree string, linked bool) string {
	if branch == "" {
		return ""
	}
	if !linked {
		return branch + " · " + noWorktree
	}
	return branch + " · " + filepath.Base(worktree)
}

func linkedWorktree(dir string) bool {
	if dir == "" {
		return false
	}
	fi, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && !fi.IsDir()
}

// contextFact says what a session uses of its window. An agent can tell the first number before the second one.
func contextFact(u *harness.UsageUpdate) string {
	fill, ok := contextFill(u)
	switch {
	case ok:
		return strconv.Itoa(fill) + "% · " + kilo(u.Used) + " / " + kilo(u.Size)
	case u != nil && u.Used > 0:
		return kilo(u.Used) + " tokens · Window unknown"
	}
	return ""
}

func kilo(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	return strconv.Itoa((n+500)/1000) + "k"
}

func limitsFact(share map[string]float64, weekResets int64, now time.Time) string {
	var parts []string
	for _, name := range limits.Windows {
		if v := limits.Amount(share[name]); v != "" {
			parts = append(parts, limitLabels[name]+" "+v)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	if at := time.Unix(weekResets, 0); weekResets > 0 && at.After(now) {
		parts = append(parts, resetsWord+at.Local().Format("Mon"))
	}
	return strings.Join(parts, " · ")
}

func (a *app) queueLine(session string) string {
	var line string
	best := 0
	for _, q := range a.queues.all() {
		for i, e := range q.Entries {
			if e.Session != session || e.Mode == queueModeDirty || best > 0 && i+1 >= best {
				continue
			}
			word, _, _ := entryLook(e.State, a.headStep(q, e), false)
			best, line = i+1, fmt.Sprintf(queueLineFmt, i+1, len(q.Entries), q.Into, word)
		}
	}
	return line
}

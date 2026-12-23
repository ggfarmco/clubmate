package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/graphs"
)

const (
	olderAfter     = 3 * 24 * time.Hour
	olderAfterEnv  = "CLUBMATE_AGENTS_OLDER_AFTER"
	olderPageSize  = 30
	olderPageMax   = 100
	olderCursorSep = "."
)

var (
	errOlderCursor = errors.New("invalid_params: before is not a cursor from agents.sessions-older")
	errClosedRow   = errors.New("invalid_params: row is not a key from closedGroups in agents.sessions")
)

type sessionsOlderArgs struct {
	Before string `json:"before"`
	Limit  int    `json:"limit"`
	Row    string `json:"row"`
}

type olderReply struct {
	Sessions []sessionInfo `json:"sessions"`
	Next     string        `json:"next,omitempty"`
	Count    int           `json:"count"`
}

func (a *app) sessionsOlderCommand(ctx context.Context, cmd pluginsdk.CommandRun, args sessionsOlderArgs) (any, error) {
	if args.Row != "" && !closedRowKey(args.Row) {
		return nil, errClosedRow
	}
	after, err := parseOlderCursor(args.Before)
	if err != nil {
		return nil, err
	}
	w, home, err := a.workspaceHome(ctx, cmd.WorkspaceID)
	if err != nil && !errors.Is(err, errNoFolder) {
		return nil, fmt.Errorf("sessions-older: workspace home: %w", err)
	}
	limit := olderPageSize
	if args.Limit > 0 {
		limit = min(args.Limit, olderPageMax)
	}
	infos, index, _ := a.listInfos(ctx, cmd.WorkspaceID, w, home, nil)
	row := index.OldAll
	if args.Row != "" {
		row = index.row(args.Row)
		setClosedRows(infos, index)
	}
	return olderPage(row, visibleInfos(cmd, infos), after, limit), nil
}

func closedRowKey(key string) bool {
	return key == olderKey || strings.HasPrefix(key, cardRowPrefix) || strings.HasPrefix(key, jobRowPrefix)
}

func setOlder(infos []sessionInfo, older map[string]string) {
	for i := range infos {
		if root, ok := older[infos[i].ID]; ok && infos[i].Kind == "" {
			infos[i].Older, infos[i].olderRoot = true, root
		}
	}
}

func olderPage(row closedRow, infos []sessionInfo, after closedEntry, limit int) olderReply {
	at := infoIndex(infos)
	entries := slices.DeleteFunc(slices.Clone(row.Entries), func(e closedEntry) bool {
		return !slices.ContainsFunc(e.Units, func(u *closedUnit) bool { _, ok := at[u.Root.ID]; return ok })
	})
	start := 0
	if after.ID != "" {
		start = len(entries)
		if i := slices.IndexFunc(entries, func(e closedEntry) bool { return row.compare(e, after) > 0 }); i >= 0 {
			start = i
		}
	}
	end := min(start+limit, len(entries))
	out := olderReply{Sessions: []sessionInfo{}, Count: len(entries)}
	for _, e := range entries[start:end] {
		for _, u := range e.Units {
			for _, id := range u.IDs {
				if i, ok := at[id]; ok {
					out.Sessions = append(out.Sessions, infos[i])
				}
			}
		}
	}
	if end < len(entries) {
		out.Next = entries[end-1].cursor()
	}
	return out
}

func olderCount(cmd pluginsdk.CommandRun, infos []sessionInfo) int {
	n := 0
	for i := range infos {
		info := &infos[i]
		if info.Older && info.ID == info.olderRoot && !info.Hidden && !hiddenFrom(cmd, *info.record) {
			n++
		}
	}
	return n
}

func (a *app) closedIndex(workspaceID string, recs []*record, runs []graphs.RunSnapshot) closedIndex {
	f := closedFacts{Recs: recs, Now: time.Now()}
	if a.olderAfter > 0 {
		if runs == nil {
			runs = a.graphs.Runs(workspaceID)
		}
		f.Cutoff, f.Live = f.Now.Add(-a.olderAfter), liveRunIDs(runs)
	}
	return indexClosed(f)
}

func olderUnits(recs []*record, roots map[string]string, cutoff time.Time, liveRuns map[string]bool) map[string]string {
	fresh := map[string]bool{}
	for _, rec := range recs {
		if !rec.expired(cutoff) || rec.OpenCount > 0 || liveRuns[runID(*rec)] {
			fresh[roots[rec.ID]] = true
		}
	}
	out := map[string]string{}
	for id, root := range roots {
		if !fresh[root] {
			out[id] = root
		}
	}
	return out
}

func unitRoots(recs []*record, byID map[string]*record) map[string]string {
	roots := make(map[string]string, len(recs))
	var path []string
	for _, rec := range recs {
		path = path[:0]
		root := ""
		for cur := rec; ; {
			if r, ok := roots[cur.ID]; ok {
				root = r
				break
			}
			if slices.Contains(path, cur.ID) {
				root = cur.ID
				break
			}
			path = append(path, cur.ID)
			up, ok := unitParent(cur, byID)
			if !ok {
				root = cur.ID
				break
			}
			cur = up
		}
		for _, id := range path {
			roots[id] = root
		}
	}
	return roots
}

func unitParent(rec *record, byID map[string]*record) (*record, bool) {
	if up, ok := byID[rec.ParentSession]; ok && rec.ParentSession != "" {
		return up, true
	}
	if rec.GateFor == nil {
		return nil, false
	}
	up, ok := byID[rec.GateFor.Lander]
	return up, ok
}

func recordRefs(recs []record) []*record {
	out := make([]*record, len(recs))
	for i := range recs {
		out[i] = &recs[i]
	}
	return out
}

func recordsByID(recs []*record) map[string]*record {
	out := make(map[string]*record, len(recs))
	for _, rec := range recs {
		out[rec.ID] = rec
	}
	return out
}

func liveRunIDs(runs []graphs.RunSnapshot) map[string]bool {
	out := make(map[string]bool, len(runs))
	for _, r := range runs {
		out[r.ID] = true
	}
	return out
}

func (e closedEntry) cursor() string {
	return strconv.FormatInt(e.At.UnixNano(), 10) + olderCursorSep + e.ID
}

func parseOlderCursor(s string) (closedEntry, error) {
	if s == "" {
		return closedEntry{}, nil
	}
	nanos, id, ok := strings.Cut(s, olderCursorSep)
	n, err := strconv.ParseInt(nanos, 10, 64)
	if !ok || err != nil || id == "" {
		return closedEntry{}, errOlderCursor
	}
	return closedEntry{ID: id, At: time.Unix(0, n)}, nil
}

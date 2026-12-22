package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

const (
	reportTimeout = 20 * time.Second
	readWindow    = 10 * time.Minute
	maturedAfter  = 72 * time.Hour
)

var errNeverPlugin = errors.New("memory.engine was never plugin in this workspace: there is no after period to compare")

type reportArgs struct {
	In    string `json:"in"`
	Since string `json:"since"`
}

type period struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type outcomeStats struct {
	Landings            int     `json:"landings"`
	CostToLandingMedian float64 `json:"costToLandingMedian"`
	RepairedShare       float64 `json:"repairedShare"`
	Matured             int     `json:"matured"`
}

type afterUsage struct {
	Sessions           int     `json:"sessions"`
	ReadSessions       int     `json:"readSessions"`
	Reads              int     `json:"reads"`
	Searches           int     `json:"searches"`
	SearchesPerSession float64 `json:"searchesPerSession"`
	SearchHitReadShare float64 `json:"searchHitReadShare"`
	PushesPerSession   float64 `json:"pushesPerSession"`
	BlockTokensMedian  float64 `json:"blockTokensMedian"`
	Writes             int     `json:"writes"`
	DedupeHits         int     `json:"dedupeHits"`
}

type reportSide struct {
	Period       period       `json:"period"`
	Outcomes     outcomeStats `json:"outcomes"`
	Memory       any          `json:"memory,omitempty"`
	ContextBytes int64        `json:"contextBytes"`
}

type reportOut struct {
	Since  time.Time  `json:"since"`
	Before reportSide `json:"before"`
	After  reportSide `json:"after"`
}

type outcomeRow struct {
	CreatedAt     time.Time `json:"createdAt"`
	CostToLanding float64   `json:"costToLanding"`
	Landing       *struct {
		At      time.Time `json:"at"`
		Repairs []string  `json:"repairs"`
	} `json:"landing"`
}

func (a *app) reportCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnly
	}
	var args reportArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()
	if err := a.migrateEngine(ctx); err != nil {
		return nil, err
	}
	ws, err := a.resolveWorkspace(ctx, args.In)
	if err != nil {
		return nil, err
	}
	eng := a.engines()[ws.ID]
	if eng.Since == 0 {
		return nil, fmt.Errorf("%s: %w", ws.Name, errNeverPlugin)
	}
	switched, now := time.Unix(eng.Since, 0), a.now()
	to := now
	if eng.Until > eng.Since {
		to = time.Unix(eng.Until, 0)
	}
	from := switched.Add(-to.Sub(switched))
	if args.Since != "" {
		t, err := parseDay(args.Since)
		if err != nil {
			return nil, err
		}
		if !t.Before(switched) {
			return nil, fmt.Errorf("since must be before the switch to plugin (%s)", switched.Format(time.DateOnly))
		}
		from = t
	}
	rows, err := a.outcomes(ctx, ws.ID, from)
	if err != nil {
		return nil, err
	}
	entries, err := a.store.Entries(ctx, ws.ID, switched, to)
	if err != nil {
		return nil, err
	}
	out := reportOut{
		Since:  switched,
		Before: reportSide{Period: period{From: from, To: switched}, Outcomes: outcomeStatsOf(rows, from, switched, now)},
		After:  reportSide{Period: period{From: switched, To: to}, Outcomes: outcomeStatsOf(rows, switched, to, now)},
	}
	var b baseline
	if _, err := a.h.StorageGet(ctx, baselineKey, &b); err != nil {
		return nil, err
	}
	repos, err := a.reposOf(ctx, ws)
	if err != nil {
		return nil, err
	}
	if before, ok := b.sum(repos); ok {
		out.Before.Memory, out.Before.ContextBytes = before, before.MemoryBytes
	}
	used := usageOf(entries)
	out.After.Memory, out.After.ContextBytes = used, int64(used.BlockTokensMedian*charsPerTok)
	return out, nil
}

func parseDay(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation(time.DateOnly, s, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("since: want YYYY-MM-DD or an RFC 3339 time, got %q", s)
	}
	return t, nil
}

func (a *app) outcomes(ctx context.Context, workspace string, since time.Time) ([]outcomeRow, error) {
	var out struct {
		Outcomes []outcomeRow `json:"outcomes"`
	}
	if err := a.h.RunCommand(ctx, cmdid.AgentsOutcomes, workspace, map[string]string{"since": since.Format(time.RFC3339), "onlyWorkspace": workspace}, &out); err != nil {
		return nil, fmt.Errorf("read agents outcomes: %w", err)
	}
	return out.Outcomes, nil
}

func outcomeStatsOf(rows []outcomeRow, from, to, now time.Time) outcomeStats {
	var costs []float64
	var st outcomeStats
	repaired := 0
	for _, r := range rows {
		if r.Landing == nil || r.CreatedAt.Before(from) || !r.CreatedAt.Before(to) {
			continue
		}
		costs = append(costs, r.CostToLanding)
		if now.Sub(r.Landing.At) >= maturedAfter {
			st.Matured++
			if len(r.Landing.Repairs) > 0 {
				repaired++
			}
		}
	}
	st.Landings, st.CostToLandingMedian = len(costs), median(costs)
	if st.Matured > 0 {
		st.RepairedShare = float64(repaired) / float64(st.Matured)
	}
	return st
}

func usageOf(entries []Entry) afterUsage {
	var u afterUsage
	sessions, readers := map[string]bool{}, map[string]bool{}
	var blocks []float64
	pushes, searchesWithHits, hitRead := 0, 0, 0
	for i, e := range entries {
		if e.Session != "" {
			sessions[e.Session] = true
		}
		switch {
		case e.Kind == "search":
			u.Searches++
			if len(e.IDs) > 0 {
				searchesWithHits++
				if readAfter(entries[i+1:], e) {
					hitRead++
				}
			}
		case e.Kind == "push" && e.Channel == "block":
			blocks = append(blocks, float64(e.Tokens))
		case e.Kind == "push":
			pushes++
		case e.Kind == "read":
			u.Reads++
			if e.Session != "" {
				readers[e.Session] = true
			}
		case e.Kind == "write":
			u.Writes++
		case e.Kind == "dedupe":
			u.DedupeHits++
		}
	}
	u.Sessions, u.ReadSessions, u.BlockTokensMedian = len(sessions), len(readers), median(blocks)
	if u.Sessions > 0 {
		u.SearchesPerSession = float64(u.Searches) / float64(u.Sessions)
		u.PushesPerSession = float64(pushes) / float64(u.Sessions)
	}
	if searchesWithHits > 0 {
		u.SearchHitReadShare = float64(hitRead) / float64(searchesWithHits)
	}
	return u
}

func readAfter(later []Entry, search Entry) bool {
	for _, e := range later {
		if e.At.Sub(search.At) > readWindow {
			return false
		}
		if e.Kind == "read" && e.Session == search.Session && slices.ContainsFunc(e.IDs, func(id string) bool { return slices.Contains(search.IDs, id) }) {
			return true
		}
	}
	return false
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

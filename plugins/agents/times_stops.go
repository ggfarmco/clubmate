package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/agentsapi"
)

var (
	errStopsHome  = errors.New("invalid_params: only the factory plugin may set the stops of its cards")
	errStopsEntry = errors.New("invalid_params: a stop needs a unique id, a card, a runtime and a start that is not after its end")
	errStopsMany  = fmt.Errorf("invalid_params: at most %d stops in one call", agentsapi.LimitMostStops)
)

type stopsPut struct {
	workspace string
	stops     []turntimes.Stop
	done      chan error
}

func (a *app) stopsSetCommand(ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.StopsSet) (any, error) {
	if !byFactory(cmd) || cmd.Caller != "" {
		return nil, errStopsHome
	}
	if len(args.Stops) > agentsapi.LimitMostStops {
		return nil, errStopsMany
	}
	seen := map[string]bool{}
	stops := make([]turntimes.Stop, 0, len(args.Stops))
	for _, s := range args.Stops {
		if s.ID == "" || seen[s.ID] || !entryIDPattern.MatchString(s.Card) || s.Runtime == "" || s.From.IsZero() || !s.End.IsZero() && s.End.Before(s.From) {
			return nil, errStopsEntry
		}
		seen[s.ID] = true
		stops = append(stops, turntimes.Stop{
			ID: s.ID, Workspace: cmd.WorkspaceID, Card: s.Card, Number: s.Number, Part: s.Part, Title: s.Title,
			Agent: s.Runtime, Name: s.Name, From: s.From, Reset: s.Reset, End: s.End,
		})
	}
	return nil, a.times.putStops(ctx, stopsPut{workspace: cmd.WorkspaceID, stops: stops, done: make(chan error, 1)})
}

func byFactory(cmd pluginsdk.CommandRun) bool {
	return cmd.Via == factoryPlugin && !cmd.Agent
}

func (k *timesKeeper) putStops(ctx context.Context, p stopsPut) error {
	k.mu.Lock()
	k.puts = append(k.puts, p)
	k.mu.Unlock()
	k.poke()
	ctx, cancel := context.WithTimeout(ctx, timesWait)
	defer cancel()
	select {
	case err := <-p.done:
		return err
	case <-ctx.Done():
		return errTimesLate
	case <-k.a.quit:
		return errTimesStopped
	}
}

func (k *timesKeeper) stepPut() bool {
	k.mu.Lock()
	if len(k.puts) == 0 {
		k.mu.Unlock()
		return false
	}
	p := k.puts[0]
	k.puts = k.puts[1:]
	k.mu.Unlock()
	changed, err := k.store.PutStops(p.stops)
	if err == nil {
		var open []string
		for _, s := range p.stops {
			if s.End.IsZero() {
				open = append(open, s.ID)
			}
		}
		changed = changed || !slices.Equal(open, k.confirmed[p.workspace])
		k.confirmed[p.workspace] = open
	}
	if changed {
		k.moved(p.workspace)
	}
	p.done <- err
	return true
}

func (k *timesKeeper) endedStops(workspace, session string, rows []turntimes.Row, from, now time.Time) (spans []turntimes.StopSpan, live []turntimes.Row, err error) {
	if slices.ContainsFunc(k.store.Stops(workspace, session), turntimes.Stop.Lasts) {
		live = k.liveRows(now)
	}
	all := k.store.Stops("", "")
	stops := turntimes.WithLimitRows(k.store.Stops(workspace, session), rows)
	stops = slices.DeleteFunc(stops, func(s turntimes.Stop) bool { return !s.Lasts() && s.End.Before(from) })
	if workspace != "" && live == nil && len(stops) > 0 {
		live = k.liveRows(now)
	}
	var turns []turntimes.Row
	if i := slices.IndexFunc(stops, turntimes.Stop.Unplanned); i >= 0 {
		if err := k.keepRows(stops[i].From, now); err != nil {
			return nil, nil, err
		}
		for _, rows := range k.rows.rows {
			turns = append(turns, rows...)
		}
		turns = append(turns, live...)
	}
	return turntimes.ResolveStops(stops, all, turns, now, k.pending), slices.DeleteFunc(live, func(r turntimes.Row) bool { return r.Workspace != workspace }), nil
}

func (k *timesKeeper) liveRows(now time.Time) []turntimes.Row {
	for _, s := range k.store.Stops("", "") {
		if src, ok := k.source(s.Session); ok && s.Lasts() {
			k.refresh(src, now)
		}
	}
	var out []turntimes.Row
	for _, s := range k.a.allSessions() {
		if !s.working() {
			continue
		}
		if src, ok := k.source(s.snapshot().ID); ok {
			if row := k.refresh(src, now); row != nil {
				row.Workspace = src.Workspace
				out = append(out, *row)
			}
		}
	}
	return out
}

func (k *timesKeeper) pending(s turntimes.Stop) bool {
	if s.Session == "" {
		return slices.Contains(k.confirmed[s.Workspace], s.ID)
	}
	live := k.a.session(s.Session)
	if live == nil {
		return false
	}
	rec := live.snapshot()
	return !rec.closed() && rec.LimitWait.pausing()
}

func (k *timesKeeper) endStop(src timesSource, at time.Time) error {
	open, ok := k.store.OpenStop(src.ID)
	if !ok {
		return nil
	}
	b := turntimes.NewStopBook(open, true)
	b.Take(turntimes.StopEvent{At: at, Why: turntimes.WhyClosed})
	return k.saveStops(src, b.Changed())
}

func (k *timesKeeper) saveStops(src timesSource, stops []turntimes.Stop) error {
	changed, err := k.store.PutStops(stops)
	if changed {
		k.moved(src.ID, src.Workspace)
	}
	return err
}

func (k *timesKeeper) stopLogs(now time.Time) []oldLog {
	var out []oldLog
	for _, s := range k.a.allSessions() {
		rec := s.snapshot()
		info, err := os.Stat(s.log.Path())
		if err != nil || rec.Night != "" || rec.ImportedFrom != "" || now.Sub(info.ModTime()) > turntimes.Keep {
			continue
		}
		out = append(out, oldLog{id: rec.ID, stops: true})
	}
	return out
}

func (k *timesKeeper) readOldStops(src timesSource) error {
	f, err := os.Open(src.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	to := k.store.Cursor(src.ID).Off
	if mt := k.meters[src.ID]; mt != nil {
		to = mt.off
	}
	r := turntimes.NewStopReader(src.Agent)
	if err := k.eachLine(f, 0, to, r.Take); err != nil || len(r.Changed()) == 0 {
		return err
	}
	rows, err := k.store.Load(k.store.SessionFirst(src.ID), src.ID)
	if err != nil {
		return err
	}
	model := func(turn int) string {
		i := slices.IndexFunc(rows, func(r turntimes.Row) bool { return r.Turn == turn && !r.Own })
		if i < 0 {
			return ""
		}
		return rows[i].Model
	}
	return k.saveStops(src, src.stops(r.Changed(), model))
}

func (k *timesKeeper) oldOver() {
	if k.store.StopsSince().IsZero() && !k.stopsLost {
		logError("mark the stops as read", k.store.StopsRead(time.Now()))
	}
}

func (src timesSource) stops(list []turntimes.Stop, model func(turn int) string) []turntimes.Stop {
	list = slices.Clone(list)
	for i := range list {
		s := &list[i]
		s.Workspace, s.Hidden = src.Workspace, src.Hidden
		if m := model(s.Turn); m != "" {
			s.Model = m
		}
		if c := src.Card; c != nil {
			s.Card, s.Number, s.Part, s.Title = c.ID, c.Number, c.Part, c.Title
		}
	}
	return list
}

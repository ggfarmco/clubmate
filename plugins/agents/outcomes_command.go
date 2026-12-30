package main

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/repairs"
)

// outcomeBook is what the journal and the sessions that still exist tell together. A session has one set of facts in one reply.
type outcomeBook struct {
	journal outcomeJournal
	live    map[string]*session
	recs    map[string]record
	facts   map[string]sessionOutcome
	gates   map[string]*gateFor
	created map[string]time.Time
	hits    map[string]repairs.Hit
	keep    func(sessionOutcome) // stores the facts of a session that closed after its last entry
}

// outcomeFilter is the choice of the caller: which sessions the reply lists.
type outcomeFilter struct {
	workspace string
	since     time.Time
}

func (f outcomeFilter) match(workspace string, created time.Time) bool {
	return (f.workspace == "" || workspace == f.workspace) && !created.Before(f.since)
}

func (a *app) outcomesCommand(ctx context.Context, cmd pluginsdk.CommandRun, args outcomesArgs) (any, error) {
	if args.OldWorkspace != nil {
		return nil, errOutcomesWorkspaceArg
	}
	since, err := parseSince(args.Since)
	if err != nil {
		return nil, err
	}
	filter := outcomeFilter{workspace: args.OnlyWorkspace, since: since}
	agent := a.bySession(cmd)
	if agent {
		filter.workspace = cmd.WorkspaceID
	}
	b := outcomeBook{journal: a.journal(), live: map[string]*session{}, recs: map[string]record{}, facts: map[string]sessionOutcome{}, hits: map[string]repairs.Hit{}, keep: a.journalFacts}
	pending := a.refreshRepairs(b.journal.landings)
	if a.repairs != nil {
		b.hits = a.repairs.Of(b.journal.landedAt())
	}
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		if rec.isAside() || agent && rec.unlisted() && rec.ID != cmd.Caller {
			continue
		}
		b.live[rec.ID], b.recs[rec.ID] = s, rec
	}
	if agent {
		maps.DeleteFunc(b.journal.sessions, func(id string, o sessionOutcome) bool { return o.Night && id != cmd.Caller })
	}
	b.gates, b.created = b.starts()
	rows := b.rows(filter)
	trees := buildTrees(ctx, treeInput{journal: b.journal, recs: b.recs, gates: b.gates, created: b.created, match: filter.match, factsOf: b.factsOf, costOf: b.costOf, landingRow: b.landing})
	chains := handoffChains(rows)
	return outcomesResult{Outcomes: rows, Trees: trees, Arms: summarizeArms(chains, time.Now()), PromptArms: summarizePromptArms(chains, time.Now()), PromptTrees: summarizePromptTrees(trees), RepairsPending: pending}, nil
}

func (j outcomeJournal) landedAt() map[string]time.Time {
	out := map[string]time.Time{}
	for _, e := range j.landings {
		out[e.Landing.Squash] = e.At
	}
	return out
}

// built gives the last landing of each builder.
func (j outcomeJournal) built() map[string]outcomeEntry {
	out := map[string]outcomeEntry{}
	for _, e := range j.landings {
		if e.Landing.Builder != "" {
			out[e.Landing.Builder] = e
		}
	}
	return out
}

// starts gives the gate and the start of each session. The record of a session that exists wins over the journal.
func (b outcomeBook) starts() (map[string]*gateFor, map[string]time.Time) {
	gates, created := map[string]*gateFor{}, map[string]time.Time{}
	for id, o := range b.journal.sessions {
		gates[id], created[id] = o.GateFor, o.CreatedAt
	}
	for id, rec := range b.recs {
		gates[id], created[id] = rec.GateFor, rec.CreatedAt
	}
	return gates, created
}

func (b outcomeBook) factsOf(id string) (sessionOutcome, bool) {
	if o, ok := b.facts[id]; ok {
		return o, true
	}
	o, ok := b.journal.sessions[id]
	if s := b.live[id]; s != nil && !(ok && b.recs[id].closed()) {
		o, ok = s.outcome(), true
		if b.recs[id].closed() {
			b.keep(o)
		}
	}
	if ok {
		b.facts[id] = o
	}
	return o, ok
}

func (b outcomeBook) costOf(id string) float64 {
	if o, ok := b.factsOf(id); ok && (o.Cost > 0 || b.journal.costs[id] == 0) {
		return o.Cost
	}
	return b.journal.costs[id]
}

func (b outcomeBook) landing(e outcomeEntry) landingRow {
	return b.journal.landingRow(e, b.gates, b.created)
}

// rows gives the child sessions and the builders that the filter takes, the oldest first.
func (b outcomeBook) rows(filter outcomeFilter) []outcomeRow {
	builders := b.journal.built()
	rows := []outcomeRow{}
	for id := range b.listed(filter, builders) {
		o, ok := b.factsOf(id)
		if !ok {
			continue
		}
		row := outcomeRow{sessionOutcome: o}
		if !o.LastTurnEnd.IsZero() {
			row.WallSeconds = int64(o.LastTurnEnd.Sub(o.CreatedAt).Seconds())
		}
		if e, ok := builders[id]; ok {
			b.addLanding(&row, e)
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(x, y outcomeRow) int {
		return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.Session, y.Session))
	})
	return rows
}

func (b outcomeBook) listed(filter outcomeFilter, builders map[string]outcomeEntry) map[string]bool {
	ids := map[string]bool{}
	for id, rec := range b.recs {
		if rec.ParentSession != "" && rec.GateFor == nil && filter.match(rec.Workspace, rec.CreatedAt) {
			ids[id] = true
		}
	}
	for id, o := range b.journal.sessions {
		if o.Parent != "" && o.GateFor == nil && filter.match(o.Workspace, o.CreatedAt) {
			ids[id] = true
		}
	}
	for id := range builders {
		if o, ok := b.factsOf(id); ok && filter.match(o.Workspace, o.CreatedAt) {
			ids[id] = true
		}
	}
	return ids
}

// addLanding adds the landing of a builder and what it cost: the builder with the sessions it continues, reviewers and fixers.
func (b outcomeBook) addLanding(row *outcomeRow, e outcomeEntry) {
	l := b.landing(e)
	l.Repairs = append([]string{}, b.hits[l.Squash].Fixes...)
	l.RepairWeight = b.hits[l.Squash].Weight
	row.Landing = &l
	for _, r := range l.Reviewers {
		row.ReviewersCost += b.costOf(r)
	}
	chain := b.handedFrom(row.HandoffFrom)
	for _, f := range l.Fixers {
		if !chain[f] {
			row.FixersCost += b.costOf(f)
		}
	}
	row.CostToLanding = b.costOf(row.Session) + row.ReviewersCost + row.FixersCost
	for prev := range chain {
		row.CostToLanding += b.costOf(prev)
	}
}

func (b outcomeBook) handedFrom(prev string) map[string]bool {
	chain := map[string]bool{}
	for prev != "" && !chain[prev] && len(chain) < treeDepth {
		chain[prev] = true
		p, _ := b.factsOf(prev)
		prev = p.HandoffFrom
	}
	return chain
}

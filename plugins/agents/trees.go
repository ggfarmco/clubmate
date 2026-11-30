package main

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/gitrepo"
)

const treeDepth = 64

type treeRow struct {
	Root               string     `json:"root"`
	Title              string     `json:"title"`
	Sessions           int        `json:"sessions"`
	Children           int        `json:"children"`
	Cost               float64    `json:"cost"`
	Landings           int        `json:"landings"`
	MainLandings       int        `json:"mainLandings"`
	CostPerMainLanding float64    `json:"costPerMainLanding"`
	ToolCalls          int        `json:"toolCalls"`
	PromptArms         promptArms `json:"promptArms,omitempty"`
}

type treeInput struct {
	journal    outcomeJournal
	recs       map[string]record
	gates      map[string]*gateFor
	created    map[string]time.Time
	match      func(workspace string, created time.Time) bool
	factsOf    func(id string) (sessionOutcome, bool)
	costOf     func(id string) float64
	landingRow func(outcomeEntry) landingRow
}

type treeNode struct {
	parent    string
	root      string
	workspace string
	created   time.Time
}

type treeGroup struct {
	members   []string
	landings  []outcomeEntry
	reviewers map[string]bool
}

func buildTrees(ctx context.Context, in treeInput) []treeRow {
	nodes := map[string]treeNode{}
	for id, o := range in.journal.sessions {
		if o.GateFor == nil {
			nodes[id] = treeNode{parent: o.Parent, root: o.Root, workspace: o.Workspace, created: o.CreatedAt}
		}
	}
	for id, rec := range in.recs {
		if rec.GateFor == nil {
			nodes[id] = treeNode{parent: rec.ParentSession, root: rec.Root, workspace: rec.Workspace, created: rec.CreatedAt}
		}
	}
	rootOf := func(id string) string {
		for range treeDepth {
			n := nodes[id]
			if n.root != "" && n.root != id {
				return n.root
			}
			if n.parent == "" {
				break
			}
			id = n.parent
		}
		return id
	}
	groups := map[string]*treeGroup{}
	group := func(root string) *treeGroup {
		g := groups[root]
		if g == nil {
			g = &treeGroup{reviewers: map[string]bool{}}
			groups[root] = g
		}
		return g
	}
	for id := range nodes {
		g := group(rootOf(id))
		g.members = append(g.members, id)
	}
	for _, e := range in.journal.landings {
		if !in.match(e.Workspace, e.At) {
			continue
		}
		l := e.Landing
		owner := l.Lander
		if _, ok := nodes[l.Builder]; ok {
			owner = l.Builder
		}
		g := group(rootOf(owner))
		g.landings = append(g.landings, e)
		for id := range l.Costs {
			if in.gates[id] != nil {
				g.reviewers[id] = true
			}
		}
		for _, id := range in.landingRow(e).Reviewers {
			g.reviewers[id] = true
		}
	}
	branches := map[string]string{}
	isMain := func(l landingOutcome) bool {
		repo := landingRepo(l)
		def, ok := branches[repo]
		if !ok {
			if repo != "" {
				def, _ = gitrepo.DefaultBranch(ctx, repo)
			}
			branches[repo] = def
		}
		if def == "" {
			return slices.Contains(defaultBranches, l.Into)
		}
		return l.Into == def
	}
	rows := []treeRow{}
	for root, g := range groups {
		row := treeRow{Root: root, Landings: len(g.landings)}
		var matched []string
		for _, id := range g.members {
			n := nodes[id]
			if !in.match(n.workspace, n.created) {
				continue
			}
			matched = append(matched, id)
			if id != root {
				row.Children++
			}
		}
		if row.Children == 0 && row.Landings == 0 {
			continue
		}
		row.Sessions = len(matched)
		for _, id := range matched {
			row.Cost += in.costOf(id)
			if o, ok := in.factsOf(id); ok {
				row.ToolCalls += o.ToolCalls
				if row.PromptArms == nil || id == root {
					row.PromptArms = o.PromptArms
				}
			}
		}
		for id := range g.reviewers {
			row.Cost += in.costOf(id)
		}
		for _, e := range g.landings {
			if isMain(*e.Landing) {
				row.MainLandings++
			}
		}
		if row.MainLandings > 0 {
			row.CostPerMainLanding = row.Cost / float64(row.MainLandings)
		}
		if o, ok := in.factsOf(root); ok {
			row.Title = o.Title
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(x, y treeRow) int {
		return cmp.Or(nodes[x.Root].created.Compare(nodes[y.Root].created), strings.Compare(x.Root, y.Root))
	})
	return rows
}

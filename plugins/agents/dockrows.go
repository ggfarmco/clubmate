package main

import (
	"cmp"
	"fmt"
	"strconv"

	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/internal/agentsapi"
)

const (
	dockService = "service"
	dockGates   = "gates"
	dockGraphs  = "graphs"
	dockTimes   = "times"
	gatesIcon   = "checkmark.shield"
	graphsIcon  = "point.3.connected.trianglepath.dotted"
)

type gateCount struct {
	Gated   int
	Asking  int
	Trust   int
	InLine  int
	Held    int
	trusted []string
}

type gateRound struct {
	Round   int    `json:"round"`
	Label   string `json:"label"`
	Verdict string `json:"verdict"`
}

type reviewerNest struct {
	Lander  string
	Round   gateRound
	Tracked bool
	Asks    bool
	Shown   bool
	Open    bool
}

func gateCounts(rows []gateRow, queues []queueRow, reviewersAsking int) gateCount {
	c := gateCount{Gated: len(rows), Asking: reviewersAsking}
	for _, q := range queues {
		c.InLine += q.inLine()
		for _, e := range q.Entries {
			if e.State == queueAsks {
				c.Asking++
			}
		}
	}
	calls := map[string]bool{}
	for _, r := range rows {
		asking, landing := r.landingCounts()
		label := dockGateLabel(r.Name)
		c.Asking += asking
		if landing > 0 && heldPoint(r.Point) {
			c.Held += r.newCalls(calls)
		}
		if r.State == gateStateTrust {
			c.Trust++
			c.trusted = append(c.trusted, label)
		}
	}
	return c
}

func onlyOne(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return ""
}

func (c gateCount) words() string {
	switch {
	case c.Asking > 0:
		return strconv.Itoa(c.Asking) + " asking"
	case c.InLine > 0:
		return fmt.Sprintf(queueInLine, c.InLine)
	}
	return heldCount(c.Held)
}

func dockRows(service []sessionInfo, gates gateCount, defs []graphs.Definition) []agentsapi.DockRow {
	asks := 0
	for _, s := range service {
		if s.NeedsYou {
			asks++
		}
	}
	svc := countRow(dockService, "Service", serviceIcon, len(service))
	if asks > 0 {
		svc.State, svc.Attention = "asks you", true
	}
	gate := countRow(dockGates, "Land gates", gatesIcon, gates.Gated)
	switch {
	case gates.Trust > 0:
		gate.State, gate.Which, gate.Attention = strconv.Itoa(gates.Trust)+" to trust", onlyOne(gates.trusted), true
	case gates.Asking > 0:
		gate.State, gate.Attention = gates.words(), true
	default:
		gate.Detail = cmp.Or(gates.words(), gate.Detail)
	}
	gate.PhoneDetail = gate.Detail
	var waiting []string
	for _, d := range defs {
		if d.WaitsTrust {
			waiting = append(waiting, cmp.Or(d.Title, d.Name))
		}
	}
	graph := countRow(dockGraphs, "Graphs", graphsIcon, len(defs))
	if len(waiting) > 0 {
		graph.State, graph.Which, graph.Attention = strconv.Itoa(len(waiting))+" to trust", onlyOne(waiting), true
	}
	return []agentsapi.DockRow{svc, gate, graph, {ID: dockTimes, Label: timesTitle, Icon: timesIcon}}
}

func countRow(id, label, icon string, n int) agentsapi.DockRow {
	return agentsapi.DockRow{ID: id, Label: label, Icon: icon, Detail: strconv.Itoa(n), PhoneDetail: strconv.Itoa(n)}
}

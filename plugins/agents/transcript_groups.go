package main

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
)

const groupSuffix = "/actions"

var groupKindOrder = []string{"read", "search", "fetch", "execute", "edit", "delete", "move", "think", "agent", "switch_mode", "other"}

type toolGroupSummary struct {
	Count  int    `json:"count"`
	Text   string `json:"text"`
	Failed int    `json:"failed,omitempty"`
}

type toolGrouper struct {
	id    string
	alone bool
}

func (g *toolGrouper) add(id, kind string, standalone bool) string {
	alone := standalone || kind == "agent"
	if g.id == "" || alone || g.alone {
		g.id = id
	}
	g.alone = alone
	return g.id
}

func (g *toolGrouper) split() {
	g.id, g.alone = "", false
}

func groupToolCards(nodes []sdui.Node) []sdui.Node {
	var g toolGrouper
	firsts := make([]string, len(nodes))
	for i, n := range nodes {
		if n.Type != "toolCard" || n.ID == "" {
			g.split()
			continue
		}
		kind, _ := n.Props["kind"].(string)
		standalone, _ := n.Props["standalone"].(bool)
		firsts[i] = g.add(n.ID, kind, standalone)
	}
	for i := 0; i < len(nodes); {
		if firsts[i] == "" {
			i++
			continue
		}
		end := i + 1
		for end < len(nodes) && firsts[end] == firsts[i] {
			end++
		}
		for k := i; k < end; k++ {
			props := maps.Clone(nodes[k].Props)
			props["group"] = firsts[i] + groupSuffix
			if k == i && end-i > 1 {
				props["groupSummary"] = summarizeGroup(nodes[i:end])
			}
			nodes[k].Props = props
		}
		i = end
	}
	return nodes
}

func summarizeGroup(cards []sdui.Node) toolGroupSummary {
	counts := map[string]int{}
	failed := 0
	for _, c := range cards {
		kind, _ := c.Props["kind"].(string)
		if !slices.Contains(groupKindOrder, kind) {
			kind = "other"
		}
		counts[kind]++
		status, _ := c.Props["status"].(string)
		word, _ := c.Props["statusWord"].(string)
		if status == "failed" && word == "" {
			failed++
		}
	}
	kinds := slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
		return cmp.Or(counts[b]-counts[a], slices.Index(groupKindOrder, a)-slices.Index(groupKindOrder, b))
	})
	parts := make([]string, 0, len(kinds))
	for _, k := range kinds {
		parts = append(parts, kindPhrase(k, counts[k]))
	}
	return toolGroupSummary{Count: len(cards), Text: countedAs(len(cards), "action", "actions") + ": " + strings.Join(parts, ", "), Failed: failed}
}

func kindPhrase(kind string, n int) string {
	switch kind {
	case "read":
		return "read " + countedAs(n, "file", "files")
	case "search":
		return countedAs(n, "search", "searches")
	case "fetch":
		return countedAs(n, "fetch", "fetches")
	case "execute":
		return countedAs(n, "command", "commands")
	case "edit":
		return "edited " + countedAs(n, "file", "files")
	case "delete":
		return "deleted " + countedAs(n, "file", "files")
	case "move":
		return "moved " + countedAs(n, "file", "files")
	case "think":
		return countedAs(n, "thought", "thoughts")
	case "agent":
		return countedAs(n, "agent", "agents")
	case "switch_mode":
		return countedAs(n, "mode switch", "mode switches")
	}
	return countedAs(n, "other tool", "other tools")
}

func countedAs(n int, one, many string) string {
	return strconv.Itoa(n) + " " + plural(n, one, many)
}

// toolGroupsLocked names the group of each entry, by its index.
func (s *session) toolGroupsLocked() []string {
	var tools, under map[string]bool
	if slices.ContainsFunc(s.entries, func(en *entry) bool { return en.Kind == entryUser && en.Gate != nil }) {
		tools, under = map[string]bool{}, map[string]bool{}
		for _, en := range s.entries {
			if en.Kind == entryTool && !en.Hidden {
				tools[en.ID] = true
			}
		}
		for _, en := range s.entries {
			if en.Kind == entryUser && en.Gate != nil && tools[en.Gate.Call] {
				under[en.Gate.Call] = true
			}
		}
	}
	out := make([]string, len(s.entries))
	var g toolGrouper
	for i, en := range s.entries {
		switch {
		case en.Kind == entryTool && en.Hidden:
		case en.Kind == entryTool && blockShown(en):
			g.split()
		case en.Kind == entryTool:
			kind := groupKind(en.Tool["kind"])
			if en.sub != nil {
				kind = subagentKind
			}
			out[i] = g.add(en.ID, kind, false)
			if under[en.ID] || en.sub != nil && len(heldInside(en.sub)) > 0 {
				g.split()
			}
		case s.rowOfEntryLocked(en, tools):
			g.split()
		}
	}
	return out
}

func groupKind(raw json.RawMessage) string {
	if n := len(raw); n >= 2 && raw[0] == '"' && raw[n-1] == '"' {
		for _, kind := range groupKindOrder {
			if string(raw[1:n-1]) == kind {
				return kind
			}
		}
	}
	var kind string
	_ = json.Unmarshal(raw, &kind)
	return kind
}

func (s *session) rowOfEntryLocked(en *entry, tools map[string]bool) bool {
	switch en.Kind {
	case entryUser:
		return en.Gate == nil || !tools[en.Gate.Call]
	case entryAgent:
		return strings.TrimSpace(en.Text) != "" || len(en.Images) > 0
	case entryThought, entryPlan, entryNotice, entryCompaction, entryAskDoc, entryOffer:
		return true
	case entryPermission:
		_, asked := s.rec.openAsk(en.ID)
		return en.Outcome != nil || s.perms[en.ID] == nil && !asked
	case entryElicitation:
		return en.Response != nil || s.perms[en.ID] == nil
	case entryOpenItems:
		return len(en.Items) > 0 && !hasOpen(en)
	}
	return false
}

func (s *session) stampGroupsLocked() {
	groups := s.toolGroupsLocked()
	gates := map[string]int64{}
	for _, en := range s.entries {
		if en.Kind == entryUser && en.Gate != nil {
			gates[en.Gate.Call] = max(gates[en.Gate.Call], en.seq)
		}
	}
	var since, chain int64
	for i, en := range s.entries {
		en.group = groups[i]
		if en.group == "" {
			since = max(since, en.seq)
			continue
		}
		if en.group == en.ID {
			chain = since
		} else {
			chain = max(chain, since)
		}
		en.seq = max(en.seq, chain)
		since = max(en.seq, gates[en.ID])
	}
}

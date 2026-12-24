package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
)

const (
	attachRows      = 4
	attachPage      = 25
	attachMentioned = 5
	placeRows       = 5

	iconWikiPage = "doc.text"
	iconTask     = "circle"
	iconTaskDone = "checkmark.circle"
	iconTaskIdea = "lightbulb"

	taskTodo      = "Todo"
	taskIdea      = "Idea"
	taskDone      = "Done"
	placeIsWiki   = "Wiki page"
	pageDeleted   = "Page deleted"
	taskDeleted   = "Task deleted"
	backlogSilent = "The Backlog did not answer, so tasks are not listed."
	wikiSilent    = "The Wiki did not answer, so pages are not listed."
)

type attachRow struct {
	Kind  string
	Ref   string
	Label string
	State string
	Icon  string
	Why   string
	Place string
	Title string
}

type attachGroup struct {
	Kind  string
	Title string
	Note  string
	Rows  []attachRow
	Left  int
}

func taskState(n contract.Name) (word, icon string) {
	word = cmp.Or(n.State, taskTodo)
	switch {
	case n.Parked:
		return word, iconClose
	case n.Ended:
		return word, iconTaskDone
	case word == taskIdea:
		return word, iconTaskIdea
	case word == taskTodo:
		return word, iconTask
	}
	return word, iconRefRuns
}

func queryNumber(query string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(query, "#"))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func attachMatches(query string, number int, texts ...string) bool {
	if n := queryNumber(query); n != 0 {
		return n == number
	}
	text := strings.ToLower(strings.Join(texts, " "))
	return !slices.ContainsFunc(strings.Fields(strings.ToLower(query)), func(word string) bool { return !strings.Contains(text, word) })
}

func (g attachGroup) cut(more int) attachGroup {
	if limit := attachRows + more; len(g.Rows) > limit {
		g.Left = len(g.Rows) - limit
		g.Rows = g.Rows[:limit]
	}
	return g
}

func (g attachGroup) moreText() string {
	if g.Left <= attachPage {
		return fmt.Sprintf("Show %d more", g.Left)
	}
	return fmt.Sprintf("Show %d more · %d left", attachPage, g.Left)
}

func firstFree(groups []attachGroup) string {
	for _, g := range groups {
		for _, r := range g.Rows {
			if r.Why == "" {
				return r.id()
			}
		}
	}
	return "none"
}

func (r attachRow) id() string { return r.Kind + "/" + r.Ref }

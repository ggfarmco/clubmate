package main

import (
	"cmp"
	"slices"
	"strings"
)

type pullItem struct {
	Board Board
	Card  Card
}

func fairQueue(items []pullItem, take func(item pullItem, first bool) (later bool)) {
	line := slices.Clone(items)
	slices.SortStableFunc(line, func(x, y pullItem) int { return byAge(x.Card, y.Card) })
	for len(line) > 0 {
		same := slices.IndexFunc(line, func(it pullItem) bool { return it.Card.Priority != line[0].Card.Priority })
		if same < 0 {
			same = len(line)
		}
		var later []pullItem
		for _, it := range line[:same] {
			if take(it, true) {
				later = append(later, it)
			}
		}
		for _, it := range later {
			take(it, false)
		}
		line = line[same:]
	}
}

func byAge(x, y Card) int {
	return cmp.Or(cmp.Compare(y.Priority, x.Priority), x.Since.Compare(y.Since), cmp.Compare(x.Number, y.Number), strings.Compare(x.ID, y.ID))
}

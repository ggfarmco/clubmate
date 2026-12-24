package dayretro

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/texts"
)

const (
	DigestChars = 30000

	digestTitle = 120
	digestLeft  = "- %d more lines are left out: read the thread of the card\n"
	digestCards = "%d more cards are left out.\n"
)

func Digest(agent string, cards []CardDay) string {
	mine := slices.DeleteFunc(slices.Clone(cards), func(c CardDay) bool { return !c.workedOn(agent) })
	slices.SortStableFunc(mine, func(x, y CardDay) int {
		return cmp.Or(cmp.Compare(y.costOf(agent), x.costOf(agent)), cmp.Compare(y.USD, x.USD))
	})
	room, shown := DigestChars, 0
	last := fmt.Sprintf(digestCards, len(mine))
	for shown < len(mine) {
		size := utf8.RuneCountInString(mine[shown].head(agent))
		if size+len(last) > room {
			break
		}
		room -= size
		shown++
	}
	var out strings.Builder
	if left := len(mine) - shown; left > 0 {
		last = fmt.Sprintf(digestCards, left)
		room -= len(last)
	} else {
		last = ""
	}
	for _, c := range mine[:shown] {
		body := fitLines(c.lines(agent), room)
		room -= utf8.RuneCountInString(body)
		out.WriteString(c.head(agent) + body)
	}
	return out.String() + last
}

func (c CardDay) workedOn(agent string) bool {
	return slices.ContainsFunc(c.Work, func(w Work) bool { return w.Agent == agent })
}

func (c CardDay) costOf(agent string) float64 {
	usd := 0.0
	for _, w := range c.Work {
		if w.Agent == agent {
			usd += w.USD
		}
	}
	return usd
}

func (c CardDay) head(agent string) string {
	return fmt.Sprintf("## #%s %s: $%.2f, your work $%.2f\n", c.Number, texts.OneLine(c.Title, digestTitle), c.USD, c.costOf(agent))
}

func (c CardDay) lines(agent string) []string {
	var out []string
	for _, w := range c.Work {
		if w.Agent == agent {
			out = append(out, fmt.Sprintf("- Your part, %s: $%.2f\n", w.Step, w.USD))
		}
	}
	for _, s := range Signals(c) {
		if len(s.For) > 0 && !slices.Contains(s.For, agent) {
			continue
		}
		out = append(out, fmt.Sprintf("- [%s] %s\n", s.ID, strings.Join(strings.Fields(s.Text), " ")))
	}
	return out
}

func fitLines(lines []string, room int) string {
	var out strings.Builder
	for i, line := range lines {
		size, left := utf8.RuneCountInString(line), 0
		if i < len(lines)-1 {
			left = len(fmt.Sprintf(digestLeft, len(lines)))
		}
		if size+left > room {
			if more := fmt.Sprintf(digestLeft, len(lines)-i); len(more) <= room {
				out.WriteString(more)
			}
			break
		}
		out.WriteString(line)
		room -= size
	}
	return out.String()
}

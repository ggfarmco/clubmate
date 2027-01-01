package main

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/sdui"
)

const (
	whyOutOfRounds = "out of rounds"
	wordStuck      = "Stuck"
	titleBlocked   = "Blocked"
	maxTileReason  = 60
	minRouteDots   = 2
	tilePlaceLong  = "Step %d of %d"
)

var agentStopped = regexp.MustCompile(`^\S+( \S+)? stopped: `)

type routePlace struct{ At, Of int }

func (p routePlace) long() string { return fmt.Sprintf(tilePlaceLong, p.At, p.Of) }

func countedSteps(b Board) []string {
	return slices.DeleteFunc(mainRoute(b), func(id string) bool {
		s, ok := stepOf(b, id)
		return ok && endStep(b, s)
	})
}

func placeOf(b Board, c Card) (routePlace, bool) {
	route := countedSteps(b)
	at := slices.Index(route, c.Step)
	if at < 0 || len(route) < minRouteDots || closed(c.State) {
		return routePlace{}, false
	}
	return routePlace{At: at + 1, Of: len(route)}, true
}

func dotsOf(order []string, c Card) []string {
	here := slices.Index(order, c.Step)
	dots := make([]string, 0, len(order))
	for i, step := range order {
		switch {
		case c.State == stateDone || (here >= 0 && i < here):
			if c.Marks.SkippedByHand != nil && c.Marks.SkippedByHand.Gate == step {
				dots = append(dots, "skipped")
			} else {
				dots = append(dots, "done")
			}
		case i == here:
			dots = append(dots, "here")
		default:
			dots = append(dots, "ahead")
		}
	}
	return dots
}

// waits is the calm line of a tile: what the card waits for, in its own column. A card that works has none.
func (w stateWords) waits(c Card) string {
	halts := []string{stateAsksYou, stateWaitsForApproval, stateWaitsForLimit}
	switch {
	case c.State == stateDone:
		return ""
	case w.Who == "":
		return capital(w.line())
	case slices.Contains(halts, c.State), c.Landing.asksPR():
		return capital(w.Doing)
	}
	return ""
}

// stageTitle is the column that holds the step: the stage of a card in a column that does not name it.
func stageTitle(b Board, step string) string {
	s, ok := stepOf(b, step)
	i := slices.IndexFunc(b.Columns, func(c Column) bool { return c.ID == s.Column })
	if !ok || i < 0 {
		return ""
	}
	return columnTitle(b.Columns[i])
}

func columnTitle(c Column) string {
	if c.Kind == columnBlocked && c.Title == wordStuck {
		return titleBlocked
	}
	return c.Title
}

func stuckWords(why string) string { return wordStuck + keySeparator + why }

var shownWhys = []struct{ stored, shown string }{
	{whyRefusedTwice, "merge refused twice"},
	{whyLandFailed, "merge failed"},
}

func shownWhy(why string) string {
	for _, w := range shownWhys {
		if rest, ok := strings.CutPrefix(why, w.stored); ok {
			return w.shown + ": " + strings.Replace(rest, "without landing", "without merging", 1)
		}
	}
	return why
}

func tileReason(why string) string {
	why = strings.Join(strings.Fields(why), " ")
	for _, w := range shownWhys {
		if strings.HasPrefix(why, w.shown+": ") {
			return w.shown
		}
	}
	rest, failed := strings.CutPrefix(why, whyFailed)
	if failed && utf8.RuneCountInString(stuckWords(rest)) > maxTileReason {
		rest = strings.TrimPrefix(rest, agentStopped.FindString(rest))
	}
	return cmp.Or(rest, why)
}

func stepLine(b Board, c Card) string {
	name := stepNames(b, routeOrder(b))[c.Step]
	if name == "" || closed(c.State) {
		return ""
	}
	if p, ok := placeOf(b, c); ok {
		return p.long() + keySeparator + name
	}
	return name
}

func placeLine(b Board, c Card, said []string) string {
	name := stepNames(b, routeOrder(b))[c.Step]
	if name == "" || !strings.Contains(strings.Join(said, "\n"), name) {
		return stepLine(b, c)
	}
	p, ok := placeOf(b, c)
	if !ok {
		return ""
	}
	return p.long()
}

func tileSays(bc sdui.BoardCard, state string) []string {
	if bc.Ask == "" {
		return []string{bc.Title, state}
	}
	rule := bc.Rule
	if bc.Fallback != nil {
		rule = ""
	}
	if state == bc.Ask {
		state = ""
	}
	return []string{bc.Ask, bc.Title, joinRow(cmp.Or(bc.By, state), rule)}
}

func tileHelp(lines ...string) string {
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return line == "" }), "\n")
}

func expertWords(line, tone string) stateWords {
	who, doing, ok := strings.Cut(line, keySeparator)
	if !ok {
		who, doing, ok = strings.Cut(line, ": ")
	}
	if !ok {
		at := max(0, cmp.Or(strings.Index(line, " asks ")+1, strings.LastIndex(line, " ")+1)-1)
		who, doing = line[:at], strings.TrimSpace(line[at:])
	}
	return stateWords{Whole: line, Who: who, Doing: doing, Tone: tone}
}

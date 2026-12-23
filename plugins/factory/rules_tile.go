package main

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	wordStuck      = "Stuck"
	oldStuckTitle  = "Blocked"
	leadWaitsFor   = "waits for "
	leadQueuedFor  = "Queued for "
	leadQueued     = "Queued" + keySeparator
	leadBusy       = ", busy with "
	leadDid        = ", who did "
	maxTileReason  = 60
	minRouteDots   = 2
	maxRouteDots   = 8
	tilePlaceShort = "Step %d/%d"
	tilePlaceLong  = "Step %d of %d"
)

var agentStopped = regexp.MustCompile(`^\S+( \S+)? stopped: `)

type routePlace struct{ At, Of int }

func (p routePlace) short() string { return fmt.Sprintf(tilePlaceShort, p.At, p.Of) }

func (p routePlace) long() string { return fmt.Sprintf(tilePlaceLong, p.At, p.Of) }

func placeOf(b Board, c Card) (routePlace, bool) {
	route := mainRoute(b)
	at := slices.Index(route, c.Step)
	if at < 0 || len(route) < minRouteDots || closed(c.State) {
		return routePlace{}, false
	}
	return routePlace{At: at + 1, Of: len(route)}, true
}

func tilePlace(b Board, c Card) (dots []string, place string) {
	p, ok := placeOf(b, c)
	switch {
	case !ok:
		return nil, ""
	case p.Of <= maxRouteDots:
		return dotsOf(mainRoute(b), c), ""
	}
	return nil, p.short()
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

func groupNames(b Board, column string) map[string]string {
	roles := map[string]int{}
	for _, s := range b.Steps {
		if s.Column == column {
			roles[roleTitle(b, s)]++
		}
	}
	steps := stepNames(b, routeOrder(b))
	names := map[string]string{}
	for _, s := range b.Steps {
		if s.Column != column {
			continue
		}
		names[s.ID] = roleTitle(b, s)
		if roles[names[s.ID]] > 1 {
			names[s.ID] = steps[s.ID]
		}
	}
	return names
}

func columnTitle(c Column) string {
	if c.Kind == columnBlocked && c.Title == oldStuckTitle {
		return wordStuck
	}
	return c.Title
}

func stuckWords(why string) string { return wordStuck + keySeparator + why }

func tileReason(why string) string {
	why = strings.Join(strings.Fields(why), " ")
	rest, failed := strings.CutPrefix(why, whyFailed)
	if failed && utf8.RuneCountInString(stuckWords(rest)) > maxTileReason {
		rest = strings.TrimPrefix(rest, agentStopped.FindString(rest))
	}
	return cmp.Or(rest, why)
}

func tileExtra(reason, phrase string, marks []string, notes ...string) (shown []string, note string, live bool) {
	switch {
	case reason != "":
		return nil, "", false
	case phrase != "":
		return nil, phrase, true
	case len(marks) > 0:
		return marks, "", false
	}
	return nil, cmp.Or(notes...), false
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

func tileHelp(lines ...string) string {
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return line == "" }), "\n")
}

func waitsForAgentWords(name, did string, busy []string) string {
	words := func(did string) string {
		text := leadWaitsFor + name + did
		switch len(busy) {
		case 0:
			return text
		case 1:
			return text + leadBusy + busy[0]
		case 2:
			return text + leadBusy + busy[0] + " and " + busy[1]
		}
		return text + leadBusy + fmt.Sprintf("%s and %d more", busy[0], len(busy)-1)
	}
	if full := words(leadDid + did); utf8.RuneCountInString(queueWords(full)) <= maxTileReason {
		return full
	}
	return words("")
}

func queueWords(waits string) string {
	signIn, _, _ := strings.Cut(waitsForSignIn, "%")
	if rest, ok := strings.CutPrefix(waits, leadWaitsFor); ok && !strings.HasPrefix(waits, signIn) {
		return leadQueuedFor + rest
	}
	return leadQueued + waits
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

func waitsOutside(waits string) string {
	own, _, _ := strings.Cut(waits, leadBusy)
	return own
}

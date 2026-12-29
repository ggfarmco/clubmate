package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/texts"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/plural"
)

const (
	leadWaitsFor  = "waits for "
	leadQueuedFor = "Queued for "
	leadQueued    = "Queued" + keySeparator
	leadBusy      = "busy with "
	leadDid       = ", who did "
	maxNamed      = 2
)

type (
	busyAgent = councils.Busy
	busyCard  = councils.BusyCard
)

func cardAsks(c busyCard) bool { return c.State == stateAsksYou || c.State == stateWaitsForApproval }

func cardLimited(c busyCard) bool { return c.State == stateWaitsForLimit }

func askingCard(ag busyAgent) (busyCard, bool) {
	if i := slices.IndexFunc(ag.Cards, cardAsks); i >= 0 {
		return ag.Cards[i], true
	}
	return busyCard{}, false
}

func allLimited(ag busyAgent) bool {
	return len(ag.Cards) > 0 && !slices.ContainsFunc(ag.Cards, func(c busyCard) bool { return !cardLimited(c) })
}

func waitsWords(list []busyAgent) string {
	if len(list) != 1 {
		return manyWords(list, func(c busyCard) string { return "#" + c.No })
	}
	ag := list[0]
	if ag.Did == "" && len(ag.Cards) == 0 {
		return ""
	}
	lead := ag.Name + " "
	if ag.Did != "" {
		lead = leadWaitsFor + ag.Name + ", "
	}
	if len(ag.Cards) == 0 {
		return leadWaitsFor + ag.Name + leadDid + ag.Did
	}
	words := lead + agentDoes(ag, true)
	if ag.Did != "" {
		if full := leadWaitsFor + ag.Name + leadDid + ag.Did + ", " + agentDoes(ag, true); fitsTile(full) {
			return full
		}
	}
	if fitsTile(words) {
		return words
	}
	return lead + agentDoes(ag, false)
}

func fitsTile(waits string) bool { return utf8.RuneCountInString(queueWords(waits)) <= maxTileReason }

func agentDoes(ag busyAgent, boards bool) string {
	name := func(c busyCard) string {
		if boards && c.On != "" {
			return "#" + c.No + " on " + c.On
		}
		return "#" + c.No
	}
	if c, ok := askingCard(ag); ok {
		return "asks you about " + name(c)
	}
	first := ag.Cards[0]
	if allLimited(ag) {
		text := "waits for the limit with " + name(first)
		if first.Back != nil {
			text += ", back " + first.Back.In(time.Local).Format(clockLayout)
		}
		return text
	}
	if len(ag.Cards) > maxNamed {
		return fmt.Sprintf("%s%s and %d more", leadBusy, name(first), len(ag.Cards)-1)
	}
	names := make([]string, len(ag.Cards))
	for i, c := range ag.Cards {
		names[i] = name(c)
	}
	return leadBusy + strings.Join(names, " and ")
}

func manyWords(list []busyAgent, name func(busyCard) string) string {
	var asks, busy []string
	about := ""
	for _, ag := range list {
		c, ok := askingCard(ag)
		if !ok {
			busy = append(busy, ag.Name)
			continue
		}
		asks, about = append(asks, ag.Name), " about "+name(c)
	}
	switch {
	case len(list) == 0 || slices.ContainsFunc(list, func(ag busyAgent) bool { return len(ag.Cards) == 0 }):
		return ""
	case len(asks) > maxNamed:
		return fmt.Sprintf("%s ask you", plural.Count(len(asks), "agent", "agents"))
	case len(asks) == maxNamed:
		return strings.Join(asks, " and ") + " ask you"
	case len(asks) == 1 && len(busy) == 1:
		return busy[0] + " busy, " + asks[0] + " asks you" + about
	case len(asks) == 1:
		return asks[0] + " asks you" + about
	case len(busy) > maxNamed:
		return fmt.Sprintf("all %d agents busy", len(busy))
	}
	return strings.Join(busy, " and ") + " busy"
}

// peopleWords says whom a card waits for when its agent asked people.
func peopleWords(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return upperFirst(leadWaitsFor) + texts.And(names)
}

func pageWaits(list []busyAgent) string {
	another := func(busyCard) string { return "another card" }
	if len(list) != 1 {
		return manyWords(list, another)
	}
	ag := list[0]
	_, asks := askingCard(ag)
	switch {
	case ag.Did != "":
		return "for " + ag.Name + leadDid + ag.Did
	case asks:
		return ag.Name + " asks you about another card"
	case allLimited(ag):
		return ag.Name + " waits for the limit"
	}
	return ag.Name + " busy"
}

func busyOutside(busy []busyAgent) string {
	if len(busy) == 0 {
		return ""
	}
	list := councils.CloneBusy(busy)
	for i, ag := range list {
		list[i].Cards = slices.DeleteFunc(ag.Cards, func(c busyCard) bool { return c.On != "" })
		for j := range list[i].Cards {
			list[i].Cards[j].State = stateWorking
		}
	}
	if len(list) == 1 {
		if words := waitsWords(list); words != "" {
			return words
		}
		return list[0].Name + " busy"
	}
	for i := range list {
		list[i].Cards = []busyCard{{State: stateWorking}}
	}
	return waitsWords(list)
}

func queueWords(waits string) string {
	signIn, _, _ := strings.Cut(waitsForSignIn, "%")
	if rest, ok := strings.CutPrefix(waits, leadWaitsFor); ok && !strings.HasPrefix(waits, signIn) {
		return leadQueuedFor + rest
	}
	return leadQueued + waits
}

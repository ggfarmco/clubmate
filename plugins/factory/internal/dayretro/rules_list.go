package dayretro

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/texts"
	"clubmate/plugins/factory/internal/council"
)

const (
	MostTopics    = 60
	MostDiscussed = 25

	mostTitle = 60
	mostCause = 600

	titleHistory = "What the history of #%s shows"
	topicPrefix  = "t"
	numberPrefix = "#"
)

type Facts struct {
	Cards   []CardDay
	Points  []council.Point
	Signals []Signal
}

func FactsOf(cards []CardDay, points []council.Point) Facts {
	f := Facts{Cards: cards, Points: points}
	for _, c := range cards {
		f.Signals = append(f.Signals, Signals(c)...)
	}
	return f
}

func (f Facts) Empty() bool {
	return len(f.Points) == 0 && len(f.Signals) == 0
}

func (f Facts) Unnamed() []Signal {
	return slices.DeleteFunc(slices.Clone(f.Signals), func(s Signal) bool {
		return slices.ContainsFunc(f.Points, func(p council.Point) bool { return slices.Contains(p.Refs, s.ID) })
	})
}

func (f Facts) CheckTopics(given []Topic) ([]Topic, error) {
	var bad []string
	if len(given) == 0 || len(given) > MostTopics {
		bad = append(bad, fmt.Sprintf("topics: there are %d, give 1 to %d", len(given), MostTopics))
	}
	topics := make([]Topic, 0, len(given))
	named := map[string]bool{}
	for i, t := range given[:min(len(given), MostTopics)] {
		next, faults := f.topic(t, "topic "+strconv.Itoa(i+1))
		bad = append(bad, faults...)
		for _, p := range next.Points {
			named[p] = true
		}
		topics = append(topics, next)
	}
	for _, p := range f.Points {
		if !named[p.ID] {
			bad = append(bad, fmt.Sprintf("the point %s (%s) is in no topic", p.ID, p.Title))
		}
	}
	if len(bad) > 0 {
		return nil, council.Refusal(bad)
	}
	return f.ranked(topics), nil
}

func (f Facts) EachPoint() []Topic {
	topics := make([]Topic, 0, len(f.Points))
	for _, p := range f.Points {
		topics = append(topics, Topic{
			Title: texts.OneLine(p.Title, mostTitle), Cause: texts.Clip(p.Text, mostCause), Points: []string{p.ID}, Cards: f.cardsOf([]council.Point{p}, nil, nil),
		})
	}
	topics = f.ranked(topics)
	for _, c := range f.Cards {
		t := Topic{Title: fmt.Sprintf(titleHistory, c.Number), Cards: []string{c.ID}, Listed: true}
		var said []string
		for _, sig := range f.Unnamed() {
			if sig.Card == c.ID {
				t.Signals = append(t.Signals, sig.ID)
				said = append(said, texts.OneLine(sig.Text, mostCause))
			}
		}
		if len(said) == 0 || len(topics) >= MostTopics {
			continue
		}
		t.ID, t.Cause = topicPrefix+strconv.Itoa(len(topics)+1), texts.Clip(strings.Join(said, " · "), mostCause)
		topics = append(topics, t)
	}
	return topics
}

func (f Facts) topic(t Topic, where string) (Topic, []string) {
	var bad []string
	size := func(name, text string, most int) {
		if n := utf8.RuneCountInString(text); n > most {
			bad = append(bad, fmt.Sprintf("%s: %s has %d characters, the limit is %d", where, name, n, most))
		}
	}
	next := Topic{Title: strings.TrimSpace(t.Title), Cause: strings.TrimSpace(t.Cause)}
	size("title", next.Title, mostTitle)
	size("cause", next.Cause, mostCause)
	if next.Title == "" {
		bad = append(bad, where+": title is empty")
	}
	var points []council.Point
	var signals []Signal
	var cards []string
	for _, id := range t.Points {
		i := slices.IndexFunc(f.Points, func(p council.Point) bool { return p.ID == strings.TrimSpace(id) })
		if i < 0 {
			bad = append(bad, fmt.Sprintf("%s: there is no point %q", where, id))
			continue
		}
		points = append(points, f.Points[i])
	}
	for _, id := range t.Signals {
		i := slices.IndexFunc(f.Signals, func(s Signal) bool { return s.ID == strings.TrimSpace(id) })
		if i < 0 {
			bad = append(bad, fmt.Sprintf("%s: there is no signal %q", where, id))
			continue
		}
		signals = append(signals, f.Signals[i])
	}
	for _, number := range t.Cards {
		card, ok := f.numbered(number)
		if !ok {
			bad = append(bad, fmt.Sprintf("%s: %q is no card of this day", where, number))
			continue
		}
		cards = append(cards, card)
	}
	if len(t.Points) == 0 && len(t.Signals) == 0 {
		bad = append(bad, where+": it names no point and no signal")
	}
	for _, p := range points {
		next.Points = addNew(next.Points, p.ID)
	}
	for _, s := range signals {
		next.Signals = addNew(next.Signals, s.ID)
	}
	next.Cards = f.cardsOf(points, signals, cards)
	return next, bad
}

func (f Facts) cardsOf(points []council.Point, signals []Signal, cards []string) []string {
	in := map[string]bool{}
	for _, card := range cards {
		in[card] = true
	}
	for _, p := range points {
		for _, ref := range p.Refs {
			if card, ok := f.numbered(ref); ok {
				in[card] = true
			}
			if i := slices.IndexFunc(f.Signals, func(s Signal) bool { return s.ID == ref }); i >= 0 {
				in[f.Signals[i].Card] = true
			}
		}
	}
	for _, s := range signals {
		in[s.Card] = true
	}
	var out []string
	for _, c := range f.Cards {
		if in[c.ID] {
			out = append(out, c.ID)
		}
	}
	return out
}

func (f Facts) numbered(ref string) (string, bool) {
	number, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(ref), numberPrefix), ".")
	i := slices.IndexFunc(f.Cards, func(c CardDay) bool { return c.Number == number })
	if i < 0 {
		return "", false
	}
	return f.Cards[i].ID, true
}

func (f Facts) ranked(topics []Topic) []Topic {
	cost := func(t Topic) float64 {
		usd := 0.0
		for _, c := range f.Cards {
			if slices.Contains(t.Cards, c.ID) {
				usd += c.USD
			}
		}
		return usd
	}
	slices.SortStableFunc(topics, func(x, y Topic) int {
		return cmp.Or(cmp.Compare(len(y.Cards), len(x.Cards)), cmp.Compare(cost(y), cost(x)))
	})
	for i := range topics {
		topics[i].ID, topics[i].Listed = topicPrefix+strconv.Itoa(i+1), i >= MostDiscussed
	}
	return topics
}

func addNew(list []string, id string) []string {
	if slices.Contains(list, id) {
		return list
	}
	return append(list, id)
}

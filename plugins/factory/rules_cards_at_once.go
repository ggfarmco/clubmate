package main

import (
	"fmt"
	"slices"
	"strings"
)

type cardsChoice struct {
	Name    string
	Runtime string
	Cards   int
	Per     string
	Boards  []string
}

func (c cardsChoice) agent() Agent { return Agent{CardsAtOnce: c.Cards, CardsPer: c.Per} }

func (c cardsChoice) most() int { return atMost(c.agent(), len(c.Boards)) }

func (c cardsChoice) allText() string {
	in := countNoun(c.Cards, "card") + " in all"
	switch {
	case c.Cards > 1:
		return fmt.Sprintf("%s, on its %d boards together.", in, len(c.Boards))
	case len(c.Boards) == 2:
		return fmt.Sprintf("%s. While %s works on %s, cards on %s wait.", in, c.Name, c.Boards[0], c.Boards[1])
	}
	return fmt.Sprintf("%s. While %s works on one board, cards on the others wait.", in, c.Name)
}

func (c cardsChoice) eachText() string {
	c.Per = cardsPerBoard
	text, sessions := countNoun(c.Cards, "card"), c.Cards*len(c.Boards)
	switch {
	case sessions > maxCardsAtOnce:
		text += fmt.Sprintf(" on each of %d boards, but never more than %d sessions.", len(c.Boards), maxCardsAtOnce)
	case len(c.Boards) == 2:
		text += fmt.Sprintf(" on %s and %d on %s, so %d sessions can run.", c.Boards[0], c.Cards, c.Boards[1], sessions)
	default:
		text += fmt.Sprintf(" on each of %d boards, so %d sessions can run.", len(c.Boards), sessions)
	}
	return text + " The " + titleCase(c.Runtime) + " limit runs out faster."
}

func (c cardsChoice) fact() string {
	cards := countNoun(max(1, c.Cards), "card")
	switch {
	case len(c.Boards) < 2:
		return "up to " + cards
	case c.Per != cardsPerBoard:
		return cards + " on all its boards together"
	}
	return fmt.Sprintf("%s on each of its %d boards, up to %d in all", cards, len(c.Boards), c.most())
}

func (c cardsChoice) offer(list []busyAgent) (busyAgent, bool) {
	if len(list) != 1 || len(c.Boards) < 2 || c.Per == cardsPerBoard || !isAgentAddress(list[0].Agent) {
		return busyAgent{}, false
	}
	ag := list[0]
	_, asks := askingCard(ag)
	elsewhere := slices.ContainsFunc(ag.Cards, func(c busyCard) bool { return c.On != "" })
	return ag, elsewhere && !asks && !allLimited(ag)
}

func (c cardsChoice) offerText() (line, button string) {
	return fmt.Sprintf("%s takes %s at a time on all its boards together.", c.Name, countNoun(c.Cards, "card")),
		fmt.Sprintf("Let %s take %d on each board…", strings.TrimSpace(c.Name), c.Cards)
}

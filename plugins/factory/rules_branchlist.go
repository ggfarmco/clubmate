package main

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxBranchRows = 8
	maxTileBranch = 22

	reasonMark = " in a folder of its own: "
)

type stuckBranch struct {
	State, Title, Text string
}

func branchChoices(b Board, cards []Card, list BranchList, read bool) ([]string, bool) {
	own := baseOf(b)
	work := make(map[string]bool, len(cards))
	for _, c := range cards {
		if c.Branch != "" {
			work[c.Branch] = true
		}
	}
	rows := []string{own}
	add := func(name string) {
		if name != "" && len(rows) < maxBranchRows && !slices.Contains(rows, name) {
			rows = append(rows, name)
		}
	}
	for _, c := range cards {
		if c.Board != b.ID || c.Part != nil || closed(c.State) {
			continue
		}
		if base := startBase(c, b); !read || slices.Contains(list.Local, base) {
			add(base)
		}
	}
	show := !read
	for _, name := range list.Local {
		if name == own || work[name] {
			continue
		}
		show = true
		if slices.Contains(list.Origin, name) {
			add(name)
		}
	}
	return rows, show
}

func midCut(name string, limit int) string {
	n := utf8.RuneCountInString(name)
	if n <= limit {
		return name
	}
	runes := []rune(name)
	tail := (limit - 1) / 3
	return string(runes[:limit-1-tail]) + "…" + string(runes[n-tail:])
}

func moveCounts(b Board, cards []Card) (move, stay int) {
	own := baseOf(b)
	for _, c := range cards {
		switch {
		case c.Board != b.ID || c.Part != nil || closed(c.State) || landsIn(c, b) != own:
		case c.Branch != "":
			stay++
		case c.Base == "":
			move++
		}
	}
	return move, stay
}

func moveSentence(b Board, next string, cards []Card) string {
	move, stay := moveCounts(b, cards)
	var parts []string
	if move > 0 {
		parts = append(parts, countNoun(move, "card")+oneOrMany(move, " has", " have")+" no code yet and will merge into "+next+".")
	}
	if stay > 0 {
		parts = append(parts, countNoun(stay, "card")+" already "+oneOrMany(stay, "has code and still merges", "have code and still merge")+" into "+baseOf(b)+".")
	}
	if len(parts) == 0 {
		return "New cards will merge into " + next + "."
	}
	return strings.Join(parts, " ")
}

func exampleCard(cards []Card) Card {
	best := Card{Number: 1, Title: "Add a login page"}
	fresh := false
	for _, c := range cards {
		if c.Part != nil {
			continue
		}
		open := c.Branch == "" && !closed(c.State)
		if open && !fresh || open == fresh && c.Number >= best.Number {
			best, fresh = c, open
		}
	}
	return best
}

// words says why the card is stuck on its branch. With names false it leaves out the branch and the reason of git.
func (s Stuck) words(c Card, names bool) stuckBranch {
	w := stuckBranch{State: "did not start", Title: "There is no branch " + s.Branch + " on this Mac"}
	if strings.HasPrefix(s.Why, whyNotLanded) {
		w.State = "did not merge"
	}
	if !names {
		w.Title = "Its branch is not on this Mac"
	}
	switch {
	case s.Kind == stuckNotOpened:
		w.Title = "Clubmate could not open " + s.Branch
		_, reason, _ := strings.Cut(s.Why, reasonMark)
		w.Text = upperFirst(reason)
		if !names {
			w.Title, w.Text = "Clubmate could not open the branch of this card", ""
		}
		return w
	case c.Branch != "":
		w.Text = "The code of this card started from it. Bring the branch back, then press Try again."
	case c.Base != "":
		w.Text = "The card was going to merge into it. If you bring the branch back, press Try again."
	default:
		w.Text = "It is the board's branch, so other cards can stop too. Choose another one for the board, or bring it back and press Try again."
	}
	return w
}

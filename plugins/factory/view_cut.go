package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

const (
	labelAddCards  = "Add the cards"
	labelCloseEpic = "Close the epic as it is"
	labelAddCard   = "Add card"

	wordStartNow = "Start now"
	// wholeTitle is the most lines that a client takes, so a title of a card is never cut.
	wholeTitle = 50
	cutAbout   = 4
)

// cutFacts is a list of cards that waits for the user's answer, as one person sees it.
type cutFacts struct {
	Board Board
	Card  Card
	Cut   Cut
	// Names says that the person may read the names of branches.
	Names bool
}

func (a *app) cutFacts(b Board, c Card, r Request) cutFacts {
	return cutFacts{Board: b, Card: c, Cut: *r.cutNow(c, b).Cut, Names: a.seesWork()}
}

// cutRow is one card of a list as every page shows it.
type cutRow struct {
	No, When, Title, About string
	Now                    bool
}

// cutRows gives the whole list. It is the one place that says when a card starts.
func cutRows(cards []CutCard) []cutRow {
	at := make(map[string]int, len(cards))
	for i, l := range cards {
		at[l.Key] = i + 1
	}
	out := make([]cutRow, 0, len(cards))
	for i, l := range cards {
		after := afterOf(cards, i, at)
		row := cutRow{No: strconv.Itoa(i + 1), When: wordStartNow, Title: l.Title, About: cmp.Or(l.AcceptWhen, l.Text), Now: len(after) == 0}
		if !row.Now {
			row.When = "After " + strings.Join(numberRuns(after), ", ")
		}
		out = append(out, row)
	}
	return out
}

// afterOf gives the numbers of the cards that this one waits for. The last card waits for all others.
func afterOf(cards []CutCard, i int, at map[string]int) []int {
	var out []int
	if cards[i].Last {
		for j := range cards {
			if j != i {
				out = append(out, j+1)
			}
		}
		return out
	}
	for _, key := range cards[i].After {
		if n := at[key]; n > 0 && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// numberRuns writes three or more numbers in a row as one range. The numbers are sorted.
func numberRuns(numbers []int) []string {
	var out []string
	for i := 0; i < len(numbers); {
		end := i
		for end+1 < len(numbers) && numbers[end+1] == numbers[end]+1 {
			end++
		}
		if end-i >= 2 {
			out = append(out, strconv.Itoa(numbers[i])+"–"+strconv.Itoa(numbers[end]))
			i = end + 1
			continue
		}
		out = append(out, strconv.Itoa(numbers[i]))
		i++
	}
	return out
}

func startNumbers(rows []cutRow) []int {
	var out []int
	for i, r := range rows {
		if r.Now {
			out = append(out, i+1)
		}
	}
	return out
}

// epicLands says how the cards of an epic land, with the real branch. Without names it says only the way.
func epicLands(lands, branch, base string, names bool) string {
	shared := lands == landsBranch
	switch {
	case shared && names && branch != "":
		return "Shared branch · " + branch + " → " + base
	case shared && names:
		return "Shared branch → " + base
	case shared:
		return "Shared branch"
	case names:
		return "Each card in " + base
	}
	return "Each card by itself"
}

// lands reads the way to land from the list, and from the epic when its end is asked.
func (f cutFacts) lands() string {
	lands, branch, base := f.Cut.Lands, f.Cut.Branch, f.Cut.Base
	if e := f.Card.Epic; e != nil {
		lands, branch, base = e.Lands, e.Branch, e.target()
	}
	return epicLands(lands, branch, base, f.Names)
}

func (f cutFacts) question() string { return cutQuestion(f.Card, f.Cut) }

// counts says how many cards start at once and how many wait.
func (f cutFacts) counts() string {
	now := len(startNumbers(cutRows(f.Cut.Cards)))
	if now == len(f.Cut.Cards) {
		return fmt.Sprintf("%d start now", now)
	}
	return fmt.Sprintf("%d start now · %d wait", now, len(f.Cut.Cards)-now)
}

func (f cutFacts) last() string {
	if i := slices.IndexFunc(f.Cut.Cards, func(l CutCard) bool { return l.Last }); i >= 0 {
		return fmt.Sprintf("Card %d goes last", i+1)
	}
	return ""
}

func (f cutFacts) stage() string {
	if f.Cut.Next == "" {
		return ""
	}
	return "Stage 1 · " + cmp.Or(f.Cut.Name, f.Card.Title) + ". Next · " + f.Cut.Next
}

// yes is the button that approves the list and what it does.
func (f cutFacts) yes() gateYes {
	if f.addsByHand() {
		return gateYes{Button: labelCloseEpic, Icon: "checkmark", Then: "The epic ends as done. No card starts."}
	}
	out := gateYes{Button: wordApprove, Icon: "arrow.right"}
	if f.Cut.End {
		out.Button = labelAddCards
	}
	now := startNumbers(cutRows(f.Cut.Cards))
	start := "start " + oneOrMany(len(now), "card ", "cards ") + texts.And(numberRuns(now))
	if !f.Cut.End && f.Cut.Lands == landsBranch {
		out.Then = "Create the branch and " + start + "."
		return out
	}
	out.Then = upperFirst(start) + " now."
	if wait := len(f.Cut.Cards) - len(now); wait > 0 {
		out.Then += fmt.Sprintf(" The other %d %s.", wait, oneOrMany(wait, "waits", "wait"))
	}
	return out
}

// closes says that the page also offers to close the epic without these cards.
func (c *Cut) closes() bool { return c != nil && c.End && len(c.Cards) > 0 }

// addsByHand says that the page offers the form of a new card. It opens the form and answers nothing.
func (f cutFacts) addsByHand() bool { return f.Cut.End && len(f.Cut.Cards) == 0 }

// addRow opens the form of a new card on the page of the epic.
func (f cutFacts) addRow(id string) sdui.Node {
	return pageRows(id+"/addCard", sdui.Item{ID: kindEpic + ":" + f.Card.ID + "?" + queryForm + "=" + formAddCard, Label: labelAddCard, Icon: "plus"})
}

// cutView is the whole list with the way to land. The page around it has the question and the answers.
func cutView(f cutFacts) sdui.Node {
	whole := func(n sdui.Node) sdui.Node { return sdui.WithLines(n, wholeTitle) }
	nodes := []sdui.Node{section(spaced(sdui.Icon(branchesIcon), whole(sdui.StrongText(f.lands()))))}
	if f.Cut.LandsWhy != "" {
		nodes[0].Children = append(nodes[0].Children, sdui.Text(f.Cut.LandsWhy))
	}
	if stage := f.stage(); stage != "" {
		nodes = append(nodes, sdui.Text(stage))
	}
	rows := cutRows(f.Cut.Cards)
	if len(rows) == 0 {
		return sdui.WithGap(sdui.VStack(nodes...), sectionGap)
	}
	list := []sdui.Node{whole(sdui.StrongText(f.counts()))}
	if last := f.last(); last != "" {
		list = append(list, sdui.MutedText(last))
	}
	for _, r := range rows {
		when := sdui.MutedText(r.When)
		if r.Now {
			when = sdui.WithTone(sdui.Text(r.When), toneAccent)
		}
		card := []sdui.Node{spaced(sdui.StrongText(r.No), when), whole(sdui.StrongText(r.Title))}
		if r.About != "" {
			card = append(card, sdui.WithLines(sdui.MutedText(r.About), cutAbout))
		}
		list = append(list, sdui.Divider(), section(card...))
	}
	return sdui.WithGap(sdui.VStack(append(nodes, sdui.WithGap(sdui.VStack(list...), formGap))...), sectionGap)
}

// decision is the same question for Decide in Agents, which has one button that answers.
func (f cutFacts) decision() *agentsapi.DecisionEnd {
	yes := f.yes()
	out := &agentsapi.DecisionEnd{Heading: f.question(), Approve: yes.Button, Shown: f.Cut.targetMark()}
	add := func(text string) {
		if text != "" {
			out.Lines = append(out.Lines, agentsapi.DecisionLine{Text: text})
		}
	}
	add(f.lands())
	add(f.Cut.LandsWhy)
	add(f.stage())
	rows := cutRows(f.Cut.Cards)
	if len(rows) > 0 {
		add(joinRow(f.counts(), f.last()))
	}
	for _, r := range rows {
		add(joinRow(r.No, r.When, r.Title))
	}
	add(yes.Then)
	switch {
	case f.Cut.closes():
		add("To close the epic as it is, open it in Factory.")
	case f.addsByHand():
		add("To add a card, open the epic in Factory.")
	}
	return out
}

// answered names an answer to a list of cards: the label of its button, and what the phone says after the press.
func (c Cut) answered(verdict string) (label, done string) {
	switch {
	case verdict == verdictClose, verdict == verdictApprove && c.End && len(c.Cards) == 0:
		return labelCloseEpic, "Epic closed"
	case verdict == verdictApprove && c.End:
		return labelAddCards, "Cards added"
	}
	return "", ""
}

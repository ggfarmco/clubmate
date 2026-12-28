package agentsapi

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	ReturnMore = "…more"
	ReturnAll  = 2
	SendBack   = "Send back"
	SendBackTo = "Send back to"

	returnRows = 6
	optionKeys = 9
)

type ReturnList struct {
	ID      string
	Places  []DecisionStep
	Earlier []DecisionStep
	Level   int
	Picked  string
	Action  string
}

func (l ReturnList) Node() (sdui.Node, DecisionStep) {
	rows, more := ReturnRows(l.Places, l.Earlier, l.Level)
	return l.node(rows, more)
}

// LocalNode leaves the choice in the form. The caller can reveal the next
// group locally without submitting the other fields.
func (l ReturnList) LocalNode(level int) (sdui.Node, DecisionStep, string) {
	rows, more := ReturnRows(l.Places, l.Earlier, level)
	l.Action = ""
	n, picked := l.node(rows, more)
	return n, picked, more
}

func (l ReturnList) node(rows []DecisionStep, more string) (sdui.Node, DecisionStep) {
	if len(rows) == 0 {
		return sdui.Node{}, DecisionStep{}
	}
	picked := rows[max(0, slices.IndexFunc(rows, func(s DecisionStep) bool { return s.ID == l.Picked }))]
	if len(rows) == 1 && more == "" {
		lines := []sdui.Node{sdui.Text(picked.Label())}
		for line := range strings.Lines(picked.Note()) {
			lines = append(lines, sdui.MutedText(strings.TrimSpace(line)))
		}
		return sdui.WithGap(sdui.VStack(lines...), 4), picked
	}
	p := sdui.ChoiceProps{Style: "radio", FoldTyping: "Change step"}
	for i, s := range rows {
		p.Options = append(p.Options, sdui.ChoiceOption{Value: s.ID, Label: s.Label(), Description: s.Note(), On: s.ID == picked.ID, Shortcut: OptionKey(i)})
	}
	if more != "" && l.Action != "" {
		p.Options = append(p.Options, sdui.ChoiceOption{Value: ReturnMore, Label: more, Shortcut: OptionKey(len(rows)), More: true})
	}
	list := sdui.Choice(returnNode(l.ID, l.Level), p)
	if l.Action != "" {
		list = sdui.WithAction(list, l.Action)
	}
	return list, picked
}

func (l ReturnList) Of(values map[string]any) (DecisionStep, bool) {
	places := slices.Concat(l.Places, l.Earlier)
	if len(places) == 1 {
		return places[0], true
	}
	for level := l.Level; level >= 0; level-- {
		if picked, ok := values[returnNode(l.ID, level)].(string); ok {
			i := slices.IndexFunc(places, func(s DecisionStep) bool { return s.ID == picked })
			if i < 0 {
				return DecisionStep{}, false
			}
			return places[i], true
		}
	}
	return DecisionStep{}, false
}

func (l ReturnList) More(values map[string]any) bool {
	return values[returnNode(l.ID, l.Level)] == ReturnMore
}

func RunChoice(id string, runs []DecisionRun) sdui.Node {
	p := sdui.ChoiceProps{Style: "radio", FoldTyping: "Change agent"}
	for i, r := range runs {
		p.Options = append(p.Options, sdui.ChoiceOption{Value: r.Run, Label: r.Name, Description: r.Note, On: i == 0, Shortcut: OptionKey(i)})
	}
	return sdui.Choice(id, p)
}

func OptionKey(i int) string {
	if i >= optionKeys {
		return ""
	}
	return "opt+" + strconv.Itoa(i+1)
}

func returnNode(id string, level int) string { return id + "/" + strconv.Itoa(level) }

func (s DecisionStep) Label() string {
	if s.Worker == "" || s.Worker == s.Title {
		return s.Title
	}
	return s.Title + " · " + s.Worker
}

func (s DecisionStep) Note() string {
	if s.Route != "" && s.Rounds != "" {
		return s.Route + "\n" + s.Rounds
	}
	return s.Route + s.Rounds
}

func ReturnTo(places, earlier []DecisionStep, next string) (step string, level int) {
	is := func(s DecisionStep) bool { return s.ID == next }
	if next == TalkApprove || !slices.ContainsFunc(slices.Concat(places, earlier), is) {
		return "", 0
	}
	return next, ReturnLevel(places, earlier, next)
}

func ReturnLevel(places, earlier []DecisionStep, step string) int {
	is := func(s DecisionStep) bool { return s.ID == step }
	for level := range ReturnAll {
		if rows, _ := ReturnRows(places, earlier, level); slices.ContainsFunc(rows, is) {
			return level
		}
	}
	if slices.ContainsFunc(slices.Concat(places, earlier), is) {
		return ReturnAll
	}
	return 0
}

func ReturnRows(places, earlier []DecisionStep, level int) (rows []DecisionStep, more string) {
	rows = slices.Clone(places)
	word := "%d earlier steps…"
	if level > 0 || len(places) > returnRows {
		rows, word = slices.Concat(places, earlier), "Show %d more steps"
	}
	hidden := len(places) + len(earlier) - len(rows)
	if over := len(rows) - returnRows; over > 0 && level < ReturnAll {
		rows, hidden = rows[:returnRows], over
	}
	switch hidden {
	case 0:
		return rows, ""
	case 1:
		return slices.Concat(places, earlier), ""
	}
	return rows, fmt.Sprintf(word, hidden)
}

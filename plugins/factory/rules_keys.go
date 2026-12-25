package main

import (
	"slices"
	"strings"
	"unicode"
)

const (
	keyBack    = "cmd+["
	keyReturn  = "return"
	keySend    = "cmd+return"
	keyNewLine = "opt+return"
	labelBack  = "back"
	labelStop  = "cancel"
	labelClose = "close"
)

var (
	stepCombos   = []string{"j", "k", "down", "up"}
	arrowCombos  = []string{"up", "down"}
	optionCombos = []string{"opt+1", "opt+2", "opt+3", "opt+4", "opt+5", "opt+6", "opt+7", "opt+8", "opt+9"}

	comboNames = map[string]string{
		"return": "↩", "tab": "Tab", "esc": "Esc", "up": "↑", "down": "↓", "left": "←", "right": "→",
	}
	comboMarks = map[string]string{"cmd": "⌘", "shift": "⇧", "opt": "⌥", "ctrl": "⌃"}
)

type pageAction struct {
	Combos []string
	Label  string
	Nodes  []string
	Tab    string
	Held   bool
}

func press(label string, combos ...string) pageAction {
	return pageAction{Combos: combos, Label: label}
}

func held(label string, combos ...string) pageAction {
	return pageAction{Combos: combos, Label: label, Held: true}
}

func (x pageAction) on(nodes ...string) pageAction {
	x.Nodes = nodes
	return x
}

func (x pageAction) tab(item string) pageAction {
	x.Tab = item
	return x
}

func (x pageAction) words() string { return combosText(x.Combos) + " " + x.Label }

func joinActions(lists ...[]pageAction) []pageAction {
	taken := map[string]bool{}
	var out []pageAction
	for _, x := range slices.Concat(lists...) {
		x.Combos = slices.DeleteFunc(slices.Clone(x.Combos), func(combo string) bool { return taken[combo] })
		if len(x.Combos) == 0 {
			continue
		}
		for _, combo := range x.Combos {
			taken[combo] = true
		}
		out = append(out, x)
	}
	return out
}

func pressedCombos(actions []pageAction) []string {
	out := []string{}
	for _, x := range actions {
		if !x.Held {
			out = append(out, x.Combos...)
		}
	}
	return out
}

func actionHints(actions []pageAction) string {
	words := make([]string, len(actions))
	for i, x := range actions {
		words[i] = x.words()
	}
	return strings.Join(words, keySeparator)
}

func comboText(combo string) string {
	if combo == "shift+2" {
		return "@"
	}
	parts := strings.Split(combo, "+")
	name := parts[len(parts)-1]
	var out strings.Builder
	for _, mark := range parts[:len(parts)-1] {
		out.WriteString(comboMarks[mark])
	}
	if shown, ok := comboNames[name]; ok {
		name = shown
	} else {
		name = strings.Map(unicode.ToUpper, name)
	}
	return out.String() + name
}

func combosText(combos []string) string {
	first, last := comboText(combos[0]), comboText(combos[len(combos)-1])
	switch {
	case len(combos) == 1:
		return first
	case strings.HasPrefix(combos[0], "opt+") && len(combos) > 2:
		return first + "–" + strings.TrimPrefix(last, comboMarks["opt"])
	}
	return first + "/" + comboText(combos[1])
}

func viewActions(board string) []pageAction {
	view := func(label, combo, kind string) pageAction { return press(label, combo).tab(kind + ":" + board) }
	return []pageAction{view("board", "shift+b", kindBoard), view("team", "shift+t", kindTeam), view("workflow", "shift+w", kindHowto), view("journal", "shift+j", kindJournal)}
}

func newLineAction() pageAction { return held("new line", keyNewLine) }

func newCardAction() pageAction { return press("new card", "cmd+n") }

func closeActions(form string) []pageAction {
	switch form {
	case "":
		return []pageAction{press(labelBack, "esc", keyBack)}
	case formReview:
		return []pageAction{press("close the reviews", "esc"), press(labelBack, keyBack)}
	}
	return []pageAction{press(labelStop, "esc"), press(labelBack, keyBack)}
}

package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/sdui"
)

const (
	continuedText    = "Continued in a new session"
	continuedTitled  = "Continued in “%s”"
	continuedChain   = "Continued after %d handoffs"
	continuedDeleted = "The new session was deleted."
	continuedOpen    = "Open new session"
	continuedTitleAt = 48
	continuedHops    = 64
)

type handoffNext struct {
	Session string `json:"session,omitempty"`
	Text    string `json:"text"`
	State   string `json:"state,omitempty"`
	Plain   bool   `json:"plain,omitempty"`
}

func (n handoffNext) caption() string {
	if n.Session == "" || n.State == "" {
		return n.Text
	}
	return n.Text + " · " + n.State
}

func (a *app) continuedOf(rec record) *handoffNext {
	if !rec.closed() || rec.HandoffTo == "" {
		return nil
	}
	var next record
	hops := 0
	for id := rec.HandoffTo; hops < continuedHops; {
		s := a.session(id)
		if s == nil {
			return &handoffNext{Text: continuedDeleted}
		}
		next = s.snapshot()
		hops++
		if !next.closed() || next.HandoffTo == "" {
			break
		}
		id = next.HandoffTo
	}
	text := continuedText
	switch {
	case hops > 1:
		text = fmt.Sprintf(continuedChain, hops)
	case next.Title != rec.Title && strings.TrimSpace(next.Title) != "":
		text = fmt.Sprintf(continuedTitled, cutTitle(next.Title, continuedTitleAt))
	}
	return &handoffNext{Session: next.ID, Text: text, State: stateWord(next), Plain: next.closed()}
}

func stateWord(rec record) string {
	word := statusLabels[displayStatus(rec, "")]
	if word == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(word)
	return strings.ToUpper(string(r)) + word[n:]
}

func cutTitle(title string, limit int) string {
	if utf8.RuneCountInString(title) <= limit {
		return title
	}
	return string([]rune(title)[:limit-1]) + "…"
}

func continuedFooter(sid string, n handoffNext, panel bool) sdui.Node {
	caption := sdui.MutedText(n.caption())
	if n.Session == "" {
		return sdui.HStack(caption)
	}
	open := sdui.WithAction(sdui.Button(sid+"/"+handoffToNode, continuedOpen, "arrow.turn.down.right"), actOpenHandoff)
	variant := sdui.VariantPrimary
	if n.Plain {
		variant = sdui.VariantSecondary
	}
	open = sdui.WithVariant(open, variant)
	if !panel {
		open = sdui.WithShortcut(open, "cmd+return")
	}
	return sdui.HStack(caption, sdui.Spacer(), open)
}

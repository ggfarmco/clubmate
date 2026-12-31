package main

import (
	"cmp"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/hub"
)

const (
	promptStartRunes = 300
	byClubmate       = "Clubmate"
	removeNote       = "If you remove this message, the agent won’t receive it."
	unsureRemoveNote = "Sending again may create a duplicate. Remove won’t recall a sent message."
)

type promptAuthor int

const (
	authorPerson promptAuthor = iota
	authorAgent
	authorClubmate
)

// promptAuthorOf asks for the mark too: the first prompt that a person gives to agents.new is stored as relayed, with no sender.
func promptAuthorOf(q queuedPrompt) promptAuthor {
	switch {
	case q.From != "":
		return authorAgent
	case q.Relayed && strings.HasPrefix(q.Text, clubmatePromptPrefix):
		return authorClubmate
	}
	return authorPerson
}

// promptRowOf is what every client shows of a prompt that waits. The agent still gets q.Text.
func promptRowOf(q queuedPrompt, title string, unsure bool) sdui.WaitingRow {
	author := promptAuthorOf(q)
	var row sdui.WaitingRow
	words := q.Text
	start := words
	switch author {
	case authorAgent:
		row.From = cmp.Or(title, fromAnother)
		words, start = hub.Authored(q.Text)
	case authorClubmate:
		row.By = byClubmate
		if _, rest, ok := strings.Cut(q.Text, "]"); ok {
			words, start = rest, rest
		}
	}
	if v, ok := voiceHeard(q.Voice, q.Text); ok {
		words, start = v.Heard, v.Heard
	}
	row.Text = strings.TrimSpace(words)
	row.Start = texts.OneLine(start, promptStartRunes)
	row.More = row.Start != row.Text
	row.Voice = q.Voice
	if n := len(q.Attachments); n > 0 {
		row.Count = strconv.Itoa(n) + " attached"
	}
	if q.AfterTool && !q.Steering {
		row.Timing = afterToolNote
	}
	if unsure {
		row.Reason = unsureNote
		if !q.mayRun() {
			row.Reason = contract.TeamKeyRefusal(doingMessage)
		}
	}
	if author != authorPerson {
		row.Note = removeNote
		if unsure {
			row.Note = unsureRemoveNote
		}
	}
	return row
}

// olderPromptRow is the row for a client that does not know the waiting node.
func olderPromptRow(row sdui.WaitingRow, buttons []sdui.Node) sdui.Node {
	from := row.By
	if row.From != "" {
		from = "from " + row.From
	}
	text := strings.Join(nonEmpty(row.Reason, row.Timing, from, row.Text, row.Count), " · ")
	return sdui.HStack(append([]sdui.Node{sdui.MutedText(text)}, buttons...)...)
}

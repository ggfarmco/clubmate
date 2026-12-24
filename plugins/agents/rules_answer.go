package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/agentsapi"
)

const (
	answerRejected = "Not this approach"
	answerRemark   = "On %s: %s"
)

type answerFacts struct {
	Closed bool
	Card   *cardFacts
	Doc    *askDocState
	Turn   *turnFacts
}

type cardFacts struct {
	Asked     elicitation
	Response  *acp.ElicitationResponse
	At        time.Time
	By        string
	Pending   bool
	InDoc     bool
	Completed bool
}

type turnFacts struct {
	Ended     time.Time
	NextEnded time.Time
	Next      *saidPrompt
	Later     []saidPrompt
	Queued    []saidPrompt
}

type saidPrompt struct {
	At      time.Time
	Text    string
	Own     bool
	Answers bool
}

func readAnswer(f answerFacts) agentsapi.Asked {
	switch {
	case f.Card != nil:
		return f.Card.read()
	case f.Doc != nil:
		return readDocAnswer(f.Doc, f.Closed)
	case f.Turn != nil:
		return f.Turn.read(f.Closed)
	}
	return agentsapi.Asked{State: agentsapi.AskedGone}
}

func (c cardFacts) read() agentsapi.Asked {
	switch {
	case c.InDoc:
		return agentsapi.Asked{State: agentsapi.AskedMoved}
	case c.Response != nil && c.Response.Action == acp.ElicitationAccept:
		return agentsapi.Asked{State: agentsapi.AskedAnswered, By: c.By, At: c.At, Fields: cardAnswers(c.Asked, c.Response.Content)}
	case c.Response != nil:
		return agentsapi.Asked{State: agentsapi.AskedClosed}
	case c.Completed:
		return agentsapi.Asked{State: agentsapi.AskedAnswered}
	case c.Pending:
		return agentsapi.Asked{State: agentsapi.AskedOpen}
	}
	return agentsapi.Asked{State: agentsapi.AskedClosed}
}

func (t turnFacts) read(closed bool) agentsapi.Asked {
	answers := func(p saidPrompt) bool {
		return p.Answers && !p.At.Before(t.Ended) && (t.NextEnded.IsZero() || p.At.Before(t.NextEnded))
	}
	if t.Next != nil {
		if (t.Next.Own || t.Next.Answers) && !t.Next.At.Before(t.Ended) {
			return t.Next.asked()
		}
		if i := slices.IndexFunc(t.Later, answers); i >= 0 {
			return t.Later[i].asked()
		}
	}
	if closed || t.Next != nil && !slices.ContainsFunc(t.Queued, answers) {
		return agentsapi.Asked{State: agentsapi.AskedClosed}
	}
	return agentsapi.Asked{State: agentsapi.AskedOpen}
}

func (p saidPrompt) asked() agentsapi.Asked {
	return agentsapi.Asked{State: agentsapi.AskedAnswered, At: p.At, Text: p.Text}
}

func readDocAnswer(d *askDocState, closed bool) agentsapi.Asked {
	switch d.State {
	case askdoc.Answered:
		return agentsapi.Asked{State: agentsapi.AskedAnswered, At: d.ClosedAt, Text: docRemarks(d), Fields: docAnswers(d)}
	case askdoc.Dismissed:
		return agentsapi.Asked{State: agentsapi.AskedAnswered, At: d.ClosedAt, Fields: []agentsapi.AskedField{{Title: answerRejected, Other: d.Reason}}}
	case askdoc.Waiting, askdoc.Held, askdoc.Rejected:
		if !closed {
			return agentsapi.Asked{State: agentsapi.AskedOpen}
		}
	}
	return agentsapi.Asked{State: agentsapi.AskedClosed}
}

func cardAnswers(el elicitation, content map[string]any) []agentsapi.AskedField {
	var out []agentsapi.AskedField
	for _, f := range el.Fields {
		if isCustom(el.Fields, f) {
			continue
		}
		field := agentsapi.AskedField{Title: f.Title, Text: f.Description}
		if v, ok, err := fieldValue(f, content[f.Key]); err == nil && ok {
			switch x := v.(type) {
			case []string:
				for _, value := range x {
					field.Values = append(field.Values, optionLabel(f, value))
				}
			case string:
				if f.Type == fieldChoice {
					field.Values = []string{optionLabel(f, x)}
				} else {
					field.Other = x
				}
			default:
				field.Other = fmt.Sprint(x)
			}
		}
		if other, ok := content[f.Key+customSuffix].(string); ok && isChoice(f) {
			field.Other = strings.TrimSpace(other)
		}
		if len(field.Values) > 0 || field.Other != "" {
			out = append(out, field)
		}
	}
	return out
}

func docAnswers(d *askDocState) []agentsapi.AskedField {
	out := make([]agentsapi.AskedField, 0, len(d.Doc.Questions))
	for _, q := range d.Doc.Questions {
		a := d.Answers[q.ID]
		field := agentsapi.AskedField{Title: q.Header, Text: q.Text, Values: askPickLabels(q, a)}
		switch {
		case d.Skipped(q):
			field.Values = []string{askSkippedAnswer}
		case a.None:
			field.Values = []string{askNoneLabel}
		}
		field.Other = joinSaid(a.Other, a.Text, a.Note)
		out = append(out, field)
	}
	return out
}

func docRemarks(d *askDocState) string {
	var parts []string
	for _, c := range d.LiveComments() {
		label, _ := askBlockLabel(d, c.Block)
		parts = append(parts, fmt.Sprintf(answerRemark, label, c.Text))
	}
	return joinSaid(append(parts, d.DocNote)...)
}

func joinSaid(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "\n")
}

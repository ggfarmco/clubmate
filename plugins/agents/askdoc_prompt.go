package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/docrender"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/askdoc"
)

const (
	askPromptHead      = "[Clubmate] Answers to %q (%s):"
	askPromptDismissed = "[Clubmate] The user dismissed your ask doc %q (%s) and sent no answers. Reason: %q"
	askNoneAnswer      = "none of these (empty list)"
	askSkippedAnswer   = "skipped, you decide"
	askQuoteLead       = "Claude's note"
	askBlockQuoteLimit = 40
	askNoteRemoved     = "(removed)"
	askRejectedLead    = "[Clubmate] The user rejected your ask doc ‘%s’ (%s) and sent no answers. Their reason follows.\n\n"
	askPromptChanged   = "[Clubmate] The user changed answers in ask doc ‘%s’ (%s) after you got them:"
	askWaitsNote       = "[Clubmate ask doc] Your ask doc %q (%s) still waits for the user's answers; they come in a later prompt. This message is not an answer on the doc: reply to it. Then decide what the doc is: when the message settles its questions or they no longer matter, close it with agents_ask_doc withdraw; when the user went on to something else and can answer later, call agents_needs_you with state off, which keeps the doc and takes the session out of Needs you; when you cannot go on without the answers, leave it."
)

func askWaitsBlocks(s *session) []harness.ContentBlock {
	var out []harness.ContentBlock
	for _, d := range s.askWaiting() {
		if d.ChangeOf != "" {
			continue
		}
		out = append(out, harness.ContentBlock{Type: "text", Text: fmt.Sprintf(askWaitsNote, d.Title, d.Request)})
	}
	return out
}

func askAnswerPrompt(d *askDocState) string {
	lines := []string{fmt.Sprintf(askPromptHead, d.Title, d.Request)}
	for _, q := range d.Doc.Questions {
		lines = append(lines, askAnswerLines(d, q)...)
	}
	if comments := d.LiveComments(); len(comments) > 0 {
		lines = append(lines, "Comments:")
		for _, c := range comments {
			lines = append(lines, askCommentLine(d, c))
		}
	}
	if errs := askDiagramErrors(d); len(errs) > 0 {
		lines = append(lines, "Diagram errors:")
		lines = append(lines, errs...)
	}
	if d.DocNote != "" {
		lines = append(lines, "Note for the doc: "+strconv.Quote(d.DocNote))
	}
	return strings.Join(lines, "\n")
}

func askDismissPrompt(d *askDocState, reason string) string {
	return fmt.Sprintf(askPromptDismissed, d.Title, d.Request, reason)
}

func askAnswerLines(d *askDocState, q docrender.AskQuestion) []string {
	a := d.Answers[q.ID]
	line := "- " + q.ID + ": " + askAnswerText(d, q, a)
	if a.Note != "" {
		return []string{line, "  note: " + strconv.Quote(a.Note)}
	}
	return []string{line}
}

func askAnswerText(d *askDocState, q docrender.AskQuestion, a askdoc.Answer) string {
	switch {
	case d.Skipped(q):
		return askSkippedAnswer
	case q.Kind == askdoc.Free:
		return strconv.Quote(a.Text)
	case a.None:
		return askNoneAnswer
	}
	parts := askPickLabels(q, a)
	if a.Other != "" {
		parts = append(parts, askOtherPrefix+" "+strconv.Quote(a.Other))
	}
	return strings.Join(parts, ", ")
}

func askCommentLine(d *askDocState, c askdoc.Comment) string {
	b, _ := d.Block(c.Block)
	text := strconv.Quote(c.Text)
	if b.Kind == askdoc.BlockRemark {
		return fmt.Sprintf("- %s reply to %s (%s %s): %s", c.ID, c.Block, askQuoteLead, strconv.Quote(clipRunes(askBlockText(b), askBlockQuoteLimit)), text)
	}
	label, _ := askBlockLabel(d, c.Block)
	return fmt.Sprintf("- %s on %s (%s): %s", c.ID, c.Block, strings.Trim(label, "“”"), text)
}

func askBlockText(b docrender.AskBlock) string {
	if b.Quote != "" {
		return b.Quote
	}
	return b.Label
}

func askDiagramErrors(d *askDocState) []string {
	var out []string
	for _, f := range d.Doc.Figures {
		if msg := d.Mermaid[f.ID]; msg != "" {
			out = append(out, fmt.Sprintf("- %s (%s): %s", f.ID, f.Label, strings.Join(strings.Fields(msg), " ")))
		}
	}
	return out
}

func askOpenNames(left []docrender.AskQuestion) string {
	names := make([]string, 0, len(left))
	for _, q := range left {
		names = append(names, q.Header)
	}
	return strings.Join(slices.Compact(names), ", ")
}

func askRejectLead(d *askDocState) string {
	return fmt.Sprintf(askRejectedLead, d.Title, d.Request)
}

type askChangeLine struct {
	q       docrender.AskQuestion
	was     string
	now     string
	note    bool
	noteNow string
}

func askChanges(base, d *askDocState) []askChangeLine {
	var out []askChangeLine
	for _, q := range d.Doc.Questions {
		was, now := askAnswerText(base, q, base.Answers[q.ID]), askAnswerText(d, q, d.Answers[q.ID])
		noteWas, noteNow := base.Answers[q.ID].Note, d.Answers[q.ID].Note
		if was == now && noteWas == noteNow {
			continue
		}
		out = append(out, askChangeLine{q: q, was: was, now: now, note: noteWas != noteNow, noteNow: noteNow})
	}
	return out
}

func askChangedComments(base, d *askDocState) []askdoc.Comment {
	var out []askdoc.Comment
	for _, c := range d.LiveComments() {
		if !slices.ContainsFunc(base.LiveComments(), func(o askdoc.Comment) bool { return o.Block == c.Block && o.Text == c.Text }) {
			out = append(out, c)
		}
	}
	return out
}

func askChangeCount(base, d *askDocState) int {
	n := len(askChanges(base, d)) + len(askChangedComments(base, d))
	if base.DocNote != d.DocNote {
		n++
	}
	return n
}

func askChangePrompt(base, d *askDocState) string {
	lines := []string{fmt.Sprintf(askPromptChanged, d.Title, base.RootRequest())}
	for _, c := range askChanges(base, d) {
		if c.was != c.now {
			lines = append(lines, fmt.Sprintf("%d %s: %s → %s", c.q.Number, c.q.Header, c.was, c.now))
		}
		if c.note {
			lines = append(lines, fmt.Sprintf("Note on %d: %s", c.q.Number, cmp.Or(c.noteNow, askNoteRemoved)))
		}
	}
	for _, c := range askChangedComments(base, d) {
		lines = append(lines, askCommentLine(d, c))
	}
	if base.DocNote != d.DocNote {
		note := askNoteRemoved
		if d.DocNote != "" {
			note = strconv.Quote(d.DocNote)
		}
		lines = append(lines, "Note for the doc: "+note)
	}
	return strings.Join(lines, "\n")
}

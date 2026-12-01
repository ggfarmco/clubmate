package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/docrender"
	"clubmate/plugins/agents/acp"
)

const (
	askPromptHead      = "[Clubmate] Answers to %q (%s):"
	askPromptDismissed = "[Clubmate] The user dismissed your ask doc %q (%s) and sent no answers. Reason: %q"
	askNoneAnswer      = "none of these (empty list)"
	askSkippedAnswer   = "skipped, you decide"
	askQuoteLead       = "Claude's note"
	askBlockQuoteLimit = 40
	askWaitsNote       = "[Clubmate ask doc] Your ask doc %q (%s) still waits for the user's answers; they come in a later prompt. This message is not an answer to it: reply to it and keep the doc's questions open."
)

func askWaitsBlocks(s *session) []acp.ContentBlock {
	var out []acp.ContentBlock
	for _, d := range s.askWaiting() {
		out = append(out, acp.ContentBlock{Type: "text", Text: fmt.Sprintf(askWaitsNote, d.Title, d.Request)})
	}
	return out
}

func askAnswerPrompt(d *askDocState) string {
	lines := []string{fmt.Sprintf(askPromptHead, d.Title, d.Request)}
	for _, q := range d.Doc.Questions {
		lines = append(lines, askAnswerLines(d, q)...)
	}
	if comments := d.liveComments(); len(comments) > 0 {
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

func askAnswerText(d *askDocState, q docrender.AskQuestion, a askAnswer) string {
	switch {
	case d.skipped(q):
		return askSkippedAnswer
	case q.Kind == askFree:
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

func askCommentLine(d *askDocState, c askComment) string {
	b, _ := d.block(c.Block)
	text := strconv.Quote(c.Text)
	if b.Kind == askBlockRemark {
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

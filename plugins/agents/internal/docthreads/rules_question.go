package docthreads

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

// SystemText is the same for every copy of every author: another text would lose the cache that the copies of one author share.
const SystemText = `You are now a read-only copy of this session. A person reads a document that this session wrote or showed, and asks about a passage of it.
Begin with the answer itself, in words, before any use of a tool: you know this session, and the message holds the text around the passage. Be brief and use the language of the question.
Your only tools are Read, Grep and Glob. Use them only when the answer depends on a file that you have not seen, and never to read again what the message holds. You cannot change files or run commands, and nobody can answer a question of yours: when something is missing, say in the answer what it is.
Nothing that you say here starts work. When the person asks for a change, tell what you would change.`

type questionFacts struct {
	path  string
	place Place
	text  string
	// document is the version that the person saw, or empty when nobody kept it.
	document string
	// first says that this copy did not get the passage yet.
	first bool
	// changed says that the file is no longer the text that the person saw.
	changed bool
	// talk is what was said here before, for a copy that was not there.
	talk []said
}

// said is one message of the conversation.
type said struct {
	by   string
	text string
}

// questionText is the question in the words for the agent. All that differs between threads stands here and not in SystemText.
func questionText(f questionFacts) string {
	var b strings.Builder
	if f.first {
		b.WriteString("Document: " + f.path + "\n\n")
		if f.place.Quote != "" {
			b.WriteString("The person selected this passage:\n\n" + quoted(f.place.Quote) + "\n\n")
		}
		if f.place.Cut {
			b.WriteString("The passage is longer; this is its beginning.\n\n")
		}
	}
	if f.first && f.document != "" {
		b.WriteString("The text around it, as the person sees it:\n\n<document>\n" + around(f.document, f.place) + "\n</document>\n\n")
	}
	if f.first && len(f.talk) > 0 {
		b.WriteString("The conversation about this passage so far:\n\n" + talkText(f.talk) + "\n\n")
	}
	if f.changed {
		b.WriteString("The file changed after the person read it. Read it again before you speak about its present text.\n\n")
	}
	if f.first {
		b.WriteString("The question:\n\n")
	}
	if f.text == "" {
		b.WriteString("The person sent only pictures.")
	}
	b.WriteString(f.text)
	return b.String()
}

// talkText keeps the newest messages whole when the conversation is longer than its limit.
func talkText(talk []said) string {
	var parts []string
	left := maxTalk
	for _, m := range slices.Backward(talk) {
		who := "The person"
		if m.by == ByAgent {
			who = "You"
		}
		part := who + ":\n" + quoted(cmp.Or(m.text, "(only pictures)"))
		if left -= utf8.RuneCountInString(part); left < 0 && len(parts) > 0 {
			parts = append(parts, "(The beginning is left out.)")
			break
		}
		parts = append(parts, part)
	}
	slices.Reverse(parts)
	return strings.Join(parts, "\n\n")
}

// around is the part of a document that a copy needs to answer without a read of the file. The passage comes from the drawn page, so its marks
// of Markdown are gone: the longest line of it that stands in the source shows the place.
func around(document string, place Place) string {
	runes := []rune(document)
	if len(runes) <= maxAround {
		return document
	}
	at := 0
	lines := append(strings.Split(place.Before+place.Quote, "\n"), strings.Split(place.Quote, "\n")...)
	slices.SortStableFunc(lines, func(a, b string) int { return len(b) - len(a) })
	for _, line := range lines {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if i := strings.Index(document, line); i >= 0 {
			at = utf8.RuneCountInString(document[:i])
			break
		}
	}
	from := min(max(0, at-maxAround/2), len(runes)-maxAround)
	return string(runes[from : from+maxAround])
}

func quoted(text string) string {
	return "> " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n> ")
}

// trimmed keeps a place inside its limits.
func (p Place) trimmed() Place {
	quote, cut := clip(p.Quote, maxQuote)
	p.Quote, p.Cut = quote, p.Cut || cut
	if n := utf8.RuneCountInString(p.Before); n > maxNear {
		p.Before = string([]rune(p.Before)[n-maxNear:])
	}
	p.After, _ = clip(p.After, maxNear)
	return p
}

func clip(s string, limit int) (string, bool) {
	if utf8.RuneCountInString(s) <= limit {
		return s, false
	}
	return string([]rune(s)[:limit]), true
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line, _ = clip(line, maxFirst)
	return line
}

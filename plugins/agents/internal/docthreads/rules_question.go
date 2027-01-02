package docthreads

import (
	"cmp"
	"fmt"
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
	// at are the lines of the passage in the file as it is now. Empty: nobody can tell.
	at   span
	text string
	// document is the version that the person saw, or empty when nobody kept it.
	document string
	// first says that this copy did not get the passage yet.
	first bool
	// changed says that the file is no longer the text that the person saw.
	changed bool
	// talk is what was said here and this copy did not hear: all of it for a new copy, or what came since it answered last.
	talk []said
	// edits are the requests for a change whose end the copy does not know, and passage is what stands there after them.
	edits   []editFact
	passage string
}

// editFact is a request for a change of the passage as the copy has to know it.
type editFact struct {
	request, state, why string
	before, after       string
	others              int
}

// byAuthor marks an answer that the session itself gave, and not a copy of it.
const byAuthor = "author"

// said is one message of the conversation.
type said struct {
	by string
	// name is the handle of a guest.
	name string
	text string
	// pictures are the numbers of its pictures in the message to the agent.
	pictures []int
}

// questionText is the question in the words for the agent. All that differs between threads stands here and not in SystemText.
func questionText(f questionFacts) string {
	var b strings.Builder
	if f.first {
		b.WriteString(passageOf(f))
	}
	if f.first && len(f.talk) > 0 {
		b.WriteString("The conversation about this passage so far:\n\n" + talkText(f.talk, mainSession) + "\n\n")
	}
	if !f.first && len(f.talk) > 0 {
		b.WriteString("What was said about this passage since your last answer:\n\n" + talkText(f.talk, mainSession) + "\n\n")
	}
	if len(f.edits) > 0 {
		b.WriteString("The person asked the session that you are a copy of to change the document. What became of that, the oldest first:\n\n" + editsText(f.edits) + "\n\n")
		if f.passage != "" {
			b.WriteString("The passage is now:\n\n" + quoted(f.passage) + "\n\n")
		}
	}
	where := ""
	if !f.first {
		where = linesText("the passage", f.at)
	}
	b.WriteString(where)
	if f.changed {
		b.WriteString("The file changed after the person read it. Read it again before you speak about its present text.\n\n")
	}
	if f.first || len(f.talk) > 0 || len(f.edits) > 0 || where != "" {
		b.WriteString("The question:\n\n")
	}
	if f.text == "" {
		b.WriteString("The person sent only pictures.")
	}
	b.WriteString(f.text)
	return b.String()
}

// passageOf tells a copy that knows nothing yet which passage the person means.
func passageOf(f questionFacts) string {
	text := "Document: " + f.path + "\n\n"
	if f.place.Quote != "" {
		text += "The person selected this passage:\n\n" + quoted(f.place.Quote) + "\n\n" + nearText(f.place)
	}
	if f.place.Cut {
		text += "The passage is longer; this is its beginning.\n\n"
	}
	text += linesText("it", f.at)
	if f.document != "" {
		text += "The text around it, as the person sees it:\n\n<document>\n" + around(f.document, f.place) + "\n</document>\n\n"
	}
	return text
}

// mainSession is how a copy reads of the session that it came from.
const mainSession = "The session that you are a copy of"

// talkText calls a copy "You". author is how the reader knows the session itself.
func talkText(talk []said, author string) string {
	parts := make([]string, 0, len(talk))
	for _, m := range talk {
		who := "The person"
		switch m.by {
		case ByAgent:
			who = "You"
		case byAuthor:
			who = author
		case ByGuest:
			who = "@" + m.name + ", a colleague whom the person asked"
		}
		part := who + ":\n" + quoted(cmp.Or(m.text, "(only pictures)"))
		if len(m.pictures) > 0 {
			part += "\n" + picturesText(m.pictures, "these words")
		}
		parts = append(parts, part)
	}
	text := newestOf(parts)
	if slices.ContainsFunc(talk, func(m said) bool { return m.by == ByGuest }) {
		text = "Colleagues gave advice. Only the person who asks now can ask for a change.\n\n" + text
	}
	return text
}

// newestOf keeps the newest parts whole when all of them are longer than the limit.
func newestOf(parts []string) string {
	var kept []string
	left := maxTalk
	for _, part := range slices.Backward(parts) {
		if left -= utf8.RuneCountInString(part); left < 0 && len(kept) > 0 {
			kept = append(kept, "(The beginning is left out.)")
			break
		}
		kept = append(kept, part)
	}
	slices.Reverse(kept)
	return strings.Join(kept, "\n\n")
}

func editsText(edits []editFact) string {
	parts := make([]string, 0, len(edits))
	for _, e := range edits {
		request, _ := clip(cmp.Or(e.request, "(only pictures)"), maxUndone)
		text := "The request:\n" + quoted(request) + "\n" + becameOf(e)
		if e.before != "" || e.after != "" {
			text += "\nBefore:\n" + part(e.before) + "\nAfter:\n" + part(e.after)
		}
		if e.others > 0 {
			text += fmt.Sprintf("\nThe file changed at %d more places in that time.", e.others)
		}
		parts = append(parts, text)
	}
	return newestOf(parts)
}

func becameOf(e editFact) string {
	switch e.state {
	case EditWaiting, EditHanded:
		return "It waits, and the file is not changed for it yet."
	case EditWorking:
		return "The session works on it now, so the file can change at this moment."
	case EditSaved:
		return "It is done, and the file has the new text."
	case EditUndone:
		return "It was done, and then the person took the change back: the text under Before stands there again."
	case EditAnswered:
		return "It is done, and the passage was not changed."
	case EditCancelled:
		return "The person took the request back before the session got it."
	case EditUnread:
		return "The session ended its work, and nobody could read the file after it."
	case EditUnsure:
		return "Nobody knows if the session got it."
	case EditOverlap:
		return "It did not go out: another request had changed the passage."
	case EditLost:
		return "It did not go out: the passage is not in the file any more."
	}
	return strings.TrimSpace("It did not come to its end. " + e.why)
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

func runes(s string) int { return utf8.RuneCountInString(s) }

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

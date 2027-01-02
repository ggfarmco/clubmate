package docthreads

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

// requestFacts is a press on Fix this, or what else the author has to do in a document.
type requestFacts struct {
	id    string
	path  string
	place Place
	// at are its lines in the file as it is now. Empty: nobody can tell.
	at   span
	text string
	// talk is what was said under the passage before.
	talk []said
	// undone are the changes that a person took back and that the author did not hear of.
	undone []undoneEdit
	// repeat says that the author may have seen this request before.
	repeat bool
	// pictures are the numbers of those that came with the words of the request, when there are others too.
	pictures []int
}

// undoneEdit is a passage as the author left it and as it is again.
type undoneEdit struct{ after, before string }

const maxUndone = 1000

// requestText is the whole message to the author. A session loads the tools of Clubmate when it needs them, so the text names the last step
// and how to get its tool.
func requestText(f requestFacts) string {
	var b strings.Builder
	b.WriteString(headText(f.id, "A person reads a document of yours and asks for a change of one passage.", f.undone, f.path))
	b.WriteString(passageText(f.place, f.at, f.talk))
	if f.repeat {
		b.WriteString("This request may have reached you before, and that work may have stopped in the middle. Look at the file first: do not make a change a second time that is already there, and finish what is missing.\n\n")
	}
	b.WriteString("The request:\n\n" + wordsText(f.text))
	if len(f.pictures) > 0 {
		b.WriteString("\n\n" + picturesText(f.pictures, "the request"))
	}
	b.WriteString(`

How to do it:
1. Read the passage in the file again before you edit: the file may have changed.
2. Change only what the request asks for, in this file. When the right answer is words, change nothing.
3. ` + lastStep(f.id, "one or two sentences"))
	return b.String()
}

// notedPassage is a passage with the notes that a person wrote about it.
type notedPassage struct {
	place Place
	at    span
	// isFound says that at is where the passage stands now. Without it the author must not look for the same words: they can be another passage.
	isFound bool
	talk    []said
	notes   []noteFacts
}

// noteFacts is one note, with the numbers of its pictures in the whole message.
type noteFacts struct {
	text     string
	pictures []int
}

const notFoundText = `Clubmate cannot tell where this passage is in the file now: it changed, or the same words stand at another place too. Change nothing in the file for the notes on this passage, also where you find the same words. Say in your answer that the place changed and that the person has to select it again.`

// notesText is the message to the author with all notes that a person sent with one press.
func notesText(id, path string, undone []undoneEdit, passages []notedPassage) string {
	var b strings.Builder
	b.WriteString(headText(id, "A person read a document of yours and sends you the notes that they wrote about it.", undone, path))
	for i, p := range passages {
		fmt.Fprintf(&b, "--- Passage %d of %d ---\n\n%s", i+1, len(passages), passageText(p.place, p.at, p.talk))
		if !p.isFound && p.place.Quote != "" {
			b.WriteString(notFoundText + "\n\n")
		}
		for _, n := range p.notes {
			b.WriteString("The note:\n\n" + wordsText(n.text) + "\n\n")
			if len(n.pictures) > 0 {
				b.WriteString(picturesText(n.pictures, "this note") + "\n\n")
			}
		}
	}
	b.WriteString(`How to do it:
1. Read each passage in the file again before you edit: the file may have changed.
2. Do what the notes ask for, in this file, and change nothing else. When the right answer to a note is words, change nothing for it. Change nothing for a passage that Clubmate cannot find.
3. ` + lastStep(id, "one or two sentences for each note"))
	return b.String()
}

// picturesText says what some pictures of the message belong to.
func picturesText(numbers []int, owner string) string {
	words := make([]string, 0, len(numbers))
	for _, n := range numbers {
		words = append(words, strconv.Itoa(n))
	}
	if len(words) == 1 {
		return "Picture " + words[0] + " of this message belongs to " + owner + "."
	}
	return "Pictures " + strings.Join(words, ", ") + " of this message belong to " + owner + "."
}

func headText(id, why string, undone []undoneEdit, path string) string {
	text := "[Clubmate document request " + id + "]\n" + why + " Work on it now; then go on with what you did before, if you were at work.\n\n"
	if len(undone) > 0 {
		text += "Before this, the person took back changes of yours in this document. Do not bring them back:\n\n" + undoneText(undone) + "\n\n"
	}
	return text + "Document: " + path + "\n\n"
}

func passageText(place Place, at span, talk []said) string {
	text := ""
	if place.Quote != "" {
		text += "The passage, as the page shows it (without the marks of Markdown):\n\n" + quoted(place.Quote) + "\n\n" + nearText(place)
	}
	if place.Cut {
		text += "The passage is longer; this is its beginning.\n\n"
	}
	text += linesText("it", at)
	if len(talk) > 0 {
		text += "What was said about the passage so far. \"You\" is a read-only copy of this session, so you do not remember it:\n\n" + talkText(talk, "You, in this session") + "\n\n"
	}
	return text
}

// linesText says where a passage stands in the file now, or nothing when nobody can tell.
func linesText(passage string, at span) string {
	switch {
	case at.to == at.from+1:
		return fmt.Sprintf("In the file %s is now line %d.\n\n", passage, at.to)
	case at.to > at.from:
		return fmt.Sprintf("In the file %s is now lines %d to %d.\n\n", passage, at.from+1, at.to)
	}
	return ""
}

// nearText tells which one a word is that stands in the document more than once. A passage that is a whole paragraph has no words beside it.
func nearText(place Place) string {
	text := ""
	if before := strings.TrimSpace(place.Before); before != "" {
		text += "The words right before it:\n\n" + quoted(before) + "\n\n"
	}
	if after := strings.TrimSpace(place.After); after != "" {
		text += "The words right after it:\n\n" + quoted(after) + "\n\n"
	}
	return text
}

func wordsText(text string) string { return cmp.Or(text, "The person sent only pictures.") }

func lastStep(id, length string) string {
	return fmt.Sprintf(`Right after the last edit, or at once when you change nothing, call the tool agents_document_done with {"request": %q, "text": "<your answer>"}. If the tool is not loaded, load it with ToolSearch first. The person reads only this text, under the passage, and does not see this chat: %s, in the language of the request. Without the call the person waits.`, id, length)
}

func undoneText(undone []undoneEdit) string {
	parts := make([]string, 0, len(undone))
	for _, u := range undone {
		parts = append(parts, "Your text:\n"+part(u.after)+"\nThe text that is there again:\n"+part(u.before))
	}
	return strings.Join(parts, "\n\n")
}

// part is one side of a change, short enough to name it.
func part(text string) string {
	if strings.TrimSpace(text) == "" {
		return "> (nothing)"
	}
	short, cut := clip(text, maxUndone)
	if cut {
		short += " …"
	}
	return quoted(short)
}

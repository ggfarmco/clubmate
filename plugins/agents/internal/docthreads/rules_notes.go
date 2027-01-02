package docthreads

import "slices"

// shared are the messages that another reader than their person may know of: the copy, the author and the counts. It leaves private notes out.
func shared(messages []Message) []Message {
	return slices.DeleteFunc(slices.Clone(messages), func(m Message) bool { return m.Note == NotePrivate })
}

// picturesTo are the sums of the pictures that go with a request: its own, and those that the person showed before it.
func (t *Thread) picturesTo(message string) []string {
	i := slices.IndexFunc(t.Messages, func(m Message) bool { return m.ID == message })
	return picturesOf(t.Messages[:i+1], maxPictures)
}

// picturesOf are the sums of what the person and their guests showed in these messages, each once and in their order. Over the limit the newest stay.
func picturesOf(messages []Message, limit int) []string {
	var sums []string
	for _, m := range slices.Backward(shared(messages)) {
		for _, p := range slices.Backward(m.Pictures) {
			if m.By != ByAgent && len(sums) < limit && !slices.Contains(sums, p.Sum) {
				sums = append(sums, p.Sum)
			}
		}
	}
	slices.Reverse(sums)
	return sums
}

// numbersOf are the places of the pictures of a message of a person among those of the whole message to the agent, counted from one.
func numbersOf(m Message, sums []string) []int {
	var out []int
	for _, p := range m.Pictures {
		if i := slices.Index(sums, p.Sum); i >= 0 && m.By != ByAgent {
			out = append(out, i+1)
		}
	}
	return out
}

// unsent says that the author did not get a note and is not about to. The batches decide it, and the mark of the message only follows them.
func unsent(n NoteRef, batches []Batch) bool {
	return !slices.ContainsFunc(batches, func(b Batch) bool { return b.holds() && slices.Contains(b.Notes, n) })
}

// holds says that the notes of a batch are sent or on their way. The notes of a batch that never reached the author are free again. A batch
// with no right or with an unsure end can still be in the session, so its notes are free only after Cancel.
func (b *Batch) holds() bool {
	switch b.State {
	case EditCancelled, EditClosed:
		return false
	case EditFailed, EditStopped:
		return !b.SentAt.IsZero()
	}
	return true
}

// remark makes the marks of the notes say what the batches say.
func (t *Thread) remark(batches []Batch) bool {
	changed := false
	for i := range t.Messages {
		m := &t.Messages[i]
		if m.Note == "" {
			continue
		}
		note := NoteSent
		if unsent(NoteRef{t.ID, m.ID}, batches) {
			note = NotePrivate
		}
		changed = changed || m.Note != note
		m.Note = note
	}
	return changed
}

// mayNote is the rule of a question without an author: a note needs nobody who answers.
func mayNote(state, text string, pictures int) string {
	return mayAsk(askFacts{author: true, copies: true, state: state, text: runes(text), pictures: pictures})
}

// batchActs are the buttons of a batch. After a turn that failed the author has the notes, so the way on is in its session.
func batchActs(b *Batch, waits string) []string {
	switch {
	case !b.holds():
		return nil
	case b.State == EditFailed, b.State == EditStopped:
		return []string{ActOpen}
	}
	return slices.DeleteFunc(actsOf(b.State, waits), func(act string) bool { return act != ActCancel && act != ActOpen })
}

const (
	whyNoteGone     = "A note was deleted before it went out. The others are not sent."
	wordsNoNotes    = "There are no unsent notes here."
	wordsNotesMoved = "A note changed on another device. Look at your notes and send again."
	wordsNotesAgent = "Notes cannot go to the agent of this author. Write in its session."
	wordsReviewed   = "This document has too many parts to keep what you read."
)

package docthreads

import (
	"context"
	"slices"
	"time"
)

// NotesView is what a person has written for themselves and not sent yet, and who would get it.
type NotesView struct {
	Count    int        `json:"count"`
	Items    []NoteView `json:"items,omitempty"`
	Session  string     `json:"session,omitempty"`
	Title    string     `json:"title,omitempty"`
	Pictures int        `json:"pictures,omitempty"`
	// Refusal is what Send N notes would get now.
	Refusal *RefusalView `json:"refusal,omitempty"`
	// Batch is the last press on Send N notes, until the author answered it.
	Batch *BatchView `json:"batch,omitempty"`
}

type NoteView struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}

// BatchView is notes on their way, or why they did not arrive. Its state and words are those of an edit, and cancelEdit takes its id.
type BatchView struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Count int    `json:"count"`
	// Items are the ids of its notes.
	Items     []string  `json:"items"`
	Session   string    `json:"session"`
	Waits     string    `json:"waits,omitempty"`
	Words     string    `json:"words,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
	Activity  string    `json:"activity,omitempty"`
	Acts      []string  `json:"acts,omitempty"`
}

// ReviewedView is the version that the person marked as read.
type ReviewedView struct {
	Sum    string    `json:"sum"`
	At     time.Time `json:"at"`
	Blocks []string  `json:"blocks,omitempty"`
}

// notesView has the notes in the threads of one person on one document. It is nil when there is nothing to say.
func (s *Service) notesView(ctx context.Context, workspace, path string, threads []*live) (*NotesView, error) {
	batches, notes := s.allBatches(workspace), s.notesIn(threads)
	v := &NotesView{}
	for _, n := range notes {
		if unsent(n.ref, batches) {
			v.Items = append(v.Items, NoteView{ID: n.message.ID, Digest: n.message.Digest})
			v.Pictures += len(n.message.Pictures)
		}
	}
	v.Count, v.Batch = len(v.Items), s.batchView(lastBatch(notes, batches))
	if v.Count == 0 {
		if v.Batch == nil {
			return nil, nil
		}
		return v, nil
	}
	to, err := s.addressee(ctx, workspace, path)
	if err != nil {
		return nil, err
	}
	v.Session, v.Title = to.session, to.title
	if to.refused != nil {
		v.Refusal = &RefusalView{Code: to.refused.Code, Words: to.refused.Error()}
	}
	return v, nil
}

// lastBatch is the newest batch with one of these notes.
func lastBatch(notes []keptNote, batches []Batch) *Batch {
	var last *Batch
	for i := range batches {
		b := &batches[i]
		has := slices.ContainsFunc(notes, func(n keptNote) bool { return slices.Contains(b.Notes, n.ref) })
		if has && (last == nil || b.At.After(last.At)) {
			last = b
		}
	}
	return last
}

func (s *Service) batchView(b *Batch) *BatchView {
	if b == nil || b.State == EditAnswered || b.State == EditCancelled && b.Why == "" {
		return nil
	}
	v := &BatchView{ID: b.ID, State: b.State, Count: len(b.Notes), Session: b.Session, Words: b.Why, StartedAt: b.SentAt, EndedAt: b.EndedAt}
	for _, n := range b.Notes {
		v.Items = append(v.Items, n.Message)
	}
	if holdsLine(b.State) {
		now := s.waitOf(b.Workspace, b.Work)
		v.Waits, v.Words, v.Activity = now.why, now.words, now.activity
	}
	v.Acts = batchActs(b, v.Waits)
	return v
}

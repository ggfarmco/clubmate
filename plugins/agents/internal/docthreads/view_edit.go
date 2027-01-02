package docthreads

import (
	"cmp"
	"time"
)

// EditView is the last request of a thread for the person who made it. Acts are its buttons, in their order.
type EditView struct {
	ID        string    `json:"id"`
	Message   string    `json:"message"`
	State     string    `json:"state"`
	Waits     string    `json:"waits,omitempty"`
	Words     string    `json:"words,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
	Activity  string    `json:"activity,omitempty"`
	Before    *SideView `json:"before,omitempty"`
	After     *SideView `json:"after,omitempty"`
	// Removed says that After has no text: the passage is gone from the document.
	Removed bool       `json:"removed,omitempty"`
	Moved   bool       `json:"moved,omitempty"`
	Others  int        `json:"others,omitempty"`
	Clash   *ClashView `json:"clash,omitempty"`
	Rival   *RivalView `json:"rival,omitempty"`
	Acts    []string   `json:"acts,omitempty"`
}

// SideView is the passage before or after the work.
type SideView struct {
	Text string `json:"text"`
	HTML string `json:"html,omitempty"`
	Cut  bool   `json:"cut,omitempty"`
}

// ClashView is the text of today where an undo met a later change.
type ClashView struct {
	Now string `json:"now"`
}

// RivalView is the request that changed the same passage. It has no words when another person made it.
type RivalView struct {
	Text string `json:"text,omitempty"`
}

const maxSide = 20_000

func sideView(text, html string) *SideView {
	v := &SideView{HTML: html}
	if v.Text, v.Cut = clip(text, maxSide); v.Cut {
		v.HTML = ""
	}
	return v
}

// lastEdit is the one that the thread shows: a request that was cancelled, taken back or tried again leaves the place to another one. An
// answer in words does too, when an earlier change still waits for the person: the answer is a message of the thread.
func (t *Thread) lastEdit() *Edit {
	var words *Edit
	for i := len(t.Edits) - 1; i >= 0; i-- {
		e := &t.Edits[i]
		switch {
		case e.State == EditCancelled || e.State == EditUndone || t.gaveWay(e.ID):
		case e.State == EditAnswered:
			words = cmp.Or(words, e)
		case words == nil || e.pending():
			return e
		case !e.Accepted.IsZero():
			return words
		}
	}
	return words
}

// shownEdit is the last edit, or a newer one that the person took back: the answer of the author still says that the file changed. It does not
// hide an earlier change that waits for the person.
func (t *Thread) shownEdit() *Edit {
	last := t.lastEdit()
	if last != nil && last.pending() {
		return last
	}
	for i := len(t.Edits) - 1; i >= 0; i-- {
		if e := &t.Edits[i]; e.State == EditUndone || last != nil && e.ID == last.ID {
			return e
		}
	}
	return last
}

// pending says that the document has a change of this request that the person did not look at.
func (e *Edit) pending() bool {
	return e.Accepted.IsZero() && len(e.Own) > 0 && (e.State == EditSaved || retriable(e.State))
}

// editView is the edit that a thread shows. fix is what another request would get.
func (s *Service) editView(l *live, t *Thread, fix string) *EditView {
	e := t.shownEdit()
	if e == nil {
		return nil
	}
	v := &EditView{ID: e.ID, Message: e.Message, State: e.State, Words: e.Why, StartedAt: e.SentAt, EndedAt: e.EndedAt, Moved: e.Moved, Others: e.Others}
	if holdsLine(e.State) {
		now := s.waitOf(t.Workspace, e.Work)
		v.Waits, v.Words, v.Activity = now.why, now.words, now.activity
	}
	v.Acts, v.Rival = pressesOf(s.pressFacts(t, e, v.Waits, fix)), s.rivalView(t, e)
	if len(e.Own) == 0 || e.State == EditUndone {
		return v
	}
	both, err := s.sidesFor(l, t, *e)
	if err != nil {
		s.ports.Log("read a change of a document", err)
		return v
	}
	v.Before, v.After, v.Removed = sideView(both.before, both.beforeHTML), sideView(both.after, both.afterHTML), both.after == ""
	if e.Clash.File != "" {
		now, _ := clip(both.now, maxSide)
		v.Clash = &ClashView{Now: now}
	}
	return v
}

// rivalView has the words of the other request only for the person who wrote them.
func (s *Service) rivalView(t *Thread, e *Edit) *RivalView {
	if e.State != EditOverlap {
		return nil
	}
	v := &RivalView{}
	l, rival, ok := s.find(t.Workspace, e.Rival)
	if !ok {
		return v
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.thread.By == t.By {
		v.Text, _ = clip(l.texts[rival.Message], maxSide)
	}
	return v
}

// wait is why a request in the line does not go on, or what its author does now.
type wait struct{ why, words, activity string }

func (s *Service) waitOf(workspace string, w Work) wait {
	first := w.ID
	if w.State == EditWaiting {
		// A request behind another one waits for the same reason.
		if line := s.line(workspace, w.Path); len(line) > 0 {
			first = line[0].ID
		}
	}
	s.mu.Lock()
	var at Where
	if sp := s.spaces[workspace]; sp != nil {
		at = sp.where[first]
	}
	s.mu.Unlock()
	v := wait{why: at.Waits, words: at.WaitWords}
	if w.State == EditWorking {
		v.activity = at.Activity
	}
	if v.words == "" && w.State == EditHanded && at.Place == PlaceAfterTool {
		v.words = "After the current operation"
	}
	return v
}

// sidesFor reads the files of a change once.
func (s *Service) sidesFor(l *live, t *Thread, e Edit) (sides, error) {
	key := e.ID + e.Before.Sum + e.After.Sum + e.Clash.Sum
	s.mu.Lock()
	both, ok := l.sides[key]
	s.mu.Unlock()
	if ok {
		return both, nil
	}
	both, err := s.readSides(t, e)
	if err == nil {
		s.mu.Lock()
		l.sides[key] = both
		s.mu.Unlock()
	}
	return both, err
}

// check says that the last change of a thread waits for a look of its person. The mark at the passage and the count of the header both come
// from here.
func (t *Thread) check() bool {
	e := t.lastEdit()
	return e != nil && t.State == StateOpen && e.State == EditSaved && e.Accepted.IsZero()
}

// fixView is what Fix this would get now. The page shows it before the press.
func fixView(code string) *RefusalView {
	if code == "" {
		return nil
	}
	return &RefusalView{Code: code, Words: refuseFix(code).Error()}
}

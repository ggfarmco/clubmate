package docthreads

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

var batchPattern = regexp.MustCompile(`^b_[A-Za-z0-9_-]{1,64}$`)

// NoteChange is a new text for a note. Was is the digest of the note that the person had before them. A picture is an upload, or the sum of one
// that the note has already.
type NoteChange struct {
	Op       string   `json:"op"`
	Thread   string   `json:"thread"`
	Message  string   `json:"message"`
	Was      string   `json:"was"`
	Text     string   `json:"text"`
	Pictures []string `json:"pictures,omitempty"`
	Digest   string   `json:"digest"`
}

// Sending is a press on Send N notes: the notes and the recipient as the person saw them.
type Sending struct {
	Batch   string     `json:"batch"`
	Notes   []NoteView `json:"notes"`
	Session string     `json:"session"`
	// Person is the one who pressed, as the queue of a session names them.
	Person string `json:"-"`
}

// kept is what people keep about the documents of a workspace beside their threads. Service.mu is over it.
type kept struct {
	batches map[string]Batch
	// reviewed has nil for a document that the person did not mark.
	reviewed map[string]*ReviewedView
}

// behind is the author of a thread. A note needs none, so a thread that has only notes has the author of its document.
func (s *Service) behind(ctx context.Context, t Thread) (AuthorRef, error) {
	if t.Author.Session != "" {
		return t.Author, nil
	}
	return s.authorOf(ctx, t.Workspace, t.Path)
}

// adopt gives a thread that began with a note its author, before the first question or request.
func (s *Service) adopt(ctx context.Context, l *live) error {
	t := s.snapshot(l)
	if t.State == "" || t.Author.Session != "" {
		return nil
	}
	ref, err := s.behind(ctx, t)
	if err != nil || ref.Session == "" {
		return err
	}
	return s.edit(ctx, l, func(t *Thread) bool {
		if t.Author.Session != "" {
			return false
		}
		t.Author = ref
		return true
	})
}

// Note keeps words that only their person sees. It asks neither the author nor a copy.
func (s *Service) Note(ctx context.Context, q Question) error {
	if err := q.check(); err != nil {
		return err
	}
	q.Text, q.To, q.Whole = strings.TrimSpace(q.Text), nil, ""
	l, err := s.join(ctx, q)
	if err != nil {
		return err
	}
	if err := s.note(ctx, l, q); err != nil {
		s.leave(l)
		return err
	}
	return nil
}

func (s *Service) note(ctx context.Context, l *live, q Question) error {
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	if known, err := t.has(q); known || err != nil {
		return err
	}
	if code := mayNote(t.State, q.Text, len(q.Pictures)); code != "" {
		return refuse(code)
	}
	if t.State == "" {
		t.Repo, t.Rel = repoOf(t.Path)
	} else if !t.follow(q.Path) {
		return refuse(RefuseGone)
	}
	if _, err := s.receive(ctx, l, &t, q); err != nil {
		return err
	}
	t.message(q.Message).Note = NotePrivate
	return s.put(ctx, l, t)
}

// EditNote changes a note that did not go out. It refuses when the note is no longer the one that the person had before them.
func (s *Service) EditNote(ctx context.Context, workspace, by string, c NoteChange) error {
	if !sumPattern.MatchString(c.Digest) {
		return errors.New("digest must be a SHA-256 in hex")
	}
	c.Text = strings.TrimSpace(c.Text)
	l, err := s.own(ctx, workspace, by, c.Thread)
	if err != nil {
		return err
	}
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	m := t.message(c.Message)
	switch {
	case t.State == StateDeleted, m == nil, m.Note == "":
		return refuse(RefuseGone)
	case m.Digest == c.Digest:
		return nil
	case !unsent(NoteRef{t.ID, m.ID}, s.allBatches(workspace)):
		return refuse(RefuseSent)
	case m.Digest != c.Was:
		return refuse(RefuseEdited)
	}
	if code := mayNote(StateOpen, c.Text, len(c.Pictures)); code != "" {
		return refuse(code)
	}
	pictures, err := s.picturesFor(ctx, &t, m.Pictures, c.Pictures)
	if err != nil {
		return err
	}
	// The old words keep their file until the new ones are stored.
	was := *m
	m.File, m.First, m.Pictures, m.Digest = messageFile(m.ID+"-"+c.Digest[:16]), firstLine(c.Text), pictures, c.Digest
	if err := s.saveFile(&t, m.File, c.Text); err != nil {
		return err
	}
	before := s.setText(l, m.ID, c.Text)
	if err := s.put(ctx, l, t); err != nil {
		s.setText(l, m.ID, before)
		return err
	}
	if was.File != m.File {
		s.dropFile(&t, was.File)
	}
	return nil
}

func (s *Service) setText(l *live, message, text string) (before string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before, l.texts[message] = l.texts[message], text
	return before
}

// picturesFor has the pictures of a changed note in their order.
func (s *Service) picturesFor(ctx context.Context, t *Thread, have []Picture, refs []string) ([]Picture, error) {
	var out []Picture
	for _, ref := range refs {
		if i := slices.IndexFunc(have, func(p Picture) bool { return p.Sum == ref }); i >= 0 {
			out = append(out, have[i])
			continue
		}
		taken, err := s.ports.Pictures.Take(ctx, s.dir(t), []string{ref})
		if err != nil {
			return nil, err
		}
		out = append(out, taken...)
	}
	return out, nil
}

// addressee is the session that gets the notes of a document now, or why none does.
type addressee struct {
	session, title string
	refused        *Refusal
}

func (s *Service) addressee(ctx context.Context, workspace, path string) (addressee, error) {
	ref, err := s.authorOf(ctx, workspace, path)
	if err != nil {
		return addressee{}, err
	}
	author, known, err := s.facts(ctx, workspace, ref)
	if err != nil {
		return addressee{}, err
	}
	code, to, err := s.fixCode(ctx, factsOf(Thread{Author: ref}, author, known), ref.Session, false)
	no := fixView(code)
	if err != nil || !known {
		return addressee{refused: refusalOfNotes(no)}, err
	}
	if to.Session != ref.Session {
		if author, _, err = s.facts(ctx, workspace, AuthorRef{Session: to.Session}); err != nil {
			return addressee{}, err
		}
	}
	return addressee{session: to.Session, title: author.Title, refused: refusalOfNotes(no)}, nil
}

func refusalOfNotes(v *RefusalView) *Refusal {
	if v == nil {
		return nil
	}
	if v.Code == RefuseUnavailable {
		return &Refusal{Code: v.Code, Words: wordsNotesAgent}
	}
	return &Refusal{Code: v.Code, Words: v.Words}
}

// SendNotes gives the notes that the person saw to the author, as one request. The batch is written first, and it says which notes are sent: a
// stop between the two writes sends nothing twice.
func (s *Service) SendNotes(ctx context.Context, workspace, by, path string, n Sending) error {
	if !batchPattern.MatchString(n.Batch) {
		return errors.New("batch must be b_ and up to 64 letters, digits, - and _")
	}
	if err := s.open(ctx, workspace); err != nil {
		return err
	}
	if _, ok := s.batch(workspace, n.Batch); ok {
		return nil
	}
	to, err := s.addressee(ctx, workspace, path)
	switch {
	case err != nil:
		return err
	case to.session != n.Session:
		return refuse(RefuseRecipient)
	case to.refused != nil:
		return to.refused
	}
	if err := s.ports.Turns.MayWrite(ctx, to.session, n.Person); err != nil {
		return err
	}
	now, err := s.current(ctx, workspace, path)
	if err != nil {
		return err
	}
	b := Batch{Workspace: workspace, Work: Work{ID: n.Batch, Session: to.session, By: n.Person, Path: now.Path, State: EditWaiting, At: s.ports.Now().UTC()}}
	if fresh, err := s.pack(ctx, &b, s.ofDocument(workspace, by, path), n.Notes); err != nil || !fresh {
		return err
	}
	s.press(b.ID)
	go s.advance(s.ports.After(ctx), workspace, b.Path)
	return nil
}

// pack compares all notes with what the person saw, writes the batch and then marks its notes. It is false for a batch that came before.
func (s *Service) pack(ctx context.Context, b *Batch, threads []*live, shown []NoteView) (bool, error) {
	// Each press takes the threads in the same order, the one of their making.
	for _, l := range threads {
		l.act.Lock()
		defer l.act.Unlock()
	}
	if _, ok := s.batch(b.Workspace, b.ID); ok {
		return false, nil
	}
	var err error
	if b.Notes, err = s.choose(b.Workspace, threads, shown); err != nil {
		return false, err
	}
	s.keptMu.Lock()
	err = s.putBatch(ctx, *b)
	s.keptMu.Unlock()
	if err != nil {
		return false, err
	}
	for _, l := range threads {
		t := s.snapshot(l)
		if !t.remark(s.allBatches(b.Workspace)) {
			continue
		}
		// The batch counts, and a start of the plugin sets the marks again.
		if err := s.put(ctx, l, t); err != nil {
			s.ports.Log("mark the notes that were sent", err)
		}
	}
	return true, nil
}

// choose has the unsent notes that the person saw, or refuses when one of them is no longer what they saw. It needs the lock of each thread.
func (s *Service) choose(workspace string, threads []*live, shown []NoteView) ([]NoteRef, error) {
	left := make(map[string]string, len(shown))
	for _, n := range shown {
		left[n.ID] = n.Digest
	}
	var out []NoteRef
	for _, n := range s.notesIn(threads) {
		digest, ok := left[n.message.ID]
		if !ok {
			continue
		}
		delete(left, n.message.ID)
		if unsent(n.ref, s.allBatches(workspace)) {
			if n.message.Digest != digest {
				return nil, &Refusal{Code: RefuseEdited, Words: wordsNotesMoved}
			}
			out = append(out, n.ref)
		}
	}
	if len(left) > 0 {
		return nil, &Refusal{Code: RefuseEdited, Words: wordsNotesMoved}
	}
	if len(out) == 0 {
		return nil, &Refusal{Code: RefuseEmpty, Words: wordsNoNotes}
	}
	return out, nil
}

// keptNote is a note of a thread, sent or not.
type keptNote struct {
	ref     NoteRef
	message Message
}

func (s *Service) notesIn(threads []*live) []keptNote {
	var out []keptNote
	for _, l := range threads {
		t := s.snapshot(l)
		for _, m := range t.Messages {
			if m.Note != "" && t.State != StateDeleted {
				out = append(out, keptNote{NoteRef{t.ID, m.ID}, m})
			}
		}
	}
	return out
}

// CancelNotes takes back a batch that the author did not get. Its notes are private again.
func (s *Service) CancelNotes(ctx context.Context, workspace, by, id string) error {
	if err := s.open(ctx, workspace); err != nil {
		return err
	}
	b, ok := s.batch(workspace, id)
	if !ok || !s.ownsBatch(b, by) {
		return refuse(RefuseGone)
	}
	return s.docs.Alone(docKey(workspace, b.Path), func() error {
		b, ok := s.batch(workspace, id)
		switch {
		case !ok:
			return refuse(RefuseGone)
		case b.State == EditCancelled:
			return nil
		case b.State == EditWorking:
			return refuse(RefuseSent)
		}
		if _, ok := nextEdit(b.State, evCancel); !ok {
			return refuse(RefuseGone)
		}
		return s.recall(ctx, workspace, b.Work)
	})
}

// takeBack takes a request out of the queue of its session. A session that is gone has none.
func (s *Service) takeBack(ctx context.Context, w Work) error {
	took, err := s.ports.Turns.Take(ctx, w.Session, w.ID)
	switch {
	case errors.Is(err, ErrClosed):
		return nil
	case err != nil:
		return err
	case !took:
		return refuse(RefuseSent)
	}
	return nil
}

func (s *Service) ownsBatch(b Batch, by string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(b.Notes, func(n NoteRef) bool {
		_, err := s.ownLocked(b.Workspace, by, n.Thread)
		return err == nil
	})
}

// The functions below are the way of a batch where edits.go has the way of an edit: an id that begins with b_ comes here.

// batches are the requests of a workspace that are notes. One that is over stays, since a late call of the author can name it.
func (s *Service) batches(workspace string) []Work {
	all := s.allBatches(workspace)
	out := make([]Work, 0, len(all))
	for _, b := range all {
		out = append(out, b.Work)
	}
	return out
}

func (s *Service) allBatches(workspace string) []Batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	sp := s.spaces[workspace]
	if sp == nil {
		return nil
	}
	out := make([]Batch, 0, len(sp.kept.batches))
	for _, b := range sp.kept.batches {
		out = append(out, b)
	}
	return out
}

func (s *Service) batch(workspace, id string) (Batch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sp := s.spaces[workspace]; sp != nil {
		b, ok := sp.kept.batches[id]
		return b, ok
	}
	return Batch{}, false
}

// updateBatch is update for a batch.
func (s *Service) updateBatch(ctx context.Context, workspace, id string, do func(*Work) bool) error {
	return s.changeBatch(ctx, workspace, id, func(w *Work) bool {
		was := w.State
		if !do(w) {
			return false
		}
		if w.State == EditFailed && was != EditFailed {
			// A turn that failed ends in endBatch. This one never reached the author, and its notes are free.
			w.SentAt = time.Time{}
		}
		return true
	})
}

func (s *Service) changeBatch(ctx context.Context, workspace, id string, do func(*Work) bool) error {
	b, freed, err := s.writeBatch(ctx, workspace, id, do)
	if err != nil || b == nil {
		return err
	}
	if freed {
		for _, l := range s.threadsOf(*b) {
			if err := s.edit(ctx, l, func(t *Thread) bool { return t.remark(s.allBatches(workspace)) }); err != nil {
				s.ports.Log("mark the notes of a batch", err)
			}
		}
	}
	s.tellBatch(ctx, *b)
	return nil
}

// writeBatch gives the batch when it changed. freed says that its notes are sent now or not any more.
func (s *Service) writeBatch(ctx context.Context, workspace, id string, do func(*Work) bool) (*Batch, bool, error) {
	s.keptMu.Lock()
	defer s.keptMu.Unlock()
	b, ok := s.batch(workspace, id)
	held := b.holds()
	if !ok || !do(&b.Work) {
		return nil, false, nil
	}
	if err := s.putBatch(ctx, b); err != nil {
		return nil, false, err
	}
	if len(s.threadsOf(b)) == 0 {
		// Nobody can see it any more, and the clean-up of its workspace can be over.
		return &b, false, s.dropBatch(ctx, b)
	}
	return &b, held != b.holds(), nil
}

func batchKey(workspace, id string) string { return batchPrefix + workspace + "/" + id }

// putBatch needs keptMu.
func (s *Service) putBatch(ctx context.Context, b Batch) error {
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	if err := s.ports.Store.StorageSet(ctx, batchKey(b.Workspace, b.ID), b); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spaces[b.Workspace].kept.batches[b.ID] = b
	return nil
}

// dropBatch needs keptMu.
func (s *Service) dropBatch(ctx context.Context, b Batch) error {
	s.mu.Lock()
	delete(s.spaces[b.Workspace].kept.batches, b.ID)
	delete(s.spaces[b.Workspace].where, b.ID)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	return s.ports.Store.StorageDelete(ctx, batchKey(b.Workspace, b.ID))
}

// threadsOf are the threads with the notes of a batch that are still here.
func (s *Service) threadsOf(b Batch) []*live {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*live
	for _, n := range b.Notes {
		if l := s.spaces[b.Workspace].threads[n.Thread]; l != nil && l.thread.State != StateDeleted && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// tellBatch draws the document again. All notes of a batch are about one document.
func (s *Service) tellBatch(ctx context.Context, b Batch) {
	if threads := s.threadsOf(b); len(threads) > 0 {
		s.tell(ctx, threads[0])
	}
}

// parcel is what a batch brings to the author.
type parcel struct {
	passages []notedPassage
	texts    []string
	pictures []string
}

// parcelOf is false when a note is not here any more. now is the file, which tells where the passages stand. The pictures go into the queue before the text is built, so nothing of it may go then.
func (s *Service) parcelOf(b Batch, now string) (parcel, bool) {
	var p parcel
	var sums []string
	// take gives each picture one place in the message, also when it stands in two messages.
	take := func(t *Thread, sum string) {
		if !slices.Contains(sums, sum) {
			sums = append(sums, sum)
			p.pictures = append(p.pictures, s.pictureFile(t, sum))
		}
	}
	threads := s.threadsOf(b)
	for _, l := range threads {
		t := s.snapshot(l)
		for _, m := range t.Messages {
			if slices.Contains(b.Notes, NoteRef{t.ID, m.ID}) {
				for _, pic := range m.Pictures {
					take(&t, pic.Sum)
				}
			}
		}
	}
	found := 0
	for _, l := range threads {
		t := s.snapshot(l)
		mine := func(m Message) bool { return slices.Contains(b.Notes, NoteRef{t.ID, m.ID}) }
		var one notedPassage
		last := 0
		for i, m := range t.Messages {
			if !mine(m) {
				continue
			}
			found++
			last = i
			text := s.textOf(&t, m)
			var sum string
			sum, one.place = t.placeFor(m.Version)
			one.at, one.isFound = s.linesIn(&t, sum, one.place, now)
			one.notes = append(one.notes, noteFacts{text: text, pictures: numbersOf(m, sums)})
			p.texts = append(p.texts, text)
		}
		talk := slices.DeleteFunc(slices.Clone(t.Messages[:last]), mine)
		for _, sum := range picturesOf(talk, maxPictures-len(sums)) {
			take(&t, sum)
		}
		one.talk = s.talk(&t, talk, sums)
		p.passages = append(p.passages, one)
	}
	return p, found == len(b.Notes)
}

func (s *Service) requestOfBatch(workspace, id string) (Request, bool) {
	b, ok := s.batch(workspace, id)
	if !ok {
		return Request{}, false
	}
	p, ok := s.parcelOf(b, "")
	if !ok {
		return Request{}, false
	}
	// The queue stores this text, and only its row above the field shows it.
	text, _ := clip(strings.Join(slices.DeleteFunc(p.texts, func(t string) bool { return t == "" }), "\n\n"), maxText)
	return Request{ID: id, By: b.By, Text: text, Pictures: p.pictures}, true
}

// checkBatch is checkEdit for a batch.
func (s *Service) checkBatch(ctx context.Context, workspace, id string) (Ready, error) {
	// The queue can have the prompt again before the module heard of it.
	if err := s.step(ctx, workspace, id, evBack, ""); err != nil {
		return Ready{}, err
	}
	b, ok := s.batch(workspace, id)
	if !ok || b.State != EditHanded {
		return Ready{}, nil
	}
	now, err := s.read(ctx, workspace, b.Path)
	if err != nil {
		return Ready{}, err
	}
	p, ok := s.parcelOf(b, now.doc.Text)
	if !ok {
		return Ready{}, s.step(ctx, workspace, id, evRemoved, whyNoteGone)
	}
	undone, told := s.undoneFor(ctx, workspace, b.Path, b.Session)
	if now.doc.Path != b.Path {
		if err := s.changeBatch(ctx, workspace, id, func(w *Work) bool { w.Path = now.doc.Path; return true }); err != nil {
			return Ready{}, err
		}
	}
	return s.ready(ctx, workspace, b.Work, now, notesText(id, now.doc.Path, undone, p.passages), told), nil
}

// endBatch keeps the answer of the author under each passage with a note, and then the end of the batch. A stop between them does both again.
func (s *Service) endBatch(ctx context.Context, workspace, id string, end outcome) error {
	b, ok := s.batch(workspace, id)
	if !ok {
		return nil
	}
	event := overEvent(end.done, end.failed, end.stopped, true, false)
	_, moves := nextEdit(b.State, event)
	if !moves && (!end.done || b.State != EditAnswered) {
		return nil
	}
	now := s.ports.Now().UTC()
	if text := strings.TrimSpace(end.text); text != "" && !end.failed && !end.stopped {
		if err := s.answerNotes(ctx, b, text, now); err != nil {
			return err
		}
	}
	s.number(workspace, b.Path).Add(1)
	if !moves {
		return nil
	}
	return s.changeBatch(ctx, workspace, id, func(w *Work) bool { return w.step(event, firstLine(end.why), now) })
}

func (s *Service) answerNotes(ctx context.Context, b Batch, text string, now time.Time) error {
	for _, l := range s.threadsOf(b) {
		err := s.edit(ctx, l, func(t *Thread) bool {
			for _, m := range slices.Backward(t.Messages) {
				if slices.Contains(b.Notes, NoteRef{t.ID, m.ID}) {
					s.say(l, t, answerMessage(m.ID, 1, text, now), b.ID, text)
					return true
				}
			}
			return false
		})
		if refused := (*Refusal)(nil); err != nil && !errors.As(err, &refused) {
			return err
		}
	}
	return nil
}

// readKept reads the batches of a workspace and sets the marks of the notes that a stop left behind. Nobody sees the threads yet.
func (s *Service) readKept(ctx context.Context, workspace string, threads map[string]*live) (kept, error) {
	k := kept{batches: map[string]Batch{}, reviewed: map[string]*ReviewedView{}}
	all, err := s.readBatches(ctx, workspace, threads)
	if err != nil {
		return k, err
	}
	for _, b := range all {
		k.batches[b.ID] = b
	}
	for _, l := range threads {
		if l.thread.State != StateDeleted && l.thread.remark(all) {
			if err := s.save(ctx, l.thread); err != nil {
				s.ports.Log("mark the notes of a thread", err)
			}
		}
	}
	return k, nil
}

// readBatches forgets a batch with no thread left.
func (s *Service) readBatches(ctx context.Context, workspace string, threads map[string]*live) ([]Batch, error) {
	keys, err := s.ports.Store.StorageList(ctx, batchPrefix+workspace+"/")
	if err != nil {
		return nil, err
	}
	here := func(n NoteRef) bool { l := threads[n.Thread]; return l != nil && l.thread.State != StateDeleted }
	var all []Batch
	for _, key := range keys {
		var b Batch
		ok, err := s.ports.Store.StorageGet(ctx, key, &b)
		if err != nil {
			return nil, err
		}
		if ok && slices.ContainsFunc(b.Notes, here) {
			all = append(all, b)
		} else if err := s.ports.Store.StorageDelete(ctx, key); err != nil {
			s.ports.Log("forget the notes of deleted threads", err)
		}
	}
	return all, nil
}

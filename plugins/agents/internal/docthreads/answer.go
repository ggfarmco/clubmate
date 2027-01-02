package docthreads

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

// answer runs in the background: it opens the copy, asks and keeps what comes.
func (s *Service) answer(ctx context.Context, l *live, r, last *run) {
	defer close(r.done)
	s.await(last)
	t, free, err := s.openCopy(ctx, l, r)
	defer free()
	close(r.opened)
	if err != nil {
		s.finish(ctx, l, r, End{}, err)
		return
	}
	if !s.begin(l, r) {
		return
	}
	out := s.ports.Mask(sink{s: s, ctx: ctx, l: l, r: r})
	t, r.asked = s.stateNow(l)
	end, err := s.ports.Reader.Ask(ctx, t.Copy.Thread, s.prompt(ctx, t, r.message), s.listen(ctx, l, r, out))
	// The masks hold the last words back until they know that no secret begins there.
	err = errors.Join(err, out.Close())
	s.finish(ctx, l, r, end, err)
}

// stateNow is a thread with the time when it was so. No change is between its time and its write then.
func (s *Service) stateNow(l *live) (Thread, int64) {
	l.act.Lock()
	defer l.act.Unlock()
	return s.snapshot(l), s.ports.Now().UnixNano()
}

// await waits for the try before. Its copy is the copy of the thread, and its words must not come into the next answer.
func (s *Service) await(last *run) {
	if last == nil {
		return
	}
	// The reader limits the time of an open.
	<-last.opened
	select {
	case <-last.done:
	case <-time.After(lastRunWait):
	}
}

// openCopy stores the id of a new copy before its first question, so that a delete finds it. free gives the copy back to the reader.
func (s *Service) openCopy(ctx context.Context, l *live, r *run) (t Thread, free func(), err error) {
	free = func() {}
	t = s.snapshot(l)
	if t.State != StateOpen || !t.Answer.of(r) || t.Answer.State != AnswerAsked {
		// Somebody stopped or deleted the question while it waited.
		return t, free, nil
	}
	author, known, err := s.facts(ctx, t.Workspace, t.Author)
	if err != nil {
		return t, free, err
	}
	if !known {
		return t, free, refuse(RefuseAuthorGone)
	}
	cwd, err := s.ports.Authors.Folder(ctx, t.Workspace, author.Session)
	if err != nil {
		return t, free, err
	}
	c := Copy{Workspace: t.Workspace, Agent: author.Agent, Author: author.Session, Source: author.Source, Thread: t.Copy.Thread, Cwd: cwd, Reads: s.reads(&t)}
	opened, err := s.ports.Reader.Open(ctx, c)
	if c.Thread != "" && errors.Is(err, ErrNoHistory) {
		// The agent cleans its old histories by itself. A new copy gets the conversation in words.
		c.Thread = ""
		opened, err = s.ports.Reader.Open(ctx, c)
	}
	if err != nil {
		return t, free, err
	}
	free = opened.Free
	now := CopyRef{Agent: c.Agent, Thread: opened.Thread, Source: c.Source, Cwd: c.Cwd, Model: opened.Model}
	if opened.Thread == t.Copy.Thread {
		now.Told, now.Heard = t.Copy.Told, t.Copy.Heard
	}
	if now == t.Copy {
		return t, free, nil
	}
	if err = s.keepCopy(ctx, l, author.Session, now); err != nil && now.Thread != t.Copy.Thread {
		// Nobody would find this copy again.
		err = errors.Join(err, s.ports.Reader.Forget(ctx, t.Workspace, c.Agent, now.Thread))
	}
	return s.snapshot(l), free, err
}

// keepCopy also writes into a thread that somebody deleted or gave to another author in the meantime, so that the copy goes away with it.
func (s *Service) keepCopy(ctx context.Context, l *live, author string, c CopyRef) error {
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	if t.Author.Session == author {
		t.Copy = c
	} else {
		t.Left = append(slices.Clone(t.Left), c)
	}
	return s.put(ctx, l, t)
}

// begin is false when somebody stopped or deleted the question while the copy opened.
func (s *Service) begin(l *live, r *run) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !l.waits(r) {
		return false
	}
	l.run = r
	return true
}

// of says that this try is the one that the thread waits for.
func (a Answer) of(r *run) bool { return a.Message == r.message && a.Try == r.try }

func (l *live) waits(r *run) bool {
	return l.thread.State == StateOpen && l.thread.Answer.of(r) && l.thread.Answer.State == AnswerAsked
}

func (s *Service) prompt(ctx context.Context, t Thread, message string) Prompt {
	i := slices.IndexFunc(t.Messages, func(m Message) bool { return m.ID == message })
	m := t.Messages[i]
	sum, place := t.placeFor(m.Version)
	f := questionFacts{path: t.Path, place: place, at: s.linesNow(ctx, &t), text: s.textOf(&t, m), first: !t.Copy.Told, changed: m.Changed}
	if f.first && (sum != t.Version.Sum || t.Version.File != "") {
		var err error
		if f.document, err = s.readFile(&t, versionFile(sum)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.ports.Log("read the version of a document", err)
		}
	}
	heard := t.heard()
	news := t.unheard(t.Messages[:i], heard)
	f.talk, f.edits = s.talk(&t, news, nil), s.editFacts(&t, heard)
	if len(f.edits) > 0 && len(t.Places) > 0 {
		f.passage = t.newest().Place.Quote
	}
	p := Prompt{Text: questionText(f)}
	pictures := m.Pictures
	if !f.first {
		// A new copy reads only that there were pictures.
		for _, o := range slices.Backward(news) {
			if o.By == ByPerson && len(pictures)+len(o.Pictures) <= maxPictures {
				pictures = slices.Concat(o.Pictures, pictures)
			}
		}
	}
	for _, pic := range pictures {
		p.Pictures = append(p.Pictures, s.pictureFile(&t, pic.Sum))
	}
	return p
}

// heard is the time up to which the copy of the thread knows all. A copy from before this was kept knows what came before its last answer.
func (t *Thread) heard() int64 {
	if !t.Copy.Told || t.Copy.Heard != 0 {
		return t.Copy.Heard
	}
	for _, m := range slices.Backward(t.Messages) {
		if m.By == ByAgent && !m.fromAuthor() {
			return m.At.UnixNano()
		}
	}
	return 0
}

// fromAuthor says that the session itself wrote this answer, at the end of a request. An answer of a copy has the name of its question.
func (m Message) fromAuthor() bool { return m.By == ByAgent && m.ID != answerPrefix+m.Answers }

// unheard are the messages that the copy does not know. Its own answers it knows, also when they came after the time of their question.
func (t *Thread) unheard(before []Message, heard int64) []Message {
	if !t.Copy.Told {
		return shared(before)
	}
	return slices.DeleteFunc(shared(before), func(m Message) bool {
		return m.At.UnixNano() <= heard || m.By == ByAgent && !m.fromAuthor()
	})
}

// editFacts are the requests that moved since the copy heard of them, and all that wait or run now.
func (s *Service) editFacts(t *Thread, heard int64) []editFact {
	var out []editFact
	for _, e := range t.Edits {
		again := func(o Edit) bool { return o.Replaces == e.ID }
		if !holdsLine(e.State) && e.EndedAt.UnixNano() <= heard || len(e.Own) == 0 && slices.ContainsFunc(t.Edits, again) {
			continue
		}
		f := editFact{state: e.State, why: e.Why, others: e.Others}
		if m := t.message(e.Message); m != nil {
			f.request = s.textOf(t, *m)
		}
		both, err := s.readSides(t, e)
		if err != nil {
			s.ports.Log("read a change of a document", err)
		}
		f.before, f.after = both.before, both.after
		out = append(out, f)
	}
	return out
}

// talk is what was said before, without what the person wrote only for themselves. pictures are the sums of those that go with it.
func (s *Service) talk(t *Thread, before []Message, pictures []string) []said {
	var out []said
	for _, m := range shared(before) {
		by := m.By
		if m.fromAuthor() {
			by = byAuthor
		}
		out = append(out, said{by: by, text: s.textOf(t, m), pictures: numbersOf(m, pictures)})
	}
	return out
}

// sink puts the words that passed the masks into the answer.
type sink struct {
	s   *Service
	ctx context.Context
	l   *live
	r   *run
}

func (w sink) Write(p []byte) (int, error) {
	s := w.s
	s.mu.Lock()
	w.r.text.Write(p)
	first, now := w.l.waits(w.r), s.ports.Now().UTC()
	kept := ""
	if now.Sub(w.r.saved) >= saveEvery {
		w.r.saved, kept = now, w.r.text.String()
	}
	s.mu.Unlock()
	if kept != "" {
		// A restart in the middle of an answer shows these words.
		t := s.snapshot(w.l)
		if err := s.saveFile(&t, answerFile(w.r.message, w.r.try), kept); err != nil {
			s.ports.Log("keep the words of an answer", err)
		}
	}
	if first {
		// The time of the first words is kept, and the state must be true after a restart.
		if err := s.edit(w.ctx, w.l, func(t *Thread) bool { return started(t, w.r, now) }); err != nil {
			s.ports.Log("keep the start of an answer", err)
		}
		return len(p), nil
	}
	s.tell(w.ctx, w.l)
	return len(p), nil
}

func started(t *Thread, r *run, now time.Time) bool {
	to, ok := next(t.Answer.State, changeFirst)
	if !ok || !t.Answer.of(r) {
		return false
	}
	t.Answer.State, t.Answer.FirstAt, t.Answer.ActiveAt, t.Answer.Activity = to, now, now, ""
	t.Copy.Told, t.Copy.Heard = true, r.asked
	return true
}

// listen gives the receiver of one answer.
func (s *Service) listen(ctx context.Context, l *live, r *run, out io.Writer) func(Event) {
	return func(e Event) {
		s.mu.Lock()
		t := l.thread
		_, runs := next(t.Answer.State, changeStop)
		runs = runs && t.Answer.of(r) && t.State == StateOpen
		s.mu.Unlock()
		if !runs && e.Kind != EventTotal {
			// The press came between the last look and the prompt.
			r.halt.Do(func() { go s.halt(ctx, t.Copy.Thread) })
			return
		}
		switch e.Kind {
		case EventText:
			_, _ = out.Write([]byte(e.Text))
		case EventActivity:
			s.mu.Lock()
			l.thread.Answer.Activity, l.thread.Answer.ActiveAt = e.Text, s.ports.Now().UTC()
			s.mu.Unlock()
			s.tell(ctx, l)
		case EventTotal:
			usd, err := s.ports.Spend.Report(ctx, t.Workspace, t.Author.Session, t.Copy.Thread, r.message, r.started, e.Total)
			if err != nil {
				s.ports.Log("keep the spend of a copy", err)
			}
			s.mu.Lock()
			r.usd += usd
			s.mu.Unlock()
		}
	}
}

// finish keeps the words of the answer and its end in one write, and one frame shows both.
func (s *Service) finish(ctx context.Context, l *live, r *run, end End, err error) {
	s.mu.Lock()
	text := strings.TrimSpace(r.text.String())
	usd := r.usd
	s.mu.Unlock()
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	if t.State == StateDeleted {
		return
	}
	now := s.ports.Now().UTC()
	s.settle(&t, r, end, err, now)
	if u := end.Usage; u != nil && t.Answer.of(r) {
		if usd > 0 {
			u.USD = &usd
		}
		t.Answer.Usage = u
	}
	if t.Answer.Message == r.message && !t.Answer.of(r) {
		text = ""
	}
	if text != "" {
		m := answerMessage(r.message, r.try, text, now)
		m.Pictures = s.ports.Pictures.Collect(ctx, s.dir(&t), Copy{Cwd: t.Copy.Cwd, Reads: s.reads(&t)}, text)
		if err := s.saveFile(&t, m.File, text); err != nil {
			s.ports.Log("keep an answer", err)
		}
		t.insert(m)
	}
	if err := s.save(ctx, t); err != nil {
		// The screen still shows the answer. A restart would show the question as interrupted.
		s.ports.Log("keep the end of an answer", err)
	}
	s.mu.Lock()
	l.thread = t
	if text != "" {
		l.texts[answerPrefix+r.message] = text
		delete(l.html, answerPrefix+r.message)
	}
	if l.run == r {
		l.run = nil
	}
	s.mu.Unlock()
	s.tell(ctx, l)
}

func answerMessage(question string, try int, text string, at time.Time) Message {
	return Message{ID: answerPrefix + question, By: ByAgent, File: answerFile(question, try), First: firstLine(text), At: at, Answers: question}
}

// settle gives the answer its last state. An answer that somebody stopped keeps the state of the stop.
func (s *Service) settle(t *Thread, r *run, end End, err error, now time.Time) {
	if !t.Answer.of(r) {
		return
	}
	c, why, choose := changeEnd, "", false
	var refused *Refusal
	switch {
	case end.Cut, errors.Is(err, ErrCut):
		c, why = changeLost, whyLost
	case errors.Is(err, ErrNoHistory):
		c, why, choose = changeRefused, whyClosed, true
	case errors.As(err, &refused):
		c, why, choose = changeRefused, refused.Error(), needsChoice(refused.Code)
	case err != nil:
		c, why = changeRefused, firstLine(err.Error())
	case end.Cancelled:
		c = changeStop
	case t.Answer.State == AnswerAsked:
		why = whyNoAnswer
	case t.Copy.Model != "":
		why = fmt.Sprintf(whyModel, t.Copy.Model)
	}
	if to, ok := next(t.Answer.State, c); ok {
		t.Answer.State, t.Answer.Why, t.Answer.Choose, t.Answer.EndedAt, t.Answer.Activity = to, why, choose, now, ""
	}
}

// insert puts an answer behind its question, also when the next question came before its end.
func (t *Thread) insert(m Message) {
	t.Messages = slices.DeleteFunc(t.Messages, func(o Message) bool { return o.ID == m.ID })
	i := slices.IndexFunc(t.Messages, func(o Message) bool { return o.ID == m.Answers })
	t.Messages = slices.Insert(t.Messages, i+1, m)
}

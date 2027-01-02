package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/agents/internal/imaging"
)

const (
	doingFix   = "Asking for a change in a document"
	docPicture = "picture" // the name of a picture of a thread, which is kept under its hash
)

// threadTurns is the queue of the session behind a document, as the threads use it.
type threadTurns struct{ app *app }

// heir is the session that goes on after a handoff.
func (t threadTurns) heir(id string) (*session, error) {
	s := t.app.session(id)
	for s != nil {
		next := t.app.session(s.snapshot().HandoffTo)
		if next == nil {
			return s, nil
		}
		s = next
	}
	return nil, docthreads.ErrClosed
}

// MayWrite checks the person first: a change can also be taken back when the author is closed.
func (t threadTurns) MayWrite(_ context.Context, session, by string) error {
	if err := pluginsdk.NeedsKey(by, doingFix); err != nil {
		return err
	}
	s, err := t.heir(session)
	if err != nil {
		return err
	}
	if (threadSession{s}).over() {
		return docthreads.ErrClosed
	}
	return t.app.refuseLeaving(s.snapshot().Worktree)
}

func (t threadTurns) Give(ctx context.Context, session string, r docthreads.Request) error {
	s, err := t.heir(session)
	if err != nil {
		return err
	}
	if pluginsdk.NeedsKey(r.By, doingFix) != nil {
		return docthreads.ErrNoRight
	}
	if err := t.MayWrite(ctx, session, r.By); err != nil {
		return err
	}
	f := threadSession{s}.facts(r.ID)
	// A new request stands as one in the queue would.
	in := f
	in.Queued = true
	waits, _ := docWaits(in)
	starts := !f.Runs && (r.Pressed || !docStands(waits))
	if again := r.Anew && docPlace(f) == docthreads.PlaceRemoved; f.Known && !again {
		if f.Queued && starts {
			return t.app.submitQueued(s)
		}
		return nil
	} else if again {
		s.mu.Lock()
		s.rec.forget(r.ID)
		s.mu.Unlock()
	}
	args := promptArgs{ID: r.ID, Doc: r.ID, Text: r.Text, By: r.By, User: true, Queued: !f.Runs && !starts}
	for _, path := range r.Pictures {
		picture, mime, err := imaging.PrepareUpload(path)
		if err != nil {
			return fmt.Errorf("read a picture of the request: %w", err)
		}
		args.Attachments = append(args.Attachments, attachment{Kind: attachImage, Name: docPicture, MimeType: mime, Data: base64.StdEncoding.EncodeToString(picture)})
	}
	if err := t.app.saveUploads(s.snapshot().ID, args.Attachments); err != nil {
		return err
	}
	err = t.app.submit(s, &args)
	if errors.Is(err, errClosed) {
		return docthreads.ErrClosed
	}
	return err
}

func (t threadTurns) Take(_ context.Context, session, id string) (bool, error) {
	s, err := t.heir(session)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	sent := s.rec.sentDoc(id)
	gone := sent != nil && sent.End == "" || s.sending != nil && s.sending.Doc == id ||
		slices.ContainsFunc(s.queue, func(q queuedPrompt) bool { return q.Doc == id && q.Steering })
	if !gone {
		s.queue = s.rec.takeDoc(s.queue, id)
	}
	s.mu.Unlock()
	if !gone {
		s.changed(changeUpdate, true)
	}
	return !gone, nil
}

func (t threadTurns) Where(_ context.Context, session, id string) (docthreads.Where, error) {
	s, err := t.heir(session)
	if err != nil {
		return docthreads.Where{}, err
	}
	rec := s.snapshot()
	w := docthreads.Where{Session: rec.ID, Closed: threadSession{s}.over()}
	if id == "" {
		return w, nil
	}
	f := threadSession{s}.facts(id)
	w.Place = docPlace(f)
	w.Waits, w.WaitWords = docWaits(f)
	if f.Sent == nil {
		return w, nil
	}
	w.Told, w.Why = f.Sent.Told, f.Sent.Why
	switch f.Sent.End {
	case "":
		w.Activity = threadSession{s}.doing()
	case docDone:
		w.Words = threadSession{s}.said(f.Sent.Turn)
	case docStopped:
		w.Stopped = true
	case docUnsent:
		w.Failed, w.Unsent = true, true
	default:
		w.Failed = true
	}
	return w, nil
}

// threadSession reads the session behind a document.
type threadSession struct{ s *session }

// over says that the session takes no request any more. Without its worktree an agent cannot start either.
func (t threadSession) over() bool {
	rec := t.s.snapshot()
	return rec.closed() && !rec.handingOff() || t.s.worktreeGone()
}

// facts takes all facts of one request under one lock.
func (t threadSession) facts(id string) docFacts {
	s := t.s
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec := s.rec
	// A landing that waits for a yes does not hold the agent.
	asks := rec
	asks.QueueAsks = nil
	f := docFacts{
		Known: rec.applied(id), Runs: s.running, Active: turnActive(rec), AsksOwner: needsYouItself(asks), Prepares: rec.docs.prepares,
		SignIn: rec.AuthWait || rec.SignIn != "", Limit: rec.LimitWait.pausing(), Failed: rec.Status == statusError, Stopped: rec.LastEnd != nil && rec.LastEnd.Stopped || rec.stoppedDoc(s.turn),
	}
	if f.Limit && !rec.LimitWait.At.IsZero() {
		f.Until = limitClock(rec.LimitWait.At, time.Now())
	}
	queue := s.queue
	if s.sending != nil {
		queue = append(slices.Clone(queue), *s.sending)
	}
	if i := slices.IndexFunc(queue, func(q queuedPrompt) bool { return q.Doc == id }); i >= 0 {
		f.Queued, f.AfterTool = true, queue[i].AfterTool
	}
	if i := slices.IndexFunc(rec.Unsure, func(q queuedPrompt) bool { return q.Doc == id }); i >= 0 {
		f.Unsure, f.MayRun = true, rec.Unsure[i].mayRun()
	}
	if d := rec.sentDoc(id); d != nil {
		sent := *d
		f.Sent = &sent
	}
	return f
}

// doing is what the agent works at now, in the words of its last tool call.
func (t threadSession) doing() string {
	s := t.s
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, en := range slices.Backward(s.entries) {
		if en.Turn != s.turn {
			break
		}
		var title string
		if en.Kind == entryTool && json.Unmarshal(en.Tool["title"], &title) == nil && title != "" {
			return title
		}
	}
	return ""
}

func (t threadSession) said(turn int) string {
	defer t.s.lockLoaded()()
	return lastWords(t.s.entries, turn)
}

// threadLook tells the threads what happens in a session.
type threadLook struct{ threads *docthreads.Service }

func (t threadLook) changed(session string) {
	if t.threads != nil {
		t.threads.Look(session)
	}
}

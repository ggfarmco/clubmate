package asking

import (
	"context"
	"errors"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

// Kick begins one pass over what is owed: people to compare, notifications to post, ends to deliver. One pass runs at a time.
func (m *Questions) Kick() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy {
		m.again = true
		return
	}
	m.busy = true
	go m.passes()
}

func (m *Questions) passes() {
	for {
		failed := m.compare()
		failed = m.send() || failed
		m.mu.Lock()
		if failed {
			if m.retry != nil {
				m.retry.Stop()
			}
			m.retry = time.AfterFunc(m.Retry, m.Kick)
		}
		if !m.again {
			m.busy = false
			m.mu.Unlock()
			return
		}
		m.again = false
		m.mu.Unlock()
	}
}

func (m *Questions) compare() (failed bool) {
	m.mu.Lock()
	due := m.check
	m.check = map[string]bool{}
	m.mu.Unlock()
	for ws := range due {
		works, err := m.compareOne(ws)
		m.Log("compare the people of a workspace", err)
		if err != nil || works {
			m.mu.Lock()
			m.check[ws] = true
			m.mu.Unlock()
			failed = true
		}
	}
	return failed
}

func (m *Questions) compareOne(workspace string) (works bool, err error) {
	ctx, cancel := context.WithTimeout(pluginsdk.Own("compare the people of a workspace"), tellLimit)
	defer cancel()
	people, err := m.People.Read(ctx, workspace)
	if err != nil {
		return false, err
	}
	var errs []error
	for _, q := range m.list(func(q agentsapi.Question) bool { return q.Workspace == workspace }) {
		if _, changed := left(q, people, m.Now()); !changed {
			continue
		}
		_, err := m.update(q.ID, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
			q, changed := left(q, people, m.Now().UTC())
			return q, changed, nil
		})
		errs = append(errs, err)
	}
	works = m.Sessions.StopLeft(ctx, workspace, func(person string) bool { return contract.Here(people, person) })
	return works, errors.Join(errs...)
}

func (m *Questions) send() (failed bool) {
	for _, q := range m.list(func(q agentsapi.Question) bool { return q.Open() && !q.Notified || !q.Open() && !q.Delivered }) {
		var err error
		if q.Open() {
			err = m.notify(q)
		} else {
			err = m.deliver(q)
		}
		if err != nil {
			m.Log("send question "+q.ID, err)
			failed = true
		}
	}
	return failed
}

// notify posts first and marks after, so a stop between the two repeats the notification once, with the same id.
func (m *Questions) notify(q agentsapi.Question) error {
	words := q.Text
	if q.InThread() {
		// The core keeps a notification that the person can read after the thread is no longer theirs.
		words = threadNotice
	}
	err := m.post(contract.Notification{
		WorkspaceID: q.Workspace, To: q.To, Question: q.ID, Kind: notifyKind,
		Title: agentsapi.AskedTitle(m.Outside.AskerName(q)), Message: words,
	})
	if err != nil {
		return err
	}
	_, _, err = m.write(q.ID, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		changed := !q.Notified
		q.Notified = true
		return q, changed, nil
	})
	return err
}

func (m *Questions) post(n contract.Notification) error {
	ctx, cancel := context.WithTimeout(pluginsdk.Own("notify of a question"), tellLimit)
	defer cancel()
	return m.Outside.Notify(ctx, n)
}

func (m *Questions) deliver(q agentsapi.Question) error {
	w, err := m.hand(q)
	if errors.Is(err, ErrAskerClosed) {
		// It closed since the look at it, so the second look finds the other way.
		w, err = m.hand(q)
	}
	if err != nil || w == wayLater {
		return err
	}
	_, err = m.update(q.ID, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		if q.Delivered {
			return q, false, nil
		}
		return delivered(q, w), true, nil
	})
	return err
}

func (m *Questions) hand(q agentsapi.Question) (way, error) {
	var asker Asker
	if q.From.Session != "" {
		asker = m.Sessions.Asker(q.From.Session)
	}
	w := wayOf(q, asker)
	switch w {
	case waySession:
		ctx, cancel := context.WithTimeout(pluginsdk.Own("deliver an answer"), tellLimit)
		defer cancel()
		return w, m.Sessions.Tell(ctx, asker.Session, q, agentsapi.PersonPrompt(q))
	case wayPerson, wayOwner:
		return w, m.news(q)
	}
	return w, nil
}

// news tells the person who asked, or the owner in place of a closed session. An empty To is the owner.
func (m *Questions) news(q agentsapi.Question) error {
	title, text := agentsapi.PersonNews(q)
	to := q.From.Person
	if to == contract.PersonOwner {
		to = ""
	}
	return m.post(contract.Notification{WorkspaceID: q.Workspace, To: to, Question: q.ID, Kind: notifyKind, Title: title, Message: text})
}

package asking

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

const (
	storeLimit = 5 * time.Second
	tellLimit  = 15 * time.Second
	retryAfter = 30 * time.Second

	notifyKind   = "question"
	threadNotice = "Open the question to read it."
)

// Ports is what Questions needs from outside.
type Ports struct {
	Store    Store
	People   People
	Sessions Sessions
	Outside  Outside
	Now      func() time.Time
	Log      func(what string, err error)
	Retry    time.Duration
}

// Questions keeps what people were asked and what they answered. Each step is stored before the next one begins, so a start
// goes on where the last run stopped.
type Questions struct {
	Ports

	// change is held for one write: read, decide, store, show. Readers take only mu and never wait for the disk.
	change sync.Mutex
	mu     sync.RWMutex
	all    map[string]agentsapi.Question
	owed   map[string][]agentsapi.Question // by session, not delivered
	check  map[string]bool                 // workspaces whose people are to be compared
	busy   bool
	again  bool
	retry  *time.Timer
}

func NewQuestions(p Ports) *Questions {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Retry == 0 {
		p.Retry = retryAfter
	}
	return &Questions{Ports: p, all: map[string]agentsapi.Question{}, owed: map[string][]agentsapi.Question{}, check: map[string]bool{}}
}

// Load reads the questions before the first row of a session goes out.
func (m *Questions) Load(ctx context.Context) error {
	keys, err := m.Store.StorageList(ctx, questions)
	if err != nil {
		return fmt.Errorf("list the questions to people: %w", err)
	}
	all := map[string]agentsapi.Question{}
	for _, key := range keys {
		var q agentsapi.Question
		ok, err := m.Store.StorageGet(ctx, key, &q)
		switch {
		case err != nil:
			return fmt.Errorf("read %s: %w", key, err)
		case !ok || q.ID == "":
		case stale(q, m.Now()):
			m.Log("drop an old question", m.Store.StorageDelete(ctx, key))
		default:
			all[q.ID] = q
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.all = all
	m.indexLocked()
	return nil
}

// Start goes on with what the last run left, and compares the people of each workspace that has something open.
func (m *Questions) Start(workspaces []string) {
	m.mu.Lock()
	for _, q := range m.all {
		if q.Open() || !q.Delivered || q.Unread {
			m.check[q.Workspace] = true
		}
	}
	for _, ws := range workspaces {
		m.check[ws] = true
	}
	m.mu.Unlock()
	m.Kick()
}

// Check compares the people of a workspace with its questions and sessions. A failed read tries again.
func (m *Questions) Check(workspace string) {
	m.mu.Lock()
	m.check[workspace] = true
	m.mu.Unlock()
	m.Kick()
}

// Ask stores a question and then tells the person. A repeat gives the question as it is now.
func (m *Questions) Ask(ctx context.Context, q agentsapi.Question) (agentsapi.Question, error) {
	var err error
	if q.Text, err = checked(q.Text, MaxText); err != nil {
		return agentsapi.Question{}, err
	}
	q.Quote = Cut(q.Quote, MaxQuote)
	// Only PutThread asks in the name of a thread.
	q.About.Thread, q.About.Message = "", ""
	if q.ID == "" || strings.ContainsAny(q.ID, "/ \n") || len(q.ID) > 128 {
		return agentsapi.Question{}, errors.New("invalid_params: id is empty or not an id")
	}
	return m.keep(ctx, q)
}

// PutThread tells a person of a question in a thread. The question has no words. A repeat changes nothing.
func (m *Questions) PutThread(ctx context.Context, q agentsapi.Question) error {
	q.Text, q.Quote, q.Doc = "", "", ""
	_, err := m.keep(ctx, q)
	return err
}

// EndThread ends a question of a thread, also one that ended before when hide is set. One that is not here is no error.
func (m *Questions) EndThread(id string, hide bool) error {
	if _, ok := m.get(id); !ok {
		return nil
	}
	_, err := m.end(id, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		q, changed := endThread(q, hide, m.Now().UTC())
		return q, changed, nil
	})
	return err
}

// keep stores a question once and tells the person.
func (m *Questions) keep(ctx context.Context, q agentsapi.Question) (agentsapi.Question, error) {
	if old, ok := m.repeat(q); ok {
		return same(old, q)
	}
	people, err := m.People.Read(ctx, q.Workspace)
	if err != nil {
		return agentsapi.Question{}, fmt.Errorf("read who has access here: %w", err)
	}
	i := slices.IndexFunc(people, func(p contract.Member) bool { return p.ID == q.To && !p.Gone })
	if i < 0 {
		return agentsapi.Question{}, ErrNoAccess
	}
	q.Handle, q.State, q.At = people[i].Handle, agentsapi.QuestionOpen, m.Now().UTC()
	q.Answer, q.Ended, q.Notified, q.Delivered, q.Unread = "", time.Time{}, false, false, false
	kept, added, err := m.add(q)
	if err != nil {
		return agentsapi.Question{}, err
	}
	if !added {
		return same(kept, q)
	}
	m.tell(kept)
	// The person could have lost the access between the read and the write, when no event would find this question.
	if people, err = m.People.Read(ctx, q.Workspace); err != nil {
		m.Check(q.Workspace)
		return kept, nil
	}
	if q.InThread() && !contract.Here(people, q.To) {
		return kept, ErrNoAccess
	}
	if kept, err = m.update(q.ID, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		q, changed := left(q, people, m.Now().UTC())
		return q, changed, nil
	}); err != nil {
		m.Log("give a question back", err)
		m.Check(q.Workspace)
		kept, _ = m.get(q.ID)
	}
	m.Kick()
	return kept, nil
}

func same(old, q agentsapi.Question) (agentsapi.Question, error) {
	if old.Workspace != q.Workspace || old.To != q.To {
		return agentsapi.Question{}, ErrIDTaken
	}
	return old, nil
}

func (m *Questions) repeat(q agentsapi.Question) (agentsapi.Question, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return known(m.all, q)
}

func (m *Questions) add(q agentsapi.Question) (kept agentsapi.Question, added bool, err error) {
	m.change.Lock()
	defer m.change.Unlock()
	if old, ok := m.repeat(q); ok {
		return old, false, nil
	}
	m.mu.RLock()
	err = mayAsk(m.all, q)
	m.mu.RUnlock()
	if err != nil {
		return agentsapi.Question{}, false, err
	}
	return q, true, m.put(q)
}

// Answer stores the answer of the person who was asked. It is delivered after that.
func (m *Questions) Answer(id, person, text string) (agentsapi.Question, error) {
	text, err := checked(text, MaxAnswer)
	if err != nil {
		return agentsapi.Question{}, err
	}
	return m.end(id, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		return answer(q, person, text, m.Now().UTC())
	})
}

// Withdraw takes a question back for its author, or for the owner when a session asked.
func (m *Questions) Withdraw(id, person string) (agentsapi.Question, error) {
	return m.end(id, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		return withdraw(q, person, m.Now().UTC())
	})
}

// Drop takes a question back for the plugin that put it, as when its card is closed.
func (m *Questions) Drop(id string) (agentsapi.Question, error) {
	return m.end(id, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		author := q.From.Person
		if q.From.Session != "" {
			author = contract.PersonOwner
		}
		return withdraw(q, author, m.Now().UTC())
	})
}

func (m *Questions) end(id string, decide func(agentsapi.Question) (agentsapi.Question, bool, error)) (agentsapi.Question, error) {
	q, err := m.update(id, decide)
	m.Kick()
	return q, err
}

// Read marks an end as seen by the person who waited for it.
func (m *Questions) Read(id, person string) error {
	_, err := m.update(id, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		if !asks(q, person) {
			return q, false, ErrNoQuestion
		}
		changed := q.Unread
		q.Unread = false
		return q, changed, nil
	})
	return err
}

// Get gives a question to a person who may open it. The answer for another person and for an unknown id is the same.
func (m *Questions) Get(id, person string) (agentsapi.Question, error) {
	q, ok := m.get(id)
	if !ok || !MayOpen(q, person) {
		return agentsapi.Question{}, ErrNoQuestion
	}
	return q, nil
}

// Doc gives the path of the document that an open question shows to this person.
func (m *Questions) Doc(id, person string) (string, error) {
	q, ok := m.get(id)
	if !ok {
		return "", ErrNoQuestion
	}
	return Shows(q, person)
}

// For lists what waits for a person in a workspace, the oldest first: questions to them, and ends that they have yet to see.
func (m *Questions) For(workspace, person string) []agentsapi.Question {
	return m.list(func(q agentsapi.Question) bool { return q.Workspace == workspace && waitsFor(q, person) })
}

// Of lists the open questions of a session, for its row.
func (m *Questions) Of(session string) []agentsapi.PersonAsk {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []agentsapi.PersonAsk
	for _, q := range m.owed[session] {
		if q.Open() {
			out = append(out, agentsapi.PersonAsk{Question: q.ID, Person: q.To, Handle: q.Handle, Text: q.Text, Since: q.At})
		}
	}
	return out
}

// Owed counts the questions of a session that are open, or whose end is not delivered yet.
func (m *Questions) Owed(session string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.owed[session])
}

// Handed moves the questions of a session to the one that goes on with its work.
func (m *Questions) Handed(from, to string) {
	m.mu.RLock()
	moved := slices.Clone(m.owed[from])
	m.mu.RUnlock()
	for _, q := range moved {
		m.follow(q, to)
	}
	m.Kick()
}

// Lost takes back the delivery of answers that a session had in its queue when it closed.
func (m *Questions) Lost(ids []string) {
	if len(ids) == 0 {
		return
	}
	for _, id := range ids {
		if _, ok := m.get(id); !ok {
			continue
		}
		_, err := m.update(id, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
			changed := q.State == agentsapi.QuestionClosed && !q.Unread
			if changed {
				q.State, q.Delivered = agentsapi.QuestionAnswered, false
			}
			return q, changed, nil
		})
		m.Log("take back the delivery of an answer", err)
	}
	m.Kick()
}

func (m *Questions) follow(q agentsapi.Question, to string) {
	from := q.From.Session
	_, err := m.update(q.ID, func(q agentsapi.Question) (agentsapi.Question, bool, error) {
		changed := q.From.Session == from && from != to
		if changed {
			q.From.Session = to
		}
		return q, changed, nil
	})
	m.Log("move a question to the next session", err)
	if err == nil {
		m.Sessions.Changed(from)
	}
}

// Forget drops the questions of a deleted workspace.
func (m *Questions) Forget(workspace string) {
	m.change.Lock()
	defer m.change.Unlock()
	ctx, cancel := context.WithTimeout(pluginsdk.Own("drop the questions of a workspace"), storeLimit)
	defer cancel()
	for _, q := range m.list(func(q agentsapi.Question) bool { return q.Workspace == workspace }) {
		if err := m.Store.StorageDelete(ctx, questions+q.ID); err != nil {
			m.Log("drop a question", err)
			continue
		}
		m.mu.Lock()
		delete(m.all, q.ID)
		m.mu.Unlock()
	}
	m.mu.Lock()
	delete(m.check, workspace)
	m.indexLocked()
	m.mu.Unlock()
}

func (m *Questions) get(id string) (agentsapi.Question, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	q, ok := m.all[id]
	return q, ok
}

func (m *Questions) list(want func(agentsapi.Question) bool) []agentsapi.Question {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []agentsapi.Question
	for _, q := range m.all {
		if want(q) {
			out = append(out, q)
		}
	}
	slices.SortFunc(out, byAge)
	return out
}

func (m *Questions) update(id string, decide func(agentsapi.Question) (agentsapi.Question, bool, error)) (agentsapi.Question, error) {
	q, changed, err := m.write(id, decide)
	if err == nil && changed {
		m.tell(q)
	}
	return q, err
}

func (m *Questions) write(id string, decide func(agentsapi.Question) (agentsapi.Question, bool, error)) (agentsapi.Question, bool, error) {
	m.change.Lock()
	defer m.change.Unlock()
	q, ok := m.get(id)
	if !ok {
		return agentsapi.Question{}, false, ErrNoQuestion
	}
	next, changed, err := decide(q)
	if err != nil {
		return agentsapi.Question{}, false, err
	}
	if !changed {
		return q, false, nil
	}
	return next, true, m.put(next)
}

// put is called with change held. Readers see the question only after it is stored.
func (m *Questions) put(q agentsapi.Question) error {
	ctx, cancel := context.WithTimeout(pluginsdk.Own("keep a question to a person"), storeLimit)
	defer cancel()
	if err := m.Store.StorageSet(ctx, questions+q.ID, q); err != nil {
		return fmt.Errorf("keep the question: %w", err)
	}
	m.mu.Lock()
	m.all[q.ID] = q
	m.indexLocked()
	m.mu.Unlock()
	return nil
}

func (m *Questions) indexLocked() {
	m.owed = map[string][]agentsapi.Question{}
	for _, q := range m.all {
		if q.From.Session != "" && !q.Delivered {
			m.owed[q.From.Session] = append(m.owed[q.From.Session], q)
		}
	}
	for _, list := range m.owed {
		slices.SortFunc(list, byAge)
	}
}

func (m *Questions) tell(q agentsapi.Question) {
	ctx, cancel := context.WithTimeout(pluginsdk.Own("tell of a question to a person"), storeLimit)
	defer cancel()
	m.Outside.Moved(ctx, q)
	if q.From.Session != "" {
		m.Sessions.Changed(q.From.Session)
	}
}

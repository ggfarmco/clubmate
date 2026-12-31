package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/factoryapi"
)

const (
	backlogListCmd    = cmdid.BacklogList
	backlogRevealCmd  = cmdid.BacklogReveal
	taskNotFound      = "task not found"
	taskLookupTimeout = 10 * time.Second
)

var taskRetries = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}

type cardLink = docrender.CardLink

type numbered struct {
	tasks      map[int]string
	cards      map[int]cardLink
	cardsKnown bool
	again      bool
}

type taskLookups struct {
	mu      sync.Mutex
	pending map[string]map[*session]bool
	noCards map[string]map[*session]bool
	running map[string]bool
	failed  map[string]int
	cards   cardcall.Cards
}

type backlogPage struct {
	Tasks []struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	} `json:"tasks"`
}

func (a *app) wantTasks(workspaceID string, s *session) {
	t := &a.taskLookups
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending == nil {
		t.pending, t.noCards, t.running = map[string]map[*session]bool{}, map[string]map[*session]bool{}, map[string]bool{}
		t.failed = map[string]int{}
	}
	a.lookupLocked(workspaceID, map[*session]bool{s: true})
}

func (a *app) lookupLocked(workspaceID string, sessions map[*session]bool) {
	t := &a.taskLookups
	if t.pending[workspaceID] == nil {
		t.pending[workspaceID] = map[*session]bool{}
	}
	maps.Copy(t.pending[workspaceID], sessions)
	if !t.running[workspaceID] {
		t.running[workspaceID] = true
		go a.lookupTasks(workspaceID)
	}
}

func (a *app) cardsEvent(ev pluginsdk.Event) {
	changed, ok := factoryapi.RefsEvent(ev)
	if !ok {
		return
	}
	t := &a.taskLookups
	t.mu.Lock()
	defer t.mu.Unlock()
	for workspaceID, sessions := range t.noCards {
		if changed == "" || changed == workspaceID {
			delete(t.noCards, workspaceID)
			a.lookupLocked(workspaceID, sessions)
		}
	}
	own := a.host.Own("follow the cards of questions")
	go t.cards.Event(own, ev, func(ws string, before, after *factoryapi.Refs) {
		if !reflect.DeepEqual(before, after) {
			a.cardNeeds.people.moved(own, ws)
		}
	})
}

func (t *taskLookups) keepLocked(workspaceID string, sessions map[*session]bool) {
	if t.noCards[workspaceID] == nil {
		t.noCards[workspaceID] = map[*session]bool{}
	}
	maps.Copy(t.noCards[workspaceID], sessions)
}

func (a *app) lookupTasks(workspaceID string) {
	t := &a.taskLookups
	for {
		t.mu.Lock()
		batch := t.pending[workspaceID]
		delete(t.pending, workspaceID)
		if len(batch) == 0 {
			delete(t.running, workspaceID)
			t.mu.Unlock()
			return
		}
		t.mu.Unlock()
		found, err := a.numbered(workspaceID)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: task links:", err)
			t.mu.Lock()
			delete(t.running, workspaceID)
			t.keepLocked(workspaceID, batch)
			if n := t.failed[workspaceID]; n < len(taskRetries) {
				t.failed[workspaceID] = n + 1
				time.AfterFunc(taskRetries[n], func() {
					t.mu.Lock()
					defer t.mu.Unlock()
					sessions := t.noCards[workspaceID]
					delete(t.noCards, workspaceID)
					a.lookupLocked(workspaceID, sessions)
				})
			}
			t.mu.Unlock()
			return
		}
		t.mu.Lock()
		delete(t.failed, workspaceID)
		if found.again {
			t.keepLocked(workspaceID, batch)
		} else {
			maps.Copy(batch, t.noCards[workspaceID])
			delete(t.noCards, workspaceID)
		}
		t.mu.Unlock()
		for s := range batch {
			s.setNumbered(found)
		}
	}
}

func (a *app) numbered(workspaceID string) (numbered, error) {
	tasks, err := a.taskTitles(workspaceID)
	if err != nil {
		return numbered{}, err
	}
	ctx, cancel := context.WithTimeout(a.host.Own("read the titles of tasks"), taskLookupTimeout)
	defer cancel()
	refs, err := a.taskLookups.cards.Refresh(ctx, workspaceID)
	if err != nil {
		if !factoryapi.Off(err) {
			fmt.Fprintln(os.Stderr, "agents: card links:", err)
		}
		return numbered{tasks: tasks, again: !factoryapi.Off(err)}, nil
	}
	cards := make(map[int]cardLink, len(refs.Cards))
	for _, c := range refs.Cards {
		cards[c.Number] = cardLink{ID: c.ID, Title: c.Title}
	}
	return numbered{tasks: tasks, cards: cards, cardsKnown: true}, nil
}

func (a *app) taskTitles(workspaceID string) (map[int]string, error) {
	ctx, cancel := context.WithTimeout(a.host.Own("read the titles of tasks"), taskLookupTimeout)
	defer cancel()
	var page backlogPage
	err := a.host.RunCommand(ctx, backlogListCmd, workspaceID, map[string]any{"since": "", "slim": true}, &page)
	if err != nil && !factoryapi.Off(err) {
		return nil, err
	}
	titles := make(map[int]string, len(page.Tasks))
	for _, task := range page.Tasks {
		titles[task.ID] = task.Title
	}
	return titles, nil
}

func (a *app) revealTask(ctx context.Context, workspaceID string, id int) error {
	err := a.host.RunCommand(ctx, backlogRevealCmd, workspaceID, map[string]int{"id": id}, nil)
	if err != nil && strings.Contains(err.Error(), taskNotFound) {
		return nil
	}
	return err
}

func (s *session) setNumbered(found numbered) {
	s.mu.Lock()
	known := numbered{tasks: map[int]string{}, cards: map[int]cardLink{}, cardsKnown: found.cardsKnown}
	cards := found.cards
	if found.again {
		cards = s.numbered.cards
	}
	changed := false
	for _, en := range s.entries {
		for _, n := range en.links {
			if title, ok := found.tasks[n.ID]; ok {
				known.tasks[n.ID] = title
			}
			if card, ok := cards[n.ID]; ok {
				known.cards[n.ID] = card
			}
		}
	}
	first := s.numbered.tasks == nil
	s.numbered = known
	for _, en := range s.entries {
		switch {
		case len(en.links) == 0:
		case s.linkTasksLocked(en):
			changed = true
		case first:
			s.touch(en)
		}
	}
	deleted := s.deleted
	s.mu.Unlock()
	if changed && !deleted {
		s.changed(changeLinks, false)
	}
}

func (s *session) findTasksLocked(en *entry) {
	en.links = docrender.Numbers([]byte(en.Text))
	if len(en.links) > 0 {
		s.tasksWanted = true
	}
	s.linkTasksLocked(en)
}

func (s *session) linkTasksLocked(en *entry) bool {
	bare := docrender.BareLoneTask
	if s.rec.aboutCard() != nil {
		bare = docrender.BareCard
	}
	known := s.numbered
	tasks, cards := docrender.Split(docrender.Lookup{
		Bare:       bare,
		CardsKnown: known.cardsKnown,
		Task: func(id int) (string, bool) {
			title, ok := known.tasks[id]
			return title, ok
		},
		Card: func(number int) (docrender.Target, bool) {
			card, ok := known.cards[number]
			return docrender.Target{Card: card.ID, Title: card.Title}, ok
		},
	}.Pick(en.links))
	if maps.Equal(tasks, en.TaskLinks) && maps.Equal(cards, en.CardLinks) {
		return false
	}
	en.TaskLinks, en.CardLinks = tasks, cards
	s.touch(en)
	return true
}

func (s *session) askTasksLocked() {
	if s.tasksWanted && s.wantTasks != nil {
		s.tasksWanted = false
		s.wantTasks()
	}
}

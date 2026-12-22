package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/docrender"
)

const (
	backlogListCmd    = cmdid.BacklogList
	backlogRevealCmd  = cmdid.BacklogReveal
	factoryCardsCmd   = cmdid.FactoryCards
	taskNotFound      = "task not found"
	unknownCommand    = "unknown command"
	cardPath          = "/card/"
	taskLookupTimeout = 10 * time.Second
)

const (
	noWord numberWord = iota
	cardWord
	taskWord
	bothWords
)

var (
	numberWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:(cards?|карточ\p{L}*)|tasks?|backlog|задач\p{L}*|б[эе]клог\p{L}*)[\s*_]+(#\d+(?:[*_]*(?:\s*[,–-]\s*|\s+(?:and|or|и|или)\s+)[*_]*#\d+)*)`)
	numberToken = regexp.MustCompile(`#(\d+)`)
)

type numberWord int

type cardLink struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type numbered struct {
	tasks map[int]string
	cards map[int]cardLink
}

type taskLookups struct {
	mu      sync.Mutex
	pending map[string]map[*session]bool
	running map[string]bool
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
		t.pending, t.running = map[string]map[*session]bool{}, map[string]bool{}
	}
	if t.pending[workspaceID] == nil {
		t.pending[workspaceID] = map[*session]bool{}
	}
	t.pending[workspaceID][s] = true
	if !t.running[workspaceID] {
		t.running[workspaceID] = true
		go a.lookupTasks(workspaceID)
	}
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
			t.mu.Unlock()
			return
		}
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
	cards, err := a.cardTitles(workspaceID)
	return numbered{tasks: tasks, cards: cards}, err
}

func (a *app) lookupNumbers(command, workspaceID string, args, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), taskLookupTimeout)
	defer cancel()
	err := a.host.RunCommand(ctx, command, workspaceID, args, out)
	if err != nil && strings.Contains(err.Error(), unknownCommand) {
		return nil
	}
	return err
}

func (a *app) cardTitles(workspaceID string) (map[int]cardLink, error) {
	var list []struct {
		cardLink
		Number int `json:"number"`
	}
	if err := a.lookupNumbers(factoryCardsCmd, workspaceID, map[string]any{"slim": true}, &list); err != nil {
		return nil, err
	}
	cards := make(map[int]cardLink, len(list))
	for _, c := range list {
		cards[c.Number] = c.cardLink
	}
	return cards, nil
}

func (a *app) taskTitles(workspaceID string) (map[int]string, error) {
	var page backlogPage
	if err := a.lookupNumbers(backlogListCmd, workspaceID, map[string]any{"since": "", "slim": true}, &page); err != nil {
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
	known := numbered{tasks: map[int]string{}, cards: map[int]cardLink{}}
	changed := false
	for _, en := range s.entries {
		for _, id := range en.taskIDs {
			if title, ok := found.tasks[id]; ok {
				known.tasks[id] = title
			}
			if card, ok := found.cards[id]; ok {
				known.cards[id] = card
			}
		}
	}
	first := s.numbered.tasks == nil
	s.numbered = known
	for _, en := range s.entries {
		switch {
		case len(en.taskIDs) == 0:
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
	en.taskIDs = docrender.TaskIDs([]byte(en.Text))
	en.numberWords = nil
	if len(en.taskIDs) > 0 {
		s.tasksWanted = true
		en.numberWords = wordsBefore(en.Text)
	}
	s.linkTasksLocked(en)
}

func (s *session) linkTasksLocked(en *entry) bool {
	var tasks map[string]string
	var cards map[string]cardLink
	for _, id := range en.taskIDs {
		card, isCard := s.numbered.cards[id]
		title, isTask := s.numbered.tasks[id]
		word := en.numberWords[id]
		switch {
		case isCard && (word == cardWord || word != taskWord && s.rec.Card != nil):
			if cards == nil {
				cards = map[string]cardLink{}
			}
			cards[strconv.Itoa(id)] = card
		case isTask && (!isCard || word == taskWord):
			if tasks == nil {
				tasks = map[string]string{}
			}
			tasks[strconv.Itoa(id)] = title
		}
	}
	if maps.Equal(tasks, en.TaskLinks) && maps.Equal(cards, en.CardLinks) {
		return false
	}
	en.TaskLinks, en.CardLinks = tasks, cards
	s.touch(en)
	return true
}

func wordsBefore(text string) map[int]numberWord {
	words := map[int]numberWord{}
	for _, m := range numberWords.FindAllStringSubmatch(text, -1) {
		word := taskWord
		if m[1] != "" {
			word = cardWord
		}
		for _, token := range numberToken.FindAllStringSubmatch(m[2], -1) {
			if id, err := strconv.Atoi(token[1]); err == nil {
				words[id] |= word
			}
		}
	}
	return words
}

func (s *session) askTasksLocked() {
	if s.tasksWanted && s.wantTasks != nil {
		s.tasksWanted = false
		s.wantTasks()
	}
}

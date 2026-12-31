// Package roles keeps which agent, model and effort does each kind of work.
package roles

import (
	"context"
	"maps"
	"slices"
	"sync"

	"clubmate/plugins/agents/harness"
)

type Role string

const (
	Main      Role = "main"
	Voice     Role = "voice"
	Dictation Role = "dictation"
	Spoken    Role = "spoken"
	Summary   Role = "summary"
	Classify  Role = "classify"
	Review    Role = "review"
)

// All are the roles in the order in which a page shows them.
var All = []Role{Main, Voice, Dictation, Spoken, Summary, Classify, Review}

func (r Role) Known() bool { return slices.Contains(All, r) }

// Short says that the role writes short texts and has no session.
func (r Role) Short() bool {
	return slices.Contains([]Role{Dictation, Spoken, Summary, Classify}, r)
}

// Choice is what the user picked for a role. An empty field is Auto.
type Choice struct {
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Kept says that the choice comes from before the roles and the user has not picked it.
	Kept bool `json:"kept,omitempty"`
}

// Saved is what the store keeps.
type Saved struct {
	Roles map[Role]Choice `json:"roles"`
	// Jobs is the agent of the work that names none, from before the roles. It counts while the main agent is still Main.
	Jobs string `json:"jobs,omitempty"`
	Main string `json:"main,omitempty"`
}

type Store interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
}

const storeKey = "roles"

// Book holds the choices, their lock and their storage key.
type Book struct {
	// writing puts the changes in a line. No reader waits for the store.
	writing sync.Mutex
	store   Store

	mu      sync.RWMutex
	saved   Saved
	runners map[string]harness.TextRunner
	told    string
}

// Load reads the choices. With none stored, before says what the computer did until now.
func (b *Book) Load(ctx context.Context, store Store, before func() (Saved, error)) error {
	b.writing.Lock()
	defer b.writing.Unlock()
	b.store = store
	var saved Saved
	found, err := store.StorageGet(ctx, storeKey, &saved)
	if err != nil {
		return err
	}
	if !found {
		if saved, err = before(); err != nil {
			return err
		}
		if err := store.StorageSet(ctx, storeKey, saved); err != nil {
			return err
		}
	}
	b.put(saved)
	return nil
}

func (b *Book) put(saved Saved) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.saved = saved
}

func (b *Book) Of(role Role) Choice {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.saved.Roles[role]
}

// Jobs is the agent of the work that names none, for the main agent of now.
func (b *Book) Jobs(main string) string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.saved.Jobs != "" && b.saved.Main == main {
		return b.saved.Jobs
	}
	return main
}

func (b *Book) Set(ctx context.Context, role Role, c Choice) error {
	b.writing.Lock()
	defer b.writing.Unlock()
	b.mu.RLock()
	next := b.saved
	b.mu.RUnlock()
	next.Roles = maps.Clone(next.Roles)
	if next.Roles == nil {
		next.Roles = map[Role]Choice{}
	}
	next.Roles[role] = c
	if role == Main && c.Agent != next.Main {
		next.Jobs, next.Main = "", ""
	}
	if err := b.store.StorageSet(ctx, storeKey, next); err != nil {
		return err
	}
	b.put(next)
	return nil
}

// News keeps the last words that were told, and says whether these differ.
func (b *Book) News(words string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.told == words {
		return false
	}
	b.told = words
	return true
}

// Runner keeps one runner for each agent, since a runner holds what got warm.
func (b *Book) Runner(agent string, create func() harness.TextRunner) harness.TextRunner {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.runners[agent]
	if r == nil {
		r = create()
		if b.runners == nil {
			b.runners = map[string]harness.TextRunner{}
		}
		b.runners[agent] = r
	}
	return r
}

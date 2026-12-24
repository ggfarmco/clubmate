package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	memoryTimeout  = 2 * time.Second
	notesWait      = 4 * time.Second
	notesRetry     = 30 * time.Second
	notesNotLoaded = "Notes not loaded: the memory plugin is not ready"
	opPut          = "put"
	opRemove       = "remove"
	migratePrefix  = "migrate:"

	memoryReadyTopic = "memory.ready"
	memorySource     = "plugin:memory"
)

var errMemoryNotReady = errors.New("memory plugin not ready, try again")

type noteOp struct {
	Agent string `json:"agent"`
	Op    string `json:"op"`
	Note
}

type notesReply struct {
	Notes   map[string][]Note `json:"notes"`
	Applied *applyReply       `json:"applied"`
}

type applyReply struct {
	Notes map[string][]Note `json:"notes"`
	Meta  string            `json:"meta"`
}

type agentView struct {
	Agent
	Memory []Note `json:"memory"`
	Moved  *bool  `json:"memoryMigrated,omitempty"`
}

type noteCache struct {
	mu      sync.RWMutex
	notes   map[string][]Note
	tried   map[string]time.Time
	loaded  map[string]bool
	writes  int
	writing chan struct{}
}

type dayNotes struct{ a *app }

var _ dayretro.Notes = dayNotes{}

func (n dayNotes) Read(ctx context.Context, ws string, agents []string) (map[string][]Note, error) {
	got, err := n.a.fetchNotes(ctx, ws, agents, "")
	return got.Notes, err
}

func (n dayNotes) Change(ctx context.Context, ws string, agents []string, opID string, limit time.Duration, fn func(notes map[string][]Note) (string, error)) (string, error) {
	out, _, err := n.a.changeNotesWithin(ctx, ws, agents, opID, cmp.Or(limit, memoryTimeout), fn)
	return out.Meta, err
}

func newNoteCache() *noteCache {
	return &noteCache{notes: map[string][]Note{}, tried: map[string]time.Time{}, loaded: map[string]bool{}, writing: make(chan struct{}, 1)}
}

func (c *noteCache) lockWrites(ctx context.Context) (func(), error) {
	ctx, cancel := context.WithTimeout(ctx, notesWait)
	defer cancel()
	select {
	case c.writing <- struct{}{}:
		return func() { <-c.writing }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w (another note change is still running)", errMemoryNotReady)
	}
}

func (c *noteCache) get(agent string) ([]Note, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	n, ok := c.notes[agent]
	return slices.Clone(n), ok
}

func (c *noteCache) set(notes map[string][]Note) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes++
	c.keepLocked(notes)
}

func (c *noteCache) writeCount() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.writes
}

func (c *noteCache) setRead(notes map[string][]Note, writes int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.writes == writes && c.keepLocked(notes)
}

func (c *noteCache) keepLocked(notes map[string][]Note) bool {
	changed := false
	for ag, n := range notes {
		old, ok := c.notes[ag]
		if ok && slices.EqualFunc(old, n, dayretro.SameNote) {
			continue
		}
		c.notes[ag], changed = slices.Clone(n), true
	}
	return changed
}

func (c *noteCache) due(ws string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if last, ok := c.tried[ws]; c.loaded[ws] || ok && now.Sub(last) < notesRetry {
		return false
	}
	c.tried[ws], c.loaded[ws] = now, true
	return true
}

func (c *noteCache) markFailed(ws string) {
	c.mu.Lock()
	delete(c.loaded, ws)
	c.mu.Unlock()
}

func (c *noteCache) unload(ws string) {
	c.mu.Lock()
	delete(c.loaded, ws)
	delete(c.tried, ws)
	c.mu.Unlock()
}

func (c *noteCache) reload() {
	c.mu.Lock()
	clear(c.loaded)
	clear(c.tried)
	c.mu.Unlock()
}

func memoryError(err error) error {
	switch msg := err.Error(); {
	case strings.Contains(msg, errMemoryFull.Error()):
		return errMemoryFull
	case strings.Contains(msg, errNoteNotFound.Error()):
		return errNoteNotFound
	case strings.Contains(msg, errNoteText.Error()):
		return errNoteText
	case strings.Contains(msg, "invalid_params"), strings.Contains(msg, "only the agents or factory plugin"):
		return err
	}
	return fmt.Errorf("%w (%v)", errMemoryNotReady, err)
}

func (a *app) fetchNotes(ctx context.Context, ws string, agents []string, opID string) (notesReply, error) {
	out := notesReply{Notes: map[string][]Note{}}
	var moved []string
	for _, id := range agents {
		ag, ok := a.store.agent(ws, id)
		if !ok {
			return notesReply{}, errAgentNotFound
		}
		if ag.NotesMoved {
			moved = append(moved, id)
		} else {
			out.Notes[id] = slices.Clone(ag.Frozen)
		}
	}
	if len(moved) == 0 && opID == "" {
		return out, nil
	}
	writes := a.notes.writeCount()
	got, err := a.readNotes(ctx, ws, moved, opID)
	if err != nil {
		return notesReply{}, err
	}
	for _, id := range moved {
		out.Notes[id] = got.Notes[id]
	}
	out.Applied = got.Applied
	if a.notes.setRead(got.Notes, writes) {
		a.touch(ws, "", "")
	}
	return out, nil
}

func (a *app) readNotes(ctx context.Context, ws string, agents []string, opID string) (notesReply, error) {
	ctx, cancel := context.WithTimeout(ctx, memoryTimeout)
	defer cancel()
	var got notesReply
	if err := a.host.RunCommand(ctx, cmdid.MemoryNotes, ws, map[string]any{"agents": agents, "opId": opID}, &got); err != nil {
		return notesReply{}, memoryError(err)
	}
	return got, nil
}

func (a *app) notesOf(ctx context.Context, ws, agent string) ([]Note, error) {
	got, err := a.fetchNotes(ctx, ws, []string{agent}, "")
	if err != nil {
		return nil, err
	}
	return got.Notes[agent], nil
}

func (a *app) promptNotes(ctx context.Context, ws, agent string) []Note {
	notes, err := a.notesOf(ctx, ws, agent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: notes of %s: %v\n", agent, err)
	}
	return dayretro.ShownNotes(notes)
}

func (a *app) applyNotes(ctx context.Context, ws, opID string, ops []noteOp, meta string, limit time.Duration) (applyReply, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out applyReply
	if err := a.host.RunCommand(ctx, cmdid.MemoryApply, ws, map[string]any{"opId": opID, "ops": ops, "meta": meta}, &out); err != nil {
		return applyReply{}, memoryError(err)
	}
	a.notes.set(out.Notes)
	a.touch(ws, "", "")
	return out, nil
}

func (a *app) changeNotes(ctx context.Context, ws string, agents []string, opID string, fn func(nb map[string][]Note) (string, error)) (applyReply, bool, error) {
	return a.changeNotesWithin(ctx, ws, agents, opID, memoryTimeout, fn)
}

func (a *app) changeNotesWithin(ctx context.Context, ws string, agents []string, opID string, limit time.Duration, fn func(nb map[string][]Note) (string, error)) (applyReply, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, notesWait-memoryTimeout+limit)
	defer cancel()
	for _, id := range agents {
		if err := a.moveAgentNotes(ctx, ws, id); err != nil {
			return applyReply{}, false, err
		}
	}
	unlock, err := a.notes.lockWrites(ctx)
	if err != nil {
		return applyReply{}, false, err
	}
	defer unlock()
	cur, err := a.fetchNotes(ctx, ws, agents, opID)
	if err != nil {
		return applyReply{}, false, err
	}
	if cur.Applied != nil {
		return *cur.Applied, true, nil
	}
	nb := make(map[string][]Note, len(cur.Notes))
	for id, n := range cur.Notes {
		nb[id] = slices.Clone(n)
	}
	meta, err := fn(nb)
	if err != nil {
		return applyReply{}, false, err
	}
	var ops []noteOp
	for _, id := range agents {
		ops = append(ops, noteDiff(id, cur.Notes[id], nb[id])...)
	}
	if len(ops) == 0 && opID == "" {
		return applyReply{Notes: nb, Meta: meta}, false, nil
	}
	out, err := a.applyNotes(ctx, ws, opID, ops, meta, limit)
	return out, false, err
}

func noteDiff(agent string, old, next []Note) []noteOp {
	var ops []noteOp
	for _, n := range old {
		if !slices.ContainsFunc(next, func(x Note) bool { return x.ID == n.ID }) {
			ops = append(ops, noteOp{Agent: agent, Op: opRemove, Note: Note{ID: n.ID}})
		}
	}
	for _, n := range next {
		i := slices.IndexFunc(old, func(x Note) bool { return x.ID == n.ID })
		if i < 0 || !dayretro.SameNote(old[i], n) {
			ops = append(ops, noteOp{Agent: agent, Op: opPut, Note: n})
		}
	}
	return ops
}

func (a *app) moveAgentNotes(ctx context.Context, ws, id string) error {
	if ag, ok := a.store.agent(ws, id); ok && ag.NotesMoved {
		return nil
	}
	unlock, err := a.notes.lockWrites(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	ag, ok := a.store.agent(ws, id)
	if !ok {
		return errAgentNotFound
	}
	if ag.NotesMoved {
		return nil
	}
	if len(ag.Frozen) > 0 {
		ops := make([]noteOp, 0, len(ag.Frozen))
		for _, n := range ag.Frozen {
			ops = append(ops, noteOp{Agent: id, Op: opPut, Note: n})
		}
		if _, err := a.applyNotes(ctx, ws, migratePrefix+ws+":"+id, ops, "", memoryTimeout); err != nil {
			return err
		}
	}
	_, err = a.store.mutateAgents(ctx, ws, []string{id}, "", func(m map[string]*Agent, _ *Retro) error {
		m[id].NotesMoved = true
		return nil
	})
	return err
}

func (a *app) memoryReady() {
	a.notes.reload()
	for _, ws := range a.store.workspaces() {
		a.poke(ws)
	}
}

func (a *app) moveNotes(ctx context.Context, ws string) {
	if !a.notes.due(ws, a.now()) {
		return
	}
	var ids []string
	failed := false
	if err := a.dropGoneNotes(ctx, ws); err != nil {
		fmt.Fprintf(os.Stderr, "factory: drop the notes of deleted agents: %v\n", err)
		failed = true
	}
	for _, ag := range a.store.agents(ws) {
		if err := a.moveAgentNotes(ctx, ws, ag.ID); err != nil {
			fmt.Fprintf(os.Stderr, "factory: move the notes of %s: %v\n", ag.ID, err)
			failed = true
			if errors.Is(err, errMemoryNotReady) {
				break
			}
			continue
		}
		ids = append(ids, ag.ID)
	}
	if len(ids) > 0 {
		if _, err := a.fetchNotes(ctx, ws, ids, ""); err != nil {
			fmt.Fprintf(os.Stderr, "factory: read the notes: %v\n", err)
			failed = true
		}
	}
	if failed {
		a.notes.markFailed(ws)
	}
}

func (a *app) dropGoneNotes(ctx context.Context, ws string) error {
	keys, err := a.store.h.StorageList(ctx, goneNotesKey(ws, ""))
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := a.dropNotes(ctx, ws, strings.TrimPrefix(key, goneNotesKey(ws, ""))); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) dropNotes(ctx context.Context, ws, agent string) error {
	if kept, err := a.store.keepNotes(ctx, ws, agent); kept || err != nil {
		return err
	}
	unlock, err := a.notes.lockWrites(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	got, err := a.readNotes(ctx, ws, []string{agent}, "")
	if err != nil {
		return err
	}
	if ops := noteDiff(agent, got.Notes[agent], nil); len(ops) > 0 {
		if _, err := a.applyNotes(ctx, ws, "", ops, "", memoryTimeout); err != nil {
			return err
		}
	}
	return a.store.h.StorageDelete(ctx, goneNotesKey(ws, agent))
}

func (a *app) profileNotes(ag Agent) ([]Note, bool) {
	if notes, ok := a.notes.get(ag.ID); ok {
		return notes, true
	}
	if !ag.NotesMoved {
		return slices.Clone(ag.Frozen), true
	}
	return nil, false
}

func (a *app) viewAgent(ag Agent) agentView {
	notes, _ := a.profileNotes(ag)
	if notes == nil {
		notes = []Note{}
	}
	return agentView{Agent: ag, Memory: notes}
}

func (a *app) viewAgents(list []Agent) []agentView {
	out := make([]agentView, 0, len(list))
	for _, ag := range list {
		out = append(out, a.viewAgent(ag))
	}
	return out
}

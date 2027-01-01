package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
)

const (
	actRewind    = "rewind"
	rewindCursor = "before:"
)

var (
	errNoRewindTurn  = errors.New("no prompt with that turn number in this session")
	errNoRewindPoint = errors.New("this message has no rewind point: only a Claude session can rewind, and not to its first message, a slash command or a message sent before Clubmate restarted the agent")
	errRewindWorking = errors.New("the agent is working or runs a background task: stop it first, then rewind")
)

type rewindPoint struct{ cursor, thread string }

func (t *turnQueueSection) forgetReplaced() { t.replaced = rewindPoint{} }

type rewindArgs struct {
	Session string `json:"session"`
	Turn    int    `json:"turn"`
}

type rewindReply struct {
	Session string `json:"session"`
	Turn    int    `json:"turn"`
	Text    string `json:"text"`
}

// applyCursor stores or takes back the rewind point that the agent announced. It tells touch each entry that it changed.
func applyCursor(entries []*entry, turn int, payload json.RawMessage, touch func(*entry)) {
	var u harness.CursorUpdate
	if json.Unmarshal(payload, &u) != nil || u.CursorID == "" {
		return
	}
	if u.Capabilities == nil || u.Capabilities.Fork == nil {
		for _, en := range entries {
			if en.cursor == u.CursorID {
				en.cursor = ""
				touch(en)
			}
		}
		return
	}
	if !strings.HasPrefix(u.CursorID, rewindCursor) {
		return
	}
	var last *entry
	for _, en := range slices.Backward(entries) {
		if en.Kind == entryUser {
			last = en
			break
		}
	}
	if last == nil || last.ID != promptEntryID(turn) || last.cursor != "" || strings.HasPrefix(strings.TrimSpace(last.Text), "/") {
		return
	}
	last.cursor = u.CursorID
	touch(last)
}

// takeCursor gives the first prompt after a rewind the point of the prompt it replaces: the agent gives it none, and the
// history before both is the same.
func takeCursor(en *entry, text string, replaced *rewindPoint) {
	// A steered prompt and a gate message have ids of their own.
	if replaced.cursor == "" || en.ID != promptEntryID(en.Turn) || strings.HasPrefix(strings.TrimSpace(text), "/") {
		return
	}
	en.cursor, en.cursorThread = replaced.cursor, replaced.thread
	*replaced = rewindPoint{}
}

func reindex(index map[string]int, entries []*entry) {
	clear(index)
	for i, en := range entries {
		index[key(en.Kind, en.ID)] = i
	}
}

func (s *session) applyRewound(payload json.RawMessage) {
	var u harness.SessionRewound
	if json.Unmarshal(payload, &u) != nil || u.CursorID == "" {
		return
	}
	i := slices.IndexFunc(s.entries, func(en *entry) bool { return en.Kind == entryUser && en.cursor == u.CursorID })
	if i < 0 {
		return
	}
	from := s.entries[i].Turn
	s.rec.replaced = rewindPoint{cursor: u.CursorID, thread: cmp.Or(s.entries[i].cursorThread, u.Thread)}
	for _, en := range s.entries {
		if en.cursor != "" && en.cursorThread == "" {
			en.cursorThread = u.Thread
		}
	}
	s.entries = slices.DeleteFunc(s.entries, func(en *entry) bool { return en.Turn >= from })
	reindex(s.index, s.entries)
	for id, turn := range s.openTools {
		if turn >= from {
			delete(s.openTools, id)
		}
	}
	s.turns = slices.DeleteFunc(s.turns, func(t turnInfo) bool { return t.Turn >= from })
	s.work.Rewind(from)
	s.rewoundAt = s.stampLocked()
	s.rec.awaitDoc(s.waitingPress())
}

func (a *app) rewindCommand(ctx context.Context, cmd pluginsdk.CommandRun, args rewindArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	return a.rewind(ctx, s, args.Turn, "")
}

func (a *app) rewind(ctx context.Context, s *session, turn int, device string) (rewindReply, error) {
	s.mu.Lock()
	s.loadLocked()
	var cursor, thread, text string
	i, found := s.index[key(entryUser, promptEntryID(turn))]
	if found {
		cursor, thread, text = s.entries[i].cursor, s.entries[i].cursorThread, s.entries[i].Text
	}
	working := s.busyLocked()
	s.mu.Unlock()
	switch {
	case !found:
		return rewindReply{}, fmt.Errorf("%w: %d", errNoRewindTurn, turn)
	case cursor == "":
		return rewindReply{}, errNoRewindPoint
	case working:
		return rewindReply{}, errRewindWorking
	}
	p, agentID, err := a.liveProc(s)
	if err != nil {
		return rewindReply{}, err
	}
	if !p.caps.Fork {
		return rewindReply{}, errNoRewindPoint
	}
	if err := a.forkBefore(ctx, s, p, cmp.Or(thread, agentID), cursor); err != nil {
		return rewindReply{}, err
	}
	s.mu.Lock()
	s.rec.giveBack(sdui.Returned{Text: text, Device: device})
	s.mu.Unlock()
	logError("save the text of the rewound message", a.notes.save(ctx, s))
	s.changed(changeUpdate, true)
	time.AfterFunc(returnedForDevice, func() { s.changed(changeUpdate, false) })
	return rewindReply{Session: s.snapshot().ID, Turn: turn, Text: text}, nil
}

func (a *app) rewindAct(ctx context.Context, s *session, ev pluginsdk.UIEvent) error {
	var v reviewValue
	if err := decode(ev.Value, &v); err != nil {
		return err
	}
	_, err := a.rewind(ctx, s, v.Turn, ev.By.Device)
	return err
}

// forkBefore moves the session to a copy of thread that ends before cursor. Claude cannot cut a thread for a client of
// ACP v1, so the session takes a new one. The old one stays on disk: the older cursors point into it.
func (a *app) forkBefore(ctx context.Context, s *session, p *agentProc, thread, cursor string) error {
	// A turn that starts now waits here and then runs on the new thread.
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	rec := s.snapshot()
	mode, values := s.settings()
	sp, hookDir := a.sessionParams(ctx, rec)
	slots := a.resources.Enabled()
	in := p.openInput(rec, sp, extraDirs(ctx, a.host, p, rec))
	in.Fork, in.Cursor = thread, cursor
	dial, cancel := context.WithTimeout(ctx, attachTimeout)
	defer cancel()
	opened, err := p.conn.Open(dial, in)
	if err != nil {
		return err
	}
	old := rec.AgentSessionID
	if !p.register(opened.SessionID, s) {
		a.closeThread(p, opened.SessionID)
		return errClosed
	}
	p.unregister(old)
	a.closeThread(p, old)
	s.mu.Lock()
	s.hookLocked(hookDir, slots)
	s.recordLocked(s.actor(), kindNew, opened.Record)
	s.recordLocked(actorClubmate, kindUpdate, harness.SessionRewound{SessionUpdate: harness.UpdateSessionRewound, CursorID: cursor, Thread: old})
	s.mu.Unlock()
	a.notes.persist(ctx, s)
	return a.resumeModes(ctx, s, p, s.snapshot(), hookDir, opened.Record, mode, values)
}

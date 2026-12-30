package main

import (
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
	errNoRewindPoint = errors.New("this message has no rewind point: only a Claude session on claude-agent-acp 0.118.0 or later can rewind, and not to its first message, a slash command or a message sent before Clubmate restarted the agent")
	errRewindWorking = errors.New("the agent is working: stop the turn first, then rewind")
)

type rewindArgs struct {
	Session string `json:"session"`
	Turn    int    `json:"turn"`
}

type rewindReply struct {
	Session string `json:"session"`
	Turn    int    `json:"turn"`
	Text    string `json:"text"`
}

func (s *session) applyCursor(turn int, payload json.RawMessage) {
	var u harness.CursorUpdate
	if json.Unmarshal(payload, &u) != nil || u.CursorID == "" {
		return
	}
	if u.Capabilities == nil || u.Capabilities.Rewind == nil {
		for _, en := range s.entries {
			if en.cursor == u.CursorID {
				en.cursor = ""
				s.touch(en)
			}
		}
		return
	}
	if !strings.HasPrefix(u.CursorID, rewindCursor) {
		return
	}
	var last *entry
	for _, en := range slices.Backward(s.entries) {
		if en.Kind == entryUser {
			last = en
			break
		}
	}
	if last == nil || last.ID != promptEntryID(turn) || last.cursor != "" || strings.HasPrefix(strings.TrimSpace(last.Text), "/") {
		return
	}
	last.cursor = u.CursorID
	s.touch(last)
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
	var cursor, text string
	i, found := s.index[key(entryUser, promptEntryID(turn))]
	if found {
		cursor, text = s.entries[i].cursor, s.entries[i].Text
	}
	working := s.workingLocked()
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
	r, ok := p.conn.(harness.Rewinder)
	if !ok {
		return rewindReply{}, errNoRewindPoint
	}
	if err := r.Rewind(ctx, agentID, cursor); err != nil {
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

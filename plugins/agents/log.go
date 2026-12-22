package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"clubmate/plugins/agents/acp"
)

const (
	coalesceDelay = 2 * time.Second
	coalesceLimit = 64 << 10
	behindLimit   = 8 << 20
	sessionsDir   = "sessions"
	logExt        = ".jsonl"

	kindUpdate     = "session/update"
	kindNew        = "session/new"
	kindResume     = "session/resume"
	kindPrompt     = "session/prompt"
	kindCancel     = "session/cancel"
	kindClose      = "session/close"
	kindSetMode    = "session/set_mode"
	kindSetConfig  = "session/set_config_option"
	kindPermission = "session/request_permission"
	kindAnswer     = "permission"
	kindCheckpoint = "checkpoint"
	kindCommits    = "commits"
	kindTurnEnd    = "turn_end"
	kindPresented  = "doc_presented"
	kindError      = "error"

	actorUser     = "user"
	actorClubmate = "clubmate"
)

var chunkIDFields = map[string]string{acp.UpdateCompactionChunk: "compactionId"}

type envelope struct {
	Workspace     string          `json:"workspace"`
	Worktree      string          `json:"worktree"`
	Session       string          `json:"session"`
	ParentSession string          `json:"parentSession"`
	Role          string          `json:"role"`
	Turn          int             `json:"turn"`
	Seq           int64           `json:"seq"`
	Actor         string          `json:"actor"`
	TS            time.Time       `json:"ts"`
	Kind          string          `json:"kind"`
	Payload       json.RawMessage `json:"payload"`
	AgentSession  string          `json:"agentSession,omitempty"`
}

type pendingChunk struct {
	env       envelope
	update    string
	messageID string
	text      strings.Builder
}

type eventLog struct {
	mu      sync.Mutex
	path    string
	file    *os.File
	seq     int64
	pending *pendingChunk
	timer   *time.Timer
	last    *envelope
	removed bool

	behind      [][]byte
	behindSize  int
	behindDrops int
	behindErr   error
	behindSaid  bool
	torn        bool
	sized       bool
	length      int64
	writeFault  func() error
}

func logPath(stateDir, session string) string {
	return filepath.Join(stateDir, sessionsDir, session+logExt)
}

func newEventLog(path string) *eventLog {
	return &eventLog{path: path}
}

func (l *eventLog) write(e envelope) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	l.appendLocked(e)
	return l.seq
}

func (l *eventLog) high() int64 {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pending != nil {
		return l.seq + 1
	}
	return l.seq
}

func (l *eventLog) size() int64 {
	info, err := os.Stat(l.path)
	switch {
	case err == nil:
		return info.Size()
	case errors.Is(err, os.ErrNotExist):
		return 0
	}
	return -1
}

func (l *eventLog) rev() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	if !l.sized {
		n := l.size()
		if n < 0 {
			return n
		}
		l.sized, l.length = true, n
	}
	return l.length
}

func (l *eventLog) latest(e envelope) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.removed {
		l.last = &e
	}
}

func (l *eventLog) chunk(e envelope, update, messageID, text string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.removed {
		return l.seq
	}
	if p := l.pending; p != nil && (p.update != update || p.messageID != messageID || p.env.Turn != e.Turn || p.env.AgentSession != e.AgentSession) {
		l.flushChunkLocked()
	}
	if l.pending == nil {
		e.TS = time.Now().UTC()
		l.pending = &pendingChunk{env: e, update: update, messageID: messageID}
		l.timer = time.AfterFunc(coalesceDelay, l.flush)
	}
	l.pending.text.WriteString(text)
	if l.pending.text.Len() >= coalesceLimit {
		l.flushChunkLocked()
		return l.seq
	}
	return l.seq + 1
}

func (l *eventLog) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
}

func (l *eventLog) flushLocked() {
	l.drainLocked()
	l.flushChunkLocked()
	if last := l.last; last != nil {
		l.last = nil
		l.appendLocked(*last)
	}
}

func (l *eventLog) flushChunkLocked() {
	p := l.pending
	if p == nil {
		return
	}
	l.pending = nil
	l.timer.Stop()
	raw, err := chunkPayload(p.update, p.messageID, p.text.String())
	if err != nil {
		return
	}
	p.env.Payload = raw
	l.appendLocked(p.env)
}

func chunkPayload(update, id, text string) (json.RawMessage, error) {
	payload := map[string]any{"sessionUpdate": update, "content": map[string]string{"type": "text", "text": text}}
	if id != "" {
		payload[cmp.Or(chunkIDFields[update], "messageId")] = id
	}
	return json.Marshal(payload)
}

func (l *eventLog) appendLocked(e envelope) {
	if l.removed {
		return
	}
	l.seq++
	e.Seq = l.seq
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	line, err := json.Marshal(e)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: encode log entry:", err)
		return
	}
	l.behind = append(l.behind, append(line, '\n'))
	l.behindSize += len(line) + 1
	for l.behindSize > behindLimit && len(l.behind) > 1 {
		l.behindSize -= len(l.behind[0])
		l.behind = l.behind[1:]
		l.behindDrops++
	}
	l.drainLocked()
}

func (l *eventLog) drainLocked() {
	for len(l.behind) > 0 {
		if err := l.putLocked(l.behind[0]); err != nil {
			if l.behindErr == nil {
				fmt.Fprintln(os.Stderr, "agents: write log:", err)
			}
			l.behindErr = err
			return
		}
		l.behindSize -= len(l.behind[0])
		l.behind = l.behind[1:]
	}
	l.behind, l.behindSize = nil, 0
	if l.behindErr != nil {
		fmt.Fprintln(os.Stderr, "agents: write log recovered; dropped lines:", l.behindDrops)
		l.behindErr, l.behindDrops = nil, 0
	}
}

func (l *eventLog) putLocked(line []byte) error {
	if l.file == nil {
		if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		l.file = f
		l.torn = torn(f)
	}
	if l.writeFault != nil {
		if err := l.writeFault(); err != nil {
			return err
		}
	}
	if l.torn {
		line = append([]byte{'\n'}, line...)
	}
	n, err := l.file.Write(line)
	l.length += int64(n)
	if err != nil {
		l.torn = l.torn || n > 0
		return err
	}
	l.torn = false
	return nil
}

func (l *eventLog) lagFirst() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.behindSaid {
		return nil
	}
	if l.behindErr != nil {
		l.behindSaid = true
	}
	return l.behindErr
}

func torn(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return false
	}
	last := make([]byte, 1)
	_, err = f.ReadAt(last, info.Size()-1)
	return err == nil && last[0] != '\n'
}

func (l *eventLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}

func (l *eventLog) remove() error {
	l.mu.Lock()
	l.flushLocked()
	l.removed = true
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
	l.mu.Unlock()
	if err := os.Remove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (l *eventLog) replay(fn func(envelope)) error {
	return l.scan(nil, fn)
}

func (l *eventLog) scan(keep func([]byte) bool, fn func(envelope)) error {
	f, err := os.Open(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && (keep == nil || keep(line)) {
			var e envelope
			if json.Unmarshal(line, &e) == nil {
				l.mu.Lock()
				l.seq = max(l.seq, e.Seq)
				l.mu.Unlock()
				fn(e)
			}
		}
		if err != nil {
			return nil
		}
	}
}

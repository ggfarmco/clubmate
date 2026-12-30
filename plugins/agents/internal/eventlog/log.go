package eventlog

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/files"
	"clubmate/plugins/agents/harness"
)

const (
	coalesceDelay = 2 * time.Second
	coalesceLimit = 64 << 10
	behindLimit   = 8 << 20
	SessionsDir   = "sessions"
	Ext           = ".jsonl"

	KindUpdate     = "session/update"
	KindNew        = "session/new"
	KindResume     = "session/resume"
	KindPrompt     = "session/prompt"
	KindCancel     = "session/cancel"
	KindClose      = "session/close"
	KindSetMode    = "session/set_mode"
	KindSetConfig  = "session/set_config_option"
	KindPermission = "session/request_permission"
	KindAnswer     = "permission"
	KindCheckpoint = "checkpoint"
	KindCommits    = "commits"
	KindTurnEnd    = "turn_end"
	KindPresented  = "doc_presented"
	KindError      = "error"
	KindUnsent     = "prompt_unsent"

	ActorUser     = "user"
	ActorClubmate = "clubmate"
)

var chunkIDFields = map[string]string{harness.UpdateCompactionChunk: "compactionId"}

type Envelope struct {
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
	env       Envelope
	update    string
	messageID string
	text      strings.Builder
}

type Log struct {
	mu      sync.Mutex
	path    string
	file    *os.File
	seq     int64
	pending *pendingChunk
	timer   *time.Timer
	last    *Envelope
	removed bool

	behind      [][]byte
	behindSize  int
	behindDrops int
	behindErr   error
	behindSaid  bool
	torn        bool
	sized       bool
	length      int64
	WriteFault  func() error
}

func Path(stateDir, session string) string {
	return filepath.Join(stateDir, SessionsDir, session+Ext)
}

func New(path string) *Log {
	return &Log{path: path}
}

func (l *Log) Path() string {
	return l.path
}

func (l *Log) Write(e Envelope) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	l.appendLocked(e)
	return l.seq
}

func (l *Log) High() int64 {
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

func (l *Log) Size() int64 {
	info, err := os.Stat(l.path)
	switch {
	case err == nil:
		return info.Size()
	case errors.Is(err, os.ErrNotExist):
		return 0
	}
	return -1
}

func (l *Log) Rev() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	if !l.sized {
		n := l.Size()
		if n < 0 {
			return n
		}
		l.sized, l.length = true, n
	}
	return l.length
}

func (l *Log) Latest(e Envelope) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.removed {
		l.last = &e
	}
}

func (l *Log) Chunk(e Envelope, update, messageID, text string) int64 {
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
		l.timer = time.AfterFunc(coalesceDelay, l.Flush)
	}
	l.pending.text.WriteString(text)
	if l.pending.text.Len() >= coalesceLimit {
		l.flushChunkLocked()
		return l.seq
	}
	return l.seq + 1
}

func (l *Log) Flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
}

func (l *Log) flushLocked() {
	l.drainLocked()
	l.flushChunkLocked()
	if last := l.last; last != nil {
		l.last = nil
		l.appendLocked(*last)
	}
}

func (l *Log) flushChunkLocked() {
	p := l.pending
	if p == nil {
		return
	}
	l.pending = nil
	l.timer.Stop()
	raw, err := ChunkPayload(p.update, p.messageID, p.text.String())
	if err != nil {
		return
	}
	p.env.Payload = raw
	l.appendLocked(p.env)
}

func UpdateOf(raw json.RawMessage) string {
	if !bytes.Contains(raw, []byte(`"sessionUpdate"`)) {
		return ""
	}
	var head harness.UpdateHeader
	if json.Unmarshal(raw, &head) != nil {
		return ""
	}
	return head.SessionUpdate
}

func ChunkPayload(update, id, text string) (json.RawMessage, error) {
	payload := map[string]any{"sessionUpdate": update, "content": map[string]string{"type": "text", "text": text}}
	if id != "" {
		payload[cmp.Or(chunkIDFields[update], "messageId")] = id
	}
	return json.Marshal(payload)
}

func (l *Log) appendLocked(e Envelope) {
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

func (l *Log) drainLocked() {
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

func (l *Log) putLocked(line []byte) error {
	if l.file == nil {
		if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		l.file = f
		l.torn = files.EndsMidLine(f)
	}
	if l.WriteFault != nil {
		if err := l.WriteFault(); err != nil {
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

func (l *Log) LagFirst() error {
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

func (l *Log) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}

func (l *Log) MoveTo(path string) error {
	l.retire()
	return os.Rename(l.path, path)
}

func (l *Log) retire() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	l.removed = true
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}

func (l *Log) Remove() error {
	l.retire()
	if err := os.Remove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (l *Log) Replay(fn func(Envelope)) error {
	return l.Scan(nil, fn)
}

func (l *Log) Scan(keep func([]byte) bool, fn func(Envelope)) error {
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
			var e Envelope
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

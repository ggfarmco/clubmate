package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	turnDirEnv     = "CLUBMATE_VOICE_TURN_DIR"
	turnEngineEnv  = "CLUBMATE_VOICE_TURN_ENGINE"
	turnEngineReal = "onnx"
	turnReplyWait  = time.Second
)

var (
	errTurnNotReady = errors.New("the turn detector is not ready")
	errTurnStopped  = errors.New("the turn detector stopped")
)

type turnEngine interface {
	warm() error
	release()
	Ready() bool
	Failed() error
	Voice(id string, pcm []byte) (string, error)
	Turn(id string) (float64, error)
	Close(id string)
	stop()
}

type turnRequest struct {
	Op  string `json:"op"`
	ID  string `json:"id"`
	Seq int    `json:"seq,omitempty"`
	PCM []byte `json:"pcm,omitempty"`
}

type turnReply struct {
	Ev      string  `json:"ev"`
	ID      string  `json:"id"`
	Seq     int     `json:"seq"`
	Speech  string  `json:"speech"`
	Prob    float64 `json:"prob"`
	Message string  `json:"message"`
}

type procTurn struct {
	command func() (*exec.Cmd, error)
	notify  func()
	mu      sync.Mutex
	proc    *process
	held    bool
	failed  error
	closed  bool
	seq     int
	pending map[int]chan turnReply
}

func newProcTurn(command func() (*exec.Cmd, error), notify func()) *procTurn {
	return &procTurn{command: command, notify: notify, pending: map[int]chan turnReply{}}
}

func (t *procTurn) warm() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.held = true
	t.failed = nil
	_, err := t.ensure()
	if err != nil {
		t.failed = err
	}
	return err
}

func (t *procTurn) release() {
	t.mu.Lock()
	t.held = false
	p := t.proc
	t.proc = nil
	for seq, ch := range t.pending {
		close(ch)
		delete(t.pending, seq)
	}
	t.mu.Unlock()
	if p != nil {
		logf("turn detector released pid=%d", p.cmd.Process.Pid)
	}
	p.kill()
}

func (t *procTurn) stop() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	t.release()
}

func (t *procTurn) Ready() bool {
	t.mu.Lock()
	p := t.proc
	t.mu.Unlock()
	return p != nil && p.loaded.Load()
}

func (t *procTurn) Failed() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failed
}

func (t *procTurn) Voice(id string, pcm []byte) (string, error) {
	r, err := t.call(turnRequest{Op: "audio", ID: id, PCM: pcm})
	return r.Speech, err
}

func (t *procTurn) Turn(id string) (float64, error) {
	r, err := t.call(turnRequest{Op: "turn", ID: id})
	return r.Prob, err
}

func (t *procTurn) Close(id string) {
	t.mu.Lock()
	p := t.proc
	t.mu.Unlock()
	if p != nil && p.loaded.Load() {
		logError("close turn "+id, p.send(turnRequest{Op: "close", ID: id}))
	}
}

func (t *procTurn) call(req turnRequest) (turnReply, error) {
	t.mu.Lock()
	p := t.proc
	if p == nil || !p.loaded.Load() {
		t.mu.Unlock()
		return turnReply{}, errTurnNotReady
	}
	t.seq++
	req.Seq = t.seq
	ch := make(chan turnReply, 1)
	t.pending[req.Seq] = ch
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.pending, req.Seq)
		t.mu.Unlock()
	}()
	if err := p.send(req); err != nil {
		return turnReply{}, fmt.Errorf("%w: %v", errTurnStopped, err)
	}
	timer := time.NewTimer(turnReplyWait)
	defer timer.Stop()
	select {
	case r, ok := <-ch:
		if !ok {
			return turnReply{}, errTurnStopped
		}
		if r.Ev == "error" {
			return turnReply{}, errors.New(r.Message)
		}
		return r, nil
	case <-timer.C:
		return turnReply{}, fmt.Errorf("the turn detector did not answer in %s", turnReplyWait)
	}
}

func (t *procTurn) ensure() (*process, error) {
	if t.closed {
		return nil, errTurnStopped
	}
	if t.proc != nil {
		return t.proc, nil
	}
	cmd, err := t.command()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	tail := &lastLine{w: os.Stderr}
	cmd.Stderr = tail
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start the turn detector: %w", err)
	}
	logf("turn detector started pid=%d", cmd.Process.Pid)
	p := &process{cmd: cmd, stdin: stdin}
	t.proc = p
	go t.read(p, stdout, tail)
	return p, nil
}

func (t *procTurn) read(p *process, stdout io.Reader, tail *lastLine) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64<<10), maxEventLine)
	for sc.Scan() {
		var r turnReply
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			logError("turn detector event", err)
			continue
		}
		if r.Ev == "ready" {
			p.loaded.Store(true)
			p.flush()
			logf("turn detector ready")
			t.notify()
			continue
		}
		t.mu.Lock()
		ch := t.pending[r.Seq]
		if ch != nil {
			select {
			case ch <- r:
			default:
			}
		}
		t.mu.Unlock()
		if ch == nil && r.Ev == "error" {
			logError("turn detector", errors.New(r.Message))
		}
	}
	err := cmp.Or(sc.Err(), p.cmd.Wait())
	logError("turn detector exited", err)
	t.died(p, err, tail.text())
}

func (t *procTurn) died(p *process, err error, last string) {
	t.mu.Lock()
	if t.proc != p {
		t.mu.Unlock()
		return
	}
	t.proc = nil
	loaded := p.loaded.Load()
	respawn := loaded && t.held && !t.closed
	failed := !loaded && !t.closed
	if failed {
		t.failed = fmt.Errorf("the turn detector did not start: %s", cmp.Or(last, fmt.Sprint(err)))
	}
	for seq, ch := range t.pending {
		close(ch)
		delete(t.pending, seq)
	}
	t.mu.Unlock()
	if respawn {
		logError("respawn the turn detector", t.warm())
	}
	if failed {
		t.notify()
	}
}

func turnCommand() (*exec.Cmd, error) {
	uv, err := findUV()
	if err != nil {
		return nil, err
	}
	dir := os.Getenv(turnDirEnv)
	if dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(filepath.Dir(exe), "turn")
	}
	engine := cmp.Or(os.Getenv(turnEngineEnv), turnEngineReal)
	return exec.Command(uv, "run", "--script", filepath.Join(dir, "server.py"), "--engine", engine), nil
}

func allSpeech(pcm []byte) string {
	return strings.Repeat("1", (len(pcm)+turnFrameBytes-1)/turnFrameBytes)
}

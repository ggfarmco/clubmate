package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

const (
	speechRate        = 24000
	speakerTTSDirEnv  = "CLUBMATE_VOICE_TTS_DIR"
	speakerEngineEnv  = "CLUBMATE_VOICE_TTS_ENGINE"
	speakerEngineReal = "qwen"
)

var (
	errSpeakerStopped = errors.New("the speech engine stopped")
	errUnknownSpeech  = errors.New("unknown speech")
)

type speaker interface {
	warm() error
	release()
	Ready() bool
	Failed() error
	Loading() *loadProgress
	Speak(id, text string) *speechBuf
	Cancel(id string)
	stop()
}

type speechBuf struct {
	mu   sync.Mutex
	pcm  []byte
	done bool
	err  error
	wake chan struct{}
	rate *tempo
}

type speakerEvent struct {
	Ev      string `json:"ev"`
	ID      string `json:"id"`
	PCM     []byte `json:"pcm"`
	Message string `json:"message"`
	loadProgress
}

type loadProgress struct {
	Got   int64 `json:"got"`
	Total int64 `json:"total"`
	Left  int   `json:"left,omitempty"`
}

type speakRequest struct {
	Op   string `json:"op"`
	ID   string `json:"id"`
	Text string `json:"text"`
}

type procSpeaker struct {
	command func() (*exec.Cmd, error)
	notify  func()
	idle    time.Duration
	mu      sync.Mutex
	proc    *process
	streams map[string]*speechBuf
	held    bool
	failed  error
	loading *loadProgress
	unload  *time.Timer
	closed  bool
	speed   float64
}

func newSpeechBuf(speed float64) *speechBuf {
	return &speechBuf{wake: make(chan struct{}), rate: newTempo(speed)}
}

func failedSpeech(err error) *speechBuf {
	b := newSpeechBuf(1)
	b.finish(err)
	return b
}

func (b *speechBuf) add(pcm []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done {
		return
	}
	if b.rate != nil {
		pcm = b.rate.feed(pcm)
	}
	b.pcm = append(b.pcm, pcm...)
	b.signal()
}

func (b *speechBuf) finish(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done {
		return
	}
	if b.rate != nil && err == nil {
		b.pcm = append(b.pcm, b.rate.flush()...)
	}
	b.done, b.err = true, err
	b.signal()
}

func (b *speechBuf) signal() {
	close(b.wake)
	b.wake = make(chan struct{})
}

func (b *speechBuf) size() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pcm)
}

func (b *speechBuf) result() (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.done, b.err
}

func (b *speechBuf) read(ctx context.Context, offset, limit int, wait time.Duration) ([]byte, int, bool) {
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		b.mu.Lock()
		offset = min(max(offset, 0), len(b.pcm))
		if offset < len(b.pcm) || b.done {
			end := min(len(b.pcm), offset+limit)
			end -= (end - offset) % 2
			out := append([]byte(nil), b.pcm[offset:end]...)
			done := b.done && end == len(b.pcm)
			b.mu.Unlock()
			return out, end, done
		}
		wake := b.wake
		b.mu.Unlock()
		select {
		case <-wake:
		case <-deadline.C:
			return nil, offset, false
		case <-ctx.Done():
			return nil, offset, false
		}
	}
}

func newProcSpeaker(command func() (*exec.Cmd, error), notify func()) *procSpeaker {
	return &procSpeaker{command: command, notify: notify, idle: idleUnload, streams: map[string]*speechBuf{}}
}

func (s *procSpeaker) warm() error {
	s.mu.Lock()
	s.held = true
	s.failed = nil
	if s.unload != nil {
		s.unload.Stop()
		s.unload = nil
	}
	_, err := s.ensure()
	if err != nil {
		s.failed = err
	}
	s.mu.Unlock()
	return err
}

func (s *procSpeaker) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held = false
	if s.proc == nil || s.closed {
		return
	}
	if s.unload != nil {
		s.unload.Stop()
	}
	p := s.proc
	s.unload = time.AfterFunc(s.idle, func() { s.unloadIdle(p) })
}

func (s *procSpeaker) unloadIdle(p *process) {
	s.mu.Lock()
	if s.held || s.proc != p {
		s.mu.Unlock()
		return
	}
	s.proc = nil
	streams := s.streams
	s.streams = map[string]*speechBuf{}
	s.mu.Unlock()
	p.kill()
	for _, b := range streams {
		b.finish(errSpeakerStopped)
	}
}

func (s *procSpeaker) Ready() bool {
	s.mu.Lock()
	p := s.proc
	s.mu.Unlock()
	return p != nil && p.loaded.Load()
}

func (s *procSpeaker) Failed() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed
}

func (s *procSpeaker) Loading() *loadProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loading
}

func (s *procSpeaker) Speak(id, text string) *speechBuf {
	s.mu.Lock()
	p, err := s.ensure()
	if err != nil {
		s.mu.Unlock()
		return failedSpeech(err)
	}
	b := newSpeechBuf(s.speed)
	s.streams[id] = b
	s.mu.Unlock()
	if err := p.send(speakRequest{Op: "speak", ID: id, Text: text}); err != nil {
		s.drop(id)
		b.finish(fmt.Errorf("%w: %v", errSpeakerStopped, err))
	}
	return b
}

func (s *procSpeaker) Cancel(id string) {
	b := s.drop(id)
	if b == nil {
		return
	}
	b.finish(errCancelled)
	s.mu.Lock()
	p := s.proc
	s.mu.Unlock()
	logError("cancel speech "+id, p.send(idRequest{Op: "cancel", ID: id}))
}

func (s *procSpeaker) setSpeed(speed float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.speed = speed
}

func (s *procSpeaker) stop() {
	s.mu.Lock()
	s.closed = true
	p := s.proc
	if s.unload != nil {
		s.unload.Stop()
	}
	s.mu.Unlock()
	p.kill()
}

func (s *procSpeaker) drop(id string) *speechBuf {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.streams[id]
	delete(s.streams, id)
	return b
}

func (s *procSpeaker) ensure() (*process, error) {
	if s.closed {
		return nil, errSpeakerStopped
	}
	if s.proc != nil {
		return s.proc, nil
	}
	if s.failed != nil {
		return nil, s.failed
	}
	cmd, err := s.command()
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
		return nil, fmt.Errorf("start the speech engine: %w", err)
	}
	p := &process{cmd: cmd, stdin: stdin}
	s.proc = p
	go s.read(p, stdout, tail)
	return p, nil
}

func (s *procSpeaker) read(p *process, stdout io.Reader, tail *lastLine) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64<<10), maxEventLine)
	for sc.Scan() {
		var ev speakerEvent
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			logError("speech engine event", err)
			continue
		}
		s.handle(p, ev)
	}
	err := cmp.Or(sc.Err(), p.cmd.Wait())
	logError("speech engine exited", err)
	s.died(p, err, tail.text())
}

func (s *procSpeaker) handle(p *process, ev speakerEvent) {
	switch ev.Ev {
	case "loading":
		s.mu.Lock()
		s.loading = new(ev.loadProgress)
		s.mu.Unlock()
		s.notify()
		return
	case "ready":
		s.mu.Lock()
		s.loading = nil
		s.mu.Unlock()
		p.loaded.Store(true)
		p.flush()
		s.notify()
		return
	}
	s.mu.Lock()
	b := s.streams[ev.ID]
	if ev.Ev != "audio" {
		delete(s.streams, ev.ID)
	}
	s.mu.Unlock()
	if b == nil {
		if ev.Ev == "error" {
			logError("speech engine", errors.New(ev.Message))
		}
		return
	}
	switch ev.Ev {
	case "audio":
		b.add(ev.PCM)
	case "end":
		b.finish(nil)
	case "error":
		b.finish(errors.New(ev.Message))
	}
}

func (s *procSpeaker) died(p *process, err error, last string) {
	s.mu.Lock()
	if s.proc != p {
		s.mu.Unlock()
		return
	}
	s.proc, s.loading = nil, nil
	streams := s.streams
	s.streams = map[string]*speechBuf{}
	loaded := p.loaded.Load()
	respawn := loaded && s.held && !s.closed
	if !loaded && !s.closed {
		s.failed = fmt.Errorf("the speech engine did not start: %s", cmp.Or(last, fmt.Sprint(err)))
	}
	s.mu.Unlock()
	for _, b := range streams {
		b.finish(errSpeakerStopped)
	}
	if respawn {
		logError("respawn the speech engine", s.warm())
	}
	s.notify()
}

type lastLine struct {
	w    io.Writer
	mu   sync.Mutex
	line []byte
}

func (l *lastLine) Write(b []byte) (int, error) {
	l.mu.Lock()
	for _, line := range splitLines(b) {
		if len(line) > 0 {
			l.line = append(l.line[:0], line...)
		}
	}
	l.mu.Unlock()
	return l.w.Write(b)
}

func (l *lastLine) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return clip(string(l.line), 200)
}

func splitLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' || c == '\r' {
			out = append(out, b[start:i])
			start = i + 1
		}
	}
	return append(out, b[start:])
}

func ttsCommand() (*exec.Cmd, error) {
	uv, err := findUV()
	if err != nil {
		return nil, err
	}
	dir := os.Getenv(speakerTTSDirEnv)
	if dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(filepath.Dir(exe), "tts")
	}
	engine := cmp.Or(os.Getenv(speakerEngineEnv), speakerEngineReal)
	return exec.Command(uv, "run", "--script", filepath.Join(dir, "server.py"), "--engine", engine), nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

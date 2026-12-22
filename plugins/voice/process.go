package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type engineHost struct {
	mu     sync.Mutex
	proc   *process
	unload *time.Timer
	closed bool
}

type process struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	loaded atomic.Bool
	wmu    sync.Mutex
	ready  bool
	queue  [][]byte
}

func startProcess(cmd *exec.Cmd) (*process, io.Reader, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return &process{cmd: cmd, stdin: stdin}, stdout, nil
}

func readEvents[E any](p *process, stdout io.Reader, name string, handle func(E)) error {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64<<10), maxEventLine)
	for sc.Scan() {
		var ev E
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			logError(name+" event", err)
			continue
		}
		handle(ev)
	}
	err := cmp.Or(sc.Err(), p.cmd.Wait())
	logError(name+" exited", err)
	return err
}

func (h *engineHost) Ready() bool {
	h.mu.Lock()
	p := h.proc
	h.mu.Unlock()
	return p != nil && p.loaded.Load()
}

func (h *engineHost) stop() {
	h.mu.Lock()
	h.closed = true
	p := h.proc
	if h.unload != nil {
		h.unload.Stop()
	}
	h.mu.Unlock()
	p.kill()
}

func (p *process) kill() {
	if p == nil {
		return
	}
	_ = p.stdin.Close()
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
}

func (p *process) send(msg any) error {
	if p == nil {
		return nil
	}
	line, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	p.wmu.Lock()
	defer p.wmu.Unlock()
	if !p.ready {
		p.queue = append(p.queue, line)
		return nil
	}
	_, err = p.stdin.Write(line)
	return err
}

func (p *process) flush() {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	for _, line := range p.queue {
		if _, err := p.stdin.Write(line); err != nil {
			logError("recognizer write", err)
			break
		}
	}
	p.queue = nil
	p.ready = true
}

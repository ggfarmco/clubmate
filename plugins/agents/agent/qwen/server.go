package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	serverFile   = "server.json"
	serverLog    = "server.log"
	startTimeout = 3 * time.Minute
	stopTimeout  = 10 * time.Second
	pollEvery    = 500 * time.Millisecond
)

const IdleAfter = 15 * time.Minute

var errOtherModel = errors.New("the local model server runs another model")

type serverState struct {
	PID   int    `json:"pid"`
	Model string `json:"model"`
}

type Server struct {
	idleAfter time.Duration
	mu        sync.Mutex
	dir       string
	state     *serverState
	users     int
	idle      *time.Timer
	start     func(ctx context.Context, bin, model, port, log string) (int, error)
	alive     func(pid int) bool
	stop      func(pid int)
}

var server = &Server{idleAfter: IdleAfter, start: startMirai, alive: isMirai, stop: stopGroup}

func (s *Server) Adopt(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
	s.loadLocked()
	if s.state != nil && s.users == 0 {
		s.armLocked()
	}
}

func (s *Server) Acquire(ctx context.Context, dir, url, model string, env []string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
	s.loadLocked()
	running, err := servedModel(ctx, url)
	switch {
	case err == nil && sameModel(running, model):
	case err == nil && s.state == nil:
		return nil, fmt.Errorf("%w (%s, not started by Clubmate), and this session asks for %s", errOtherModel, running, model)
	case err == nil && s.users > 0:
		return nil, fmt.Errorf("%w (%s) for another qwen session, and this session asks for %s: run one model at a time", errOtherModel, running, model)
	default:
		if s.state != nil {
			s.stop(s.state.PID)
			s.forgetLocked()
		}
		if err := s.launchLocked(ctx, url, model, env); err != nil {
			return nil, err
		}
	}
	s.users++
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	var once sync.Once
	return func() { once.Do(s.release) }, nil
}

func (s *Server) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users--
	if s.users == 0 && s.state != nil {
		s.armLocked()
	}
}

func (s *Server) armLocked() {
	if s.idle != nil {
		s.idle.Stop()
	}
	s.idle = time.AfterFunc(s.idleAfter, s.stopIdle)
}

func (s *Server) stopIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idle = nil
	if s.users > 0 || s.state == nil {
		return
	}
	s.stop(s.state.PID)
	s.forgetLocked()
}

func (s *Server) launchLocked(ctx context.Context, url, model string, env []string) error {
	bin := Mirai(env)
	if bin == "" {
		return ServerError{URL: url, Model: model, Err: errNoMirai}
	}
	port, err := portOf(url)
	if err != nil {
		return ServerError{URL: url, Model: model, Err: err}
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	pid, err := s.start(ctx, bin, model, port, filepath.Join(s.dir, serverLog))
	if err != nil {
		return ServerError{URL: url, Model: model, Err: err}
	}
	s.state = &serverState{PID: pid, Model: model}
	if err := s.saveLocked(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	for {
		if running, err := servedModel(ctx, url); err == nil && sameModel(running, model) {
			return nil
		}
		if !s.alive(pid) {
			s.forgetLocked()
			return ServerError{URL: url, Model: model, Err: fmt.Errorf("mirai server exited; see %s", filepath.Join(s.dir, serverLog))}
		}
		select {
		case <-ctx.Done():
			s.stop(pid)
			s.forgetLocked()
			return ServerError{URL: url, Model: model, Err: fmt.Errorf("mirai server did not answer in %s", startTimeout)}
		case <-time.After(pollEvery):
		}
	}
}

func (s *Server) loadLocked() {
	if s.state != nil || s.dir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, serverFile))
	if err != nil {
		return
	}
	var st serverState
	if json.Unmarshal(raw, &st) != nil || st.PID <= 0 || !s.alive(st.PID) {
		_ = os.Remove(filepath.Join(s.dir, serverFile))
		return
	}
	s.state = &st
}

func (s *Server) saveLocked() error {
	raw, err := json.Marshal(s.state)
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, serverFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Server) forgetLocked() {
	s.state = nil
	_ = os.Remove(filepath.Join(s.dir, serverFile))
}

func servedModel(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/models", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET /models: %s", resp.Status)
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return "", err
	}
	if len(list.Data) == 0 {
		return "", errors.New("GET /models: no model")
	}
	return list.Data[0].ID, nil
}

func sameModel(served, model string) bool {
	v, ok := variant(model)
	if !ok {
		return true
	}
	return strings.Contains(strings.ToLower(served), "mirai-"+v+":")
}

func variant(model string) (string, bool) {
	i := strings.LastIndex(model, "-")
	if i < 0 || !strings.HasPrefix(strings.ToLower(model), "trymirai/") {
		return "", false
	}
	return strings.ToLower(model[i+1:]), true
}

func startMirai(_ context.Context, bin, model, port, log string) (int, error) {
	out, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	cmd := exec.Command(bin, "server", "--model", model, "--host", "127.0.0.1", "--port", port)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	go func() { _ = cmd.Wait() }()
	return cmd.Process.Pid, nil
}

func isMirai(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "command=", "-p", fmt.Sprint(pid)).Output()
	if err != nil {
		return true
	}
	return strings.Contains(string(out), "mirai") && strings.Contains(string(out), " server ")
}

func stopGroup(pid int) {
	if !isMirai(pid) {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	deadline := time.Now().Add(stopTimeout)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(pollEvery)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

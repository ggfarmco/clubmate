package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/claudecli"
)

const (
	testWorkspace = "ws"
	voiceSession  = "agt_00000000000000f0"
	fakeASREnv    = "VOICE_FAKE_ASR"
)

type fakeHost struct {
	mu        sync.Mutex
	storage   map[string]json.RawMessage
	published []changedEvent
	convTold  int
	settings  []settingsResult
	commands  map[string]func(args json.RawMessage) (any, error)
	methods   map[string]func(params any) (any, error)
	runs      []commandCall
	clock     *fakeClock
	renders   []renderCall
}

type renderCall struct {
	workspace string
	slot      string
	node      sdui.Node
}

type commandCall struct {
	ID   string
	Args json.RawMessage
}

type fakeClock struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

type fakeTimer struct {
	clock   *fakeClock
	d       time.Duration
	f       func()
	stopped bool
}

type fakeRecognizer struct {
	mu        sync.Mutex
	sizes     map[string]int
	hints     []string
	final     string
	finals    []string
	partial   string
	fed       int
	cancelled []string
}

func TestMain(m *testing.M) {
	if os.Getenv(fakeASREnv) == "1" {
		fakeASR()
		return
	}
	if os.Getenv(fakeTTSEnv) == "1" {
		fakeTTS()
		return
	}
	if os.Getenv(fakeTurnEnv) == "1" {
		fakeTurnProc()
		return
	}
	if reply, ok := os.LookupEnv(fakeClaudeEnv); ok {
		fakeClaude(reply)
		return
	}
	os.Exit(m.Run())
}

func newTestVoice(t *testing.T) (*voice, *fakeHost, *fakeRecognizer) {
	h := &fakeHost{
		storage:  map[string]json.RawMessage{},
		commands: map[string]func(json.RawMessage) (any, error){},
		methods:  map[string]func(any) (any, error){},
	}
	var sessions []map[string]any
	stubAgents(h, nil, nil)
	h.commands["agents.sessions"] = func(json.RawMessage) (any, error) { return sessions, nil }
	h.commands["agents.new"] = func(json.RawMessage) (any, error) {
		sessions = append(sessions, map[string]any{"id": voiceSession, "title": "Voice", "status": "idle", "startModel": voiceModel})
		return map[string]string{"session": voiceSession}, nil
	}
	h.commands["agents.prompt"] = func(json.RawMessage) (any, error) { return nil, nil }
	h.methods["command.list"] = func(any) (any, error) { return testCommands, nil }
	rec := &fakeRecognizer{sizes: map[string]int{}, final: "ответь да"}
	h.clock = &fakeClock{}
	v := newVoice()
	v.h, v.rec, v.ctx, v.after = h, rec, t.Context(), h.clock.after
	v.keys = fileKeyStore(filepath.Join(t.TempDir(), keyFileName))
	v.cleaner = func(dictionary) cleaner { return &fakeCleaner{err: claudecli.ErrMissing} }
	v.elevenURL = "http://127.0.0.1:1"
	return v, h, rec
}

func fakeASR() {
	out := json.NewEncoder(os.Stdout)
	_ = out.Encode(map[string]any{"ev": "ready", "engine": "fake", "streaming": true})
	sizes := map[string]int{}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var msg struct {
			Op  string `json:"op"`
			ID  string `json:"id"`
			PCM []byte `json:"pcm"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		switch msg.Op {
		case "start":
			sizes[msg.ID] = 0
		case "audio":
			if string(msg.PCM) == "die" {
				os.Exit(3)
			}
			sizes[msg.ID] += len(msg.PCM)
			_ = out.Encode(map[string]any{"ev": "partial", "id": msg.ID, "text": strconv.Itoa(sizes[msg.ID])})
		case "end":
			_ = out.Encode(map[string]any{"ev": "final", "id": msg.ID, "text": fmt.Sprintf("fake %d", sizes[msg.ID]), "ms": 1})
			delete(sizes, msg.ID)
		case "cancel":
			delete(sizes, msg.ID)
		}
	}
}

func (h *fakeHost) Call(_ context.Context, method string, params, result any) error {
	h.mu.Lock()
	fn := h.methods[method]
	h.mu.Unlock()
	if fn == nil {
		return fmt.Errorf("unexpected call %s", method)
	}
	out, err := fn(params)
	if err != nil {
		return err
	}
	return roundTrip(out, result)
}

func (h *fakeHost) RunCommand(_ context.Context, id, _ string, args any, out any) error {
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.runs = append(h.runs, commandCall{ID: id, Args: b})
	fn := h.commands[id]
	h.mu.Unlock()
	if fn == nil {
		return fmt.Errorf("unexpected command %s", id)
	}
	res, err := fn(b)
	if err != nil {
		return err
	}
	return roundTrip(res, out)
}

func (h *fakeHost) Publish(_ context.Context, topic string, payload any) (pluginsdk.Event, error) {
	if ev, ok := payload.(changedEvent); ok && topic == changedTopic {
		h.mu.Lock()
		h.published = append(h.published, ev)
		h.mu.Unlock()
	}
	if topic == conversationTopic {
		h.mu.Lock()
		h.convTold++
		h.mu.Unlock()
	}
	if res, ok := payload.(settingsResult); ok && topic == settingsTopic {
		h.mu.Lock()
		h.settings = append(h.settings, res)
		h.mu.Unlock()
	}
	return pluginsdk.Event{Topic: topic}, nil
}

func (h *fakeHost) Render(_ context.Context, workspaceID, slot string, n sdui.Node) (int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.renders = append(h.renders, renderCall{workspace: workspaceID, slot: slot, node: n})
	return int64(len(h.renders)), nil
}

func (h *fakeHost) StorageGet(_ context.Context, key string, out any) (bool, error) {
	h.mu.Lock()
	b, ok := h.storage[key]
	h.mu.Unlock()
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, out)
}

func (h *fakeHost) StorageSet(_ context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.storage[key] = b
	h.mu.Unlock()
	return nil
}

func (c *fakeClock) after(d time.Duration, f func()) stopper {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{clock: c, d: d, f: f}
	c.timers = append(c.timers, t)
	return t
}

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}

func (r *fakeRecognizer) Start(id, _, hint string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sizes[id] = 0
	r.hints = append(r.hints, hint)
	return nil
}

func (r *fakeRecognizer) Feed(id string, pcm []byte) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fed++
	r.sizes[id] += len(pcm)
	if r.partial != "" {
		return r.partial, nil
	}
	return strconv.Itoa(r.sizes[id]), nil
}

func (r *fakeRecognizer) Finish(context.Context, string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.finals) > 0 {
		text := r.finals[0]
		r.finals = r.finals[1:]
		return text, nil
	}
	return r.final, nil
}

func (r *fakeRecognizer) Cancel(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancelled = append(r.cancelled, id)
}

func (r *fakeRecognizer) Ready() bool {
	return true
}

func roundTrip(in, out any) error {
	if out == nil {
		return nil
	}
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

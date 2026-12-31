package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	scribeURL         = "wss://api.elevenlabs.io/v1/speech-to-text/realtime"
	scribeURLEnv      = "CLUBMATE_VOICE_SCRIBE_URL"
	scribeTimeout     = 10 * time.Second
	scribeReadLimit   = 1 << 20
	maxKeyterms       = 100
	scribeChunkBytes  = sampleRate
	scribeCommitBytes = 25 * bytesPerSecond
	scribeMinCommit   = minAudioBytes
	scribeMaxAudio    = int(turnCap/time.Second) * bytesPerSecond
)

var (
	errScribeKey   = errors.New("ElevenLabs refused the key")
	errScribeQuota = errors.New("the ElevenLabs quota is used up")
	errTextKept    = errors.New("the text so far is kept")
)

type scribeRecognizer struct {
	ctx      context.Context
	url      string
	model    string
	key      string
	keyterms func() []string
	mu       sync.Mutex
	streams  map[string]*scribeStream
}

type scribeStream struct {
	ctx       context.Context
	conn      *websocket.Conn
	cancel    context.CancelFunc
	mu        sync.Mutex
	committed []string
	partial   string
	err       error
	kept      bool
	pending   int
	commits   int
	changed   chan struct{}
}

type scribeChunkMessage struct {
	Type   string `json:"message_type"`
	Audio  string `json:"audio_base_64"`
	Commit bool   `json:"commit"`
	Rate   int    `json:"sample_rate"`
}

type scribeMessage struct {
	Type    string `json:"message_type"`
	Text    string `json:"text"`
	Error   string `json:"error"`
	Message string `json:"message"`
}

func newScribeRecognizer(ctx context.Context, endpoint, model, key string, keyterms func() []string) *scribeRecognizer {
	return &scribeRecognizer{ctx: ctx, url: endpoint, model: model, key: key, keyterms: keyterms, streams: map[string]*scribeStream{}}
}

func (r *scribeRecognizer) Ready() bool { return true }

func (r *scribeRecognizer) maxAudio() int { return scribeMaxAudio }

func (r *scribeRecognizer) Start(id, lang, _ string) error {
	q := url.Values{"model_id": {r.model}, "audio_format": {"pcm_16000"}, "commit_strategy": {"manual"}}
	if lang != "" && lang != "auto" {
		q.Set("language_code", lang)
	}
	if r.keyterms != nil {
		terms := r.keyterms()
		q["keyterms"] = terms[:min(len(terms), maxKeyterms)]
	}
	dialCtx, cancelDial := context.WithTimeout(r.ctx, scribeTimeout)
	defer cancelDial()
	conn, resp, err := websocket.Dial(dialCtx, r.url+"?"+q.Encode(), &websocket.DialOptions{HTTPHeader: http.Header{"xi-api-key": {r.key}}})
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return errScribeKey
		}
		return unreachable(err)
	}
	conn.SetReadLimit(scribeReadLimit)
	ctx, cancel := context.WithCancel(r.ctx)
	s := &scribeStream{ctx: r.ctx, conn: conn, cancel: cancel, changed: make(chan struct{}, 1)}
	r.mu.Lock()
	old := r.streams[id]
	r.streams[id] = s
	r.mu.Unlock()
	if old != nil {
		old.close()
	}
	go s.read(ctx)
	return nil
}

func (r *scribeRecognizer) Feed(id string, pcm []byte) (string, error) {
	s := r.lookup(id)
	if s == nil {
		return "", errRecognizerStopped
	}
	if _, _, err := s.state(); err != nil {
		return s.keep(err)
	}
	for chunk := range slices.Chunk(pcm, scribeChunkBytes) {
		if err := s.send(chunk, s.due(len(chunk))); err != nil {
			return s.keep(err)
		}
	}
	text, _, err := s.state()
	if err != nil {
		return s.keep(err)
	}
	return text, nil
}

func (r *scribeRecognizer) Finish(ctx context.Context, id string) (string, error) {
	s := r.take(id)
	if s == nil {
		return "", errRecognizerStopped
	}
	defer s.close()
	_, before, err := s.state()
	if err != nil {
		return s.keep(err)
	}
	pending, want := s.rest()
	if pending == 0 && want == 0 {
		return "", nil
	}
	if pending > 0 {
		var silence []byte
		if pending < scribeMinCommit {
			silence = make([]byte, scribeMinCommit-pending)
		}
		if err := s.send(silence, true); err != nil {
			return s.keep(err)
		}
		want = max(want+1, before+1)
	}
	ctx, cancel := context.WithTimeout(ctx, scribeTimeout)
	defer cancel()
	for {
		_, commits, err := s.state()
		if err != nil {
			return s.keep(err)
		}
		if commits >= want {
			return s.final(), nil
		}
		select {
		case <-s.changed:
		case <-ctx.Done():
			return s.keep(unreachable(ctx.Err()))
		}
	}
}

func (r *scribeRecognizer) Cancel(id string) {
	if s := r.take(id); s != nil {
		s.close()
	}
}

func (r *scribeRecognizer) stop() {
	r.mu.Lock()
	streams := r.streams
	r.streams = map[string]*scribeStream{}
	r.mu.Unlock()
	for _, s := range streams {
		s.close()
	}
}

func (r *scribeRecognizer) lookup(id string) *scribeStream {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.streams[id]
}

func (r *scribeRecognizer) take(id string) *scribeStream {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.streams[id]
	delete(r.streams, id)
	return s
}

func (s *scribeStream) due(n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending += n
	if s.pending < scribeCommitBytes {
		return false
	}
	s.pending = 0
	return true
}

func (s *scribeStream) rest() (pending, commits int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending, s.commits
}

func (s *scribeStream) keep(err error) (string, error) {
	text, _, _ := s.state()
	if text == "" {
		return "", err
	}
	s.mu.Lock()
	first := !s.kept
	s.kept = true
	s.mu.Unlock()
	if first {
		logf("scribe kept %d characters after: %v", len([]rune(text)), err)
	}
	return text, fmt.Errorf("%w: %w", err, errTextKept)
}

func (s *scribeStream) send(pcm []byte, commit bool) error {
	if commit {
		s.mu.Lock()
		s.pending = 0
		s.commits++
		s.mu.Unlock()
	}
	raw, err := json.Marshal(scribeChunkMessage{Type: "input_audio_chunk", Audio: base64.StdEncoding.EncodeToString(pcm), Commit: commit, Rate: sampleRate})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, scribeTimeout)
	defer cancel()
	if err := s.conn.Write(ctx, websocket.MessageText, raw); err != nil {
		if _, _, failed := s.state(); failed != nil {
			return failed
		}
		return unreachable(err)
	}
	return nil
}

func (s *scribeStream) read(ctx context.Context) {
	for {
		_, raw, err := s.conn.Read(ctx)
		if err != nil {
			if ctx.Err() == nil {
				logf("scribe read: %v", err)
			}
			s.fail(unreachable(err))
			return
		}
		var m scribeMessage
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if !scribeQuiet[m.Type] {
			logf("scribe %s: %s", m.Type, cmp.Or(m.Error, m.Message))
		}
		switch {
		case m.Type == "partial_transcript":
			s.update(func() { s.partial = m.Text })
		case m.Type == "committed_transcript":
			s.update(func() {
				s.committed = append(s.committed, strings.TrimSpace(m.Text))
				s.partial = ""
			})
		case m.Type == "auth_error":
			s.fail(errScribeKey)
			return
		case m.Type == "quota_exceeded":
			s.fail(errScribeQuota)
			return
		case m.Type == "commit_throttled":
			s.fail(fmt.Errorf("ElevenLabs throttled the commit (too many commits in a short time): %s", m.Error))
			return
		case m.Type == "insufficient_audio_activity":
			s.update(func() { s.committed = append(s.committed, "") })
		case m.Type == "error" || strings.HasSuffix(m.Type, "_error") || scribeFatal[m.Type]:
			s.fail(fmt.Errorf("ElevenLabs: %s", cmp.Or(m.Error, m.Message, m.Type)))
			return
		}
	}
}

var scribeQuiet = map[string]bool{"session_started": true, "partial_transcript": true, "committed_transcript": true}

var scribeFatal = map[string]bool{"rate_limited": true, "queue_overflow": true, "resource_exhausted": true, "session_time_limit_exceeded": true, "invalid_request": true, "chunk_size_exceeded": true, "unaccepted_terms": true}

func (s *scribeStream) update(change func()) {
	s.mu.Lock()
	change()
	s.mu.Unlock()
	s.signal()
}

func (s *scribeStream) fail(err error) {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
	}
	s.mu.Unlock()
	s.signal()
}

func (s *scribeStream) signal() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *scribeStream) state() (string, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return joinWords(append(append([]string{}, s.committed...), s.partial)), len(s.committed), s.err
}

func (s *scribeStream) final() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return joinWords(s.committed)
}

func (s *scribeStream) close() {
	s.cancel()
	_ = s.conn.CloseNow()
}

func joinWords(parts []string) string {
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " ")
}

func unreachable(err error) error {
	return fmt.Errorf("ElevenLabs is unreachable: %w", err)
}

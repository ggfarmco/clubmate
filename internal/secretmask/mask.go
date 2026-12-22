package secretmask

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	MinValue = 8

	ReleaseWait = 200 * time.Millisecond

	minBase64 = 12
	indexLen  = 8
)

var percent = regexp.MustCompile(`%[0-9A-F]{2}`)

type Value struct {
	Name   string `json:"name"`
	Secret []byte `json:"secret"`
}

type Masker struct {
	sorted []pattern
	index  map[uint64][]pattern
	first  [256]bool
	pairs  [1 << 10]uint64
}

type pattern struct {
	text []byte
	name string
}

type Stream struct {
	m     *Masker
	held  []byte
	shown int
}

type writer struct {
	mu     sync.Mutex
	stream *Stream
	out    io.Writer
	timer  *time.Timer
	err    error
}

func New(values []Value) *Masker {
	m := &Masker{index: map[uint64][]pattern{}}
	seen := map[string]bool{}
	for _, v := range values {
		for _, text := range forms(v.Secret) {
			if len(text) < MinValue || seen[text] {
				continue
			}
			seen[text] = true
			m.sorted = append(m.sorted, pattern{text: []byte(text), name: v.Name})
		}
	}
	slices.SortFunc(m.sorted, func(a, b pattern) int { return bytes.Compare(a.text, b.text) })
	for _, p := range slices.Backward(m.sorted) {
		m.first[p.text[0]] = true
		pair := binary.BigEndian.Uint16(p.text)
		m.pairs[pair>>6] |= 1 << (pair & 63)
		key := binary.BigEndian.Uint64(p.text)
		m.index[key] = append(m.index[key], p)
	}
	for _, list := range m.index {
		slices.SortStableFunc(list, func(a, b pattern) int { return len(b.text) - len(a.text) })
	}
	return m
}

func (m *Masker) Empty() bool { return len(m.sorted) == 0 }

func (m *Masker) String(s string) string {
	out, _ := m.Mask(s)
	return out
}

func (m *Masker) Mask(s string) (string, []string) {
	if m.Empty() {
		return s, nil
	}
	out, _, _, names := m.scan([]byte(s), true)
	if len(names) == 0 {
		return s, nil
	}
	slices.Sort(names)
	return string(out), slices.Compact(names)
}

func (m *Masker) Stream() *Stream { return &Stream{m: m} }

func (s *Stream) Push(p []byte) ([]byte, []string) {
	s.held = append(s.held, p...)
	return s.take(false)
}

func (s *Stream) Close() ([]byte, []string) { return s.take(true) }

func (s *Stream) Waiting() bool {
	n := len(s.held)
	return n > s.shown && n < MinValue
}

func (s *Stream) Release() []byte {
	if !s.Waiting() {
		return nil
	}
	out := bytes.Clone(s.held[s.shown:])
	s.shown = len(s.held)
	return out
}

func (s *Stream) take(final bool) ([]byte, []string) {
	out, plain, rest, names := s.m.scan(s.held, final)
	out = out[min(s.shown, plain):]
	s.shown = max(0, s.shown-(len(s.held)-len(rest)))
	s.held = append(s.held[:0:0], rest...)
	return out, names
}

func (m *Masker) Writer(w io.Writer) io.WriteCloser {
	return &writer{stream: m.Stream(), out: w}
}

func (w *writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return 0, w.err
	}
	w.stopTimer()
	out, _ := w.stream.Push(p)
	w.write(out)
	if w.err != nil {
		return 0, w.err
	}
	if w.stream.Waiting() {
		w.timer = time.AfterFunc(ReleaseWait, w.release)
	}
	return len(p), nil
}

func (w *writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopTimer()
	if w.err == nil {
		out, _ := w.stream.Close()
		w.write(out)
	}
	return w.err
}

func (w *writer) release() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer == nil || w.err != nil {
		return
	}
	w.timer = nil
	w.write(w.stream.Release())
}

func (w *writer) stopTimer() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
}

func (w *writer) write(b []byte) {
	if len(b) > 0 && w.err == nil {
		_, w.err = w.out.Write(b)
	}
}

func (m *Masker) scan(in []byte, final bool) (out []byte, plain int, rest []byte, names []string) {
	done := 0
	finish := func(at int) ([]byte, int, []byte, []string) {
		out = append(out, in[done:at]...)
		if len(names) == 0 {
			plain = len(out)
		}
		return out, plain, in[at:], names
	}
	for i := 0; i < len(in); {
		if !m.mayStart(in[i:]) {
			i++
			continue
		}
		if !final && m.isStart(in[i:]) {
			return finish(i)
		}
		p, ok := m.match(in[i:])
		if !ok {
			i++
			continue
		}
		out = append(out, in[done:i]...)
		if len(names) == 0 {
			plain = len(out)
		}
		out = append(out, "‹"+p.name+"›"...)
		names = append(names, p.name)
		i += len(p.text)
		done = i
	}
	return finish(len(in))
}

func (m *Masker) mayStart(b []byte) bool {
	if len(b) == 1 {
		return m.first[b[0]]
	}
	pair := uint16(b[0])<<8 | uint16(b[1])
	return m.pairs[pair>>6]&(1<<(pair&63)) != 0
}

func (m *Masker) isStart(tail []byte) bool {
	i, exact := slices.BinarySearchFunc(m.sorted, tail, func(p pattern, t []byte) int { return bytes.Compare(p.text, t) })
	if exact {
		i++
	}
	return i < len(m.sorted) && bytes.HasPrefix(m.sorted[i].text, tail)
}

func (m *Masker) match(b []byte) (pattern, bool) {
	if len(b) < indexLen {
		return pattern{}, false
	}
	for _, p := range m.index[binary.BigEndian.Uint64(b)] {
		if bytes.HasPrefix(b, p.text) {
			return p, true
		}
	}
	return pattern{}, false
}

func forms(secret []byte) []string {
	v := strings.Trim(string(secret), "\r\n")
	if len(v) < MinValue {
		return nil
	}
	out := append(encodings(v), words(v)...)
	for _, text := range passwords(v) {
		out = append(out, encodings(text)...)
	}
	return out
}

func encodings(v string) []string {
	low := hex.EncodeToString([]byte(v))
	out := []string{v, low, strings.ToUpper(low), jsonForm(v, false), jsonForm(v, true)}
	out = append(out, urlForms(v)...)
	if len(v) >= minBase64 {
		for offset := range 3 {
			for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
				out = append(out, base64Form(enc, v, offset))
			}
		}
	}
	return out
}

func urlForms(v string) []string {
	query := url.QueryEscape(v)
	spaced := strings.ReplaceAll(query, "+", "%20")
	script := strings.NewReplacer("%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(spaced)
	out := []string{query, spaced, script, strings.ReplaceAll(spaced, "%2F", "/"), url.PathEscape(v)}
	for _, text := range out[:len(out):len(out)] {
		out = append(out, percent.ReplaceAllStringFunc(text, strings.ToLower))
	}
	return out
}

func jsonForm(v string, html bool) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(html)
	if enc.Encode(v) != nil {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(b.String()), `"`), `"`)
}

func base64Form(enc *base64.Encoding, v string, offset int) string {
	text := enc.EncodeToString([]byte(strings.Repeat("\x00", offset) + v))
	start := (offset*8 + 5) / 6
	end := (offset + len(v)) * 8 / 6
	return text[start:end]
}

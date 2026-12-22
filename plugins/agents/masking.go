package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/internal/secretmask"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/secretsapi"
)

const (
	maskWait  = 25 * time.Second
	maskRetry = 30 * time.Second
	maskGrace = 3 * time.Second
	leakWait  = 10 * time.Second
)

var (
	freeKeys   = []string{"rawInput", "rawOutput", "_meta"}
	fixedKeys  = []string{"id", "kind", "type", "status", "sessionUpdate", "request", "call", "sha", "mimeType", "data"}
	choiceKeys = []string{"value", "currentValue"}
	setupKinds = []string{kindNew, kindResume, kindSetMode, kindSetConfig}

	innerUpdates = []string{acp.UpdateToolCallUpdate, acp.UpdateUsage, acp.UpdateAvailableCommands, acp.UpdateCurrentMode, acp.UpdateConfigOption, acp.UpdateSessionInfo, acp.UpdateCursor}
)

type maskBook struct {
	mu     sync.Mutex
	values map[string]secretmask.Value
	set    atomic.Pointer[secretmask.Masker]
	grace  context.Context
	settle context.CancelFunc
}

type maskState struct {
	masks   *maskBook
	leaked  func(surface string, names []string)
	leaks   map[string]bool
	streams map[string]*textStream
}

type textStream struct {
	mask   *secretmask.Stream
	env    envelope
	update string
	id     string
	timer  *time.Timer
}

type jsonMasker struct {
	mask  *secretmask.Masker
	in    []byte
	fixed []string
	out   []byte
	done  int
	names []string
}

func (b *maskBook) open() {
	b.grace, b.settle = context.WithCancel(context.Background())
}

func (b *maskBook) wait() {
	if b != nil && b.grace != nil {
		<-b.grace.Done()
	}
}

func (a *app) refreshMasks() {
	a.masks.mu.Lock()
	defer a.masks.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), maskWait)
	defer cancel()
	var reply secretsapi.MaskValues
	if err := a.host.RunCommand(ctx, cmdid.SecretsMaskValues, "", struct{}{}, &reply); err != nil {
		if secretsapi.Missing(err) {
			a.masks.settle()
		}
		if !pluginsdk.Down(err) {
			logError("read the values to mask", err)
			time.AfterFunc(maskRetry, a.refreshMasks)
		}
		return
	}
	a.masks.keepLocked(reply)
	if reply.Partly {
		time.AfterFunc(maskRetry, a.refreshMasks)
		return
	}
	a.masks.settle()
}

func (b *maskBook) keepLocked(reply secretsapi.MaskValues) {
	next := map[string]secretmask.Value{}
	if reply.Partly {
		next = b.values
	}
	if next == nil {
		next = map[string]secretmask.Value{}
	}
	for _, v := range reply.Values {
		next[v.Name] = v
	}
	b.values = next
	list := make([]secretmask.Value, 0, len(next))
	for _, v := range next {
		list = append(list, v)
	}
	slices.SortFunc(list, func(a, b secretmask.Value) int { return cmp.Compare(a.Name, b.Name) })
	b.set.Store(secretmask.New(list))
}

func (b *maskBook) masker() *secretmask.Masker {
	if b == nil {
		return nil
	}
	m := b.set.Load()
	if m == nil || m.Empty() {
		return nil
	}
	return m
}

func (b *maskBook) text(s string) (string, []string) {
	m := b.masker()
	if m == nil {
		return s, nil
	}
	return m.Mask(s)
}

func (b *maskBook) payload(kind string, raw json.RawMessage) (json.RawMessage, []string) {
	m := b.masker()
	if m == nil || len(raw) < secretmask.MinValue {
		return raw, nil
	}
	w := jsonMasker{mask: m, in: raw, fixed: fixedKeys}
	if slices.Contains(setupKinds, kind) || updateOf(raw) == acp.UpdateConfigOption {
		w.fixed = append(slices.Clone(fixedKeys), choiceKeys...)
	}
	if end, ok := w.value(0, false, "", ""); !ok || len(bytes.TrimSpace(raw[end:])) > 0 {
		out, names := m.Mask(string(raw))
		return json.RawMessage(out), names
	}
	if len(w.names) == 0 {
		return raw, nil
	}
	slices.Sort(w.names)
	return append(w.out, raw[w.done:]...), slices.Compact(w.names)
}

func (b *maskBook) prompt(args *promptArgs) []string {
	if b.masker() == nil {
		return nil
	}
	var names []string
	mask := func(s *string) {
		out, found := b.text(*s)
		*s, names = out, append(names, found...)
	}
	mask(&args.Text)
	mask(&args.Lead)
	if slices.ContainsFunc(args.Attachments, func(at attachment) bool { return at.Text != "" }) {
		args.Attachments = slices.Clone(args.Attachments)
		for i := range args.Attachments {
			mask(&args.Attachments[i].Text)
		}
	}
	names = append(names, maskStruct(b, &args.Review)...)
	names = append(names, maskStruct(b, &args.Message)...)
	slices.Sort(names)
	return slices.Compact(names)
}

func maskStruct[T any](b *maskBook, v **T) []string {
	if *v == nil {
		return nil
	}
	raw, err := json.Marshal(*v)
	if err != nil {
		return nil
	}
	masked, names := b.payload("", raw)
	if len(names) == 0 {
		return nil
	}
	next := new(T)
	if json.Unmarshal(masked, next) != nil {
		return nil
	}
	*v = next
	return names
}

func (s *session) maskPrompt(args *promptArgs, surface string) bool {
	names := s.masks.prompt(args)
	if len(names) == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leakLocked(surface, names)
	return true
}

func promptSurface(args promptArgs) string {
	if args.User && args.From == "" {
		return secretsapi.SurfaceMessage
	}
	return secretsapi.SurfaceTranscript
}

func (s *session) leakLocked(surface string, names []string) {
	if len(names) == 0 || s.leaked == nil {
		return
	}
	var fresh []string
	for _, name := range names {
		if mark := surface + "/" + name; !s.leaks[mark] {
			if s.leaks == nil {
				s.leaks = map[string]bool{}
			}
			s.leaks[mark] = true
			fresh = append(fresh, name)
		}
	}
	if len(fresh) > 0 {
		go s.leaked(surface, fresh)
	}
}

func (a *app) tellLeak(s *session, surface string, names []string) {
	rec := s.snapshot()
	ctx, cancel := context.WithTimeout(context.Background(), leakWait)
	defer cancel()
	args := secretsapi.LeakArgs{Workspace: rec.Workspace, Session: rec.ID, Title: rec.Title, Surface: surface, Names: names}
	err := a.host.RunCommand(ctx, cmdid.SecretsLeakSeen, "", args, nil)
	if err == nil {
		return
	}
	logError("record a masked value", err)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range names {
		delete(s.leaks, surface+"/"+name)
	}
}

func (a *app) maskHubText(sid, text string) string {
	a.masks.wait()
	text, names := a.masks.text(text)
	if s := a.session(sid); s != nil && len(names) > 0 {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.leakLocked(secretsapi.SurfaceHub, names)
	}
	return text
}

func (s *session) maskedLocked(e envelope) envelope {
	var names []string
	e.Payload, names = s.masks.payload(e.Kind, e.Payload)
	s.leakLocked(secretsapi.SurfaceTranscript, names)
	return e
}

func (s *session) writeLocked(e envelope) {
	e = s.maskedLocked(e)
	e.Seq = s.log.write(e)
	s.apply(e)
}

func (s *session) maskRequest(params json.RawMessage) json.RawMessage {
	out, names := s.masks.payload(kindPermission, params)
	if len(names) > 0 {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.leakLocked(secretsapi.SurfaceTranscript, names)
	}
	return out
}

func (s *session) chunkLocked(e envelope, update, id, text string) {
	st := s.streams[e.AgentSession]
	if st != nil && (st.update != update || st.id != id || st.env.Turn != e.Turn) {
		s.endTextLocked(e.AgentSession)
		st = nil
	}
	if st == nil {
		m := s.masks.masker()
		if m == nil {
			s.putChunkLocked(e, update, id, text)
			return
		}
		st = &textStream{mask: m.Stream(), update: update, id: id}
		if s.streams == nil {
			s.streams = map[string]*textStream{}
		}
		s.streams[e.AgentSession] = st
	}
	st.stop()
	st.env = e
	out, names := st.mask.Push([]byte(text))
	s.leakLocked(secretsapi.SurfaceTranscript, names)
	if string(out) == text {
		s.putChunkLocked(e, update, id, text)
	} else {
		s.putTextLocked(st, out)
	}
	if st.mask.Waiting() {
		st.timer = time.AfterFunc(secretmask.ReleaseWait, func() { s.releaseText(e.AgentSession, st) })
	}
}

func (s *session) putChunkLocked(e envelope, update, id, text string) {
	e.Seq = s.log.chunk(e, update, id, text)
	s.apply(e)
}

func (s *session) putTextLocked(st *textStream, out []byte) {
	if len(out) == 0 {
		return
	}
	e := st.env
	raw, err := chunkPayload(st.update, st.id, string(out))
	if err != nil {
		return
	}
	e.Payload = raw
	s.putChunkLocked(e, st.update, st.id, string(out))
}

func (s *session) releaseText(agentSession string, st *textStream) {
	s.mu.Lock()
	out := []byte(nil)
	if s.streams[agentSession] == st {
		if out = st.mask.Release(); len(out) > 0 {
			st.env.TS = time.Now().UTC()
			s.putTextLocked(st, out)
		}
	}
	s.mu.Unlock()
	if len(out) > 0 && s.changed != nil {
		s.changed(changeStream, false)
	}
}

func (s *session) endTextLocked(agentSession string) {
	st := s.streams[agentSession]
	if st == nil {
		return
	}
	st.stop()
	delete(s.streams, agentSession)
	out, names := st.mask.Close()
	s.leakLocked(secretsapi.SurfaceTranscript, names)
	s.putTextLocked(st, out)
}

func (s *session) endTextsLocked() {
	for agentSession := range s.streams {
		s.endTextLocked(agentSession)
	}
}

func (s *session) breakTextLocked(agentSession, kind, update string) {
	st := s.streams[agentSession]
	switch {
	case kind == kindClose:
		s.endTextsLocked()
	case st == nil:
	case kind == kindUpdate && slices.Contains(innerUpdates, update):
	case st.id == "", kind == kindPrompt, kind == kindTurnEnd, kind == kindError, update == acp.UpdateToolCall:
		s.endTextLocked(agentSession)
	}
}

func (s *session) flushLog() {
	s.mu.Lock()
	s.endTextsLocked()
	s.mu.Unlock()
	s.log.flush()
}

func (st *textStream) stop() {
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
}

func updateOf(raw json.RawMessage) string {
	if !bytes.Contains(raw, []byte(`"sessionUpdate"`)) {
		return ""
	}
	var head acp.UpdateHeader
	if json.Unmarshal(raw, &head) != nil {
		return ""
	}
	return head.SessionUpdate
}

func (w *jsonMasker) value(i int, free bool, key, parent string) (int, bool) {
	i = w.space(i)
	if i >= len(w.in) {
		return i, false
	}
	switch w.in[i] {
	case '{':
		return w.object(i, free, key)
	case '[':
		return w.array(i, free, key, parent)
	case '"':
		end, escaped, ok := w.text(i)
		if ok && (free || !w.keeps(key, parent)) {
			w.replace(i, end, escaped)
		}
		return end, ok
	}
	start := i
	for i < len(w.in) && !strings.ContainsRune(",]} \t\r\n", rune(w.in[i])) {
		i++
	}
	return i, i > start
}

func (w *jsonMasker) object(i int, free bool, key string) (int, bool) {
	if i = w.space(i + 1); w.at(i, '}') {
		return i + 1, true
	}
	for {
		start := w.space(i)
		if !w.at(start, '"') {
			return start, false
		}
		end, escaped, ok := w.text(start)
		if !ok {
			return end, false
		}
		if free {
			w.replace(start, end, escaped)
		}
		name := string(w.in[start+1 : end-1])
		if i = w.space(end); !w.at(i, ':') {
			return i, false
		}
		if i, ok = w.value(i+1, free || slices.Contains(freeKeys, name), name, key); !ok {
			return i, false
		}
		if i = w.space(i); w.at(i, '}') {
			return i + 1, true
		}
		if !w.at(i, ',') {
			return i, false
		}
		i++
	}
}

func (w *jsonMasker) array(i int, free bool, key, parent string) (int, bool) {
	if i = w.space(i + 1); w.at(i, ']') {
		return i + 1, true
	}
	for {
		var ok bool
		if i, ok = w.value(i, free, key, parent); !ok {
			return i, false
		}
		if i = w.space(i); w.at(i, ']') {
			return i + 1, true
		}
		if !w.at(i, ',') {
			return i, false
		}
		i++
	}
}

func (w *jsonMasker) keeps(key, parent string) bool {
	return slices.Contains(w.fixed, key) || strings.HasSuffix(key, "Id") || key == "path" && parent == "locations"
}

func (w *jsonMasker) replace(start, end int, escaped bool) {
	if end-start-2 < secretmask.MinValue {
		return
	}
	text := string(w.in[start+1 : end-1])
	if escaped && json.Unmarshal(w.in[start:end], &text) != nil {
		return
	}
	masked, names := w.mask.Mask(text)
	if len(names) == 0 {
		return
	}
	raw, err := json.Marshal(masked)
	if err != nil {
		return
	}
	w.out = append(append(w.out, w.in[w.done:start]...), raw...)
	w.done = end
	w.names = append(w.names, names...)
}

func (w *jsonMasker) text(i int) (int, bool, bool) {
	escaped := false
	for i++; i < len(w.in); i++ {
		switch w.in[i] {
		case '"':
			return i + 1, escaped, true
		case '\\':
			escaped = true
			i++
		}
	}
	return len(w.in), escaped, false
}

func (w *jsonMasker) space(i int) int {
	for i < len(w.in) && (w.in[i] == ' ' || w.in[i] == '\n' || w.in[i] == '\t' || w.in[i] == '\r') {
		i++
	}
	return i
}

func (w *jsonMasker) at(i int, c byte) bool { return i < len(w.in) && w.in[i] == c }

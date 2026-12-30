package main

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"clubmate/internal/secretmask"
	"clubmate/pkg/cmdid"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/eventlog"
	"clubmate/plugins/agents/internal/masking"
	"clubmate/plugins/internal/secretsapi"
)

const leakWait = 10 * time.Second

type maskState struct {
	masks   *masking.Book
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

func maskPromptArgs(b *masking.Book, args *promptArgs) []string {
	if b.Masker() == nil {
		return nil
	}
	var names []string
	mask := func(s *string) {
		out, found := b.Text(*s)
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

func maskStruct[T any](b *masking.Book, v **T) []string {
	if *v == nil {
		return nil
	}
	raw, err := json.Marshal(*v)
	if err != nil {
		return nil
	}
	masked, names := b.Payload("", raw)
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
	names := maskPromptArgs(s.masks, args)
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
	ctx, cancel := context.WithTimeout(a.host.Own("report a leaked secret"), leakWait)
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
	a.masks.Wait()
	text, names := a.masks.Text(text)
	if s := a.session(sid); s != nil && len(names) > 0 {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.leakLocked(secretsapi.SurfaceHub, names)
	}
	return text
}

func (s *session) maskedLocked(e envelope) envelope {
	var names []string
	e.Payload, names = s.masks.Payload(e.Kind, e.Payload)
	s.leakLocked(secretsapi.SurfaceTranscript, names)
	return e
}

func (s *session) writeLocked(e envelope) {
	e = s.maskedLocked(e)
	e.Seq = s.log.Write(e)
	s.apply(e)
}

func (s *session) maskRequest(params json.RawMessage) json.RawMessage {
	out, names := s.masks.Payload(kindPermission, params)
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
		m := s.masks.Masker()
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
	e.Seq = s.log.Chunk(e, update, id, text)
	s.apply(e)
}

func (s *session) putTextLocked(st *textStream, out []byte) {
	if len(out) == 0 {
		return
	}
	e := st.env
	raw, err := eventlog.ChunkPayload(st.update, st.id, string(out))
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
	case kind == kindUpdate && masking.Inner(update):
	case st.id == "", kind == kindPrompt, kind == kindTurnEnd, kind == kindError, update == harness.UpdateToolCall:
		s.endTextLocked(agentSession)
	}
}

func (s *session) flushLog() {
	s.mu.Lock()
	s.endTextsLocked()
	s.mu.Unlock()
	s.log.Flush()
}

func (st *textStream) stop() {
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
}

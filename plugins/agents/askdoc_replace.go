package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/plugins/agents/internal/askdoc"
)

const askMovedFormat = "[Clubmate handoff] Your ask doc %s moved here with the answers given so far and still waits for the user; the answers come to you as a prompt."

func (s *session) handOverLocked(d *askDocState) string {
	newer := s.askDocs.WaitingAt(d.Path)
	if len(newer) == 0 {
		return ""
	}
	into := newer[len(newer)-1]
	for _, ev := range askdoc.CarryOf([]*askDocState{d}, into.Doc).Events(into) {
		if into.Check(ev) == nil {
			s.recordLocked(actorUser, kindAskPicked, askdoc.Picked{Request: into.Request, Event: ev})
		}
	}
	return into.Request
}

func (s *session) askDocsWaiting() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	var out []string
	for _, d := range s.askDocs.Waiting() {
		if d.ChangeOf == "" {
			out = append(out, d.Request)
		}
	}
	return out
}

func (s *session) askDocsToMove(requests []string) []askdoc.Payload {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []askdoc.Payload
	for _, r := range requests {
		if _, d := s.askDocs.Find(r); d != nil && d.State == askdoc.Cancelled {
			c := askdoc.CarryOf([]*askDocState{d}, d.Doc)
			c.From = nil
			out = append(out, askdoc.Payload{Title: d.Title, Path: d.Path, Doc: d.Doc, Carry: c})
		}
	}
	return out
}

// takeAskDocs opens the docs in the next session. A repeat after an error opens none a second time.
func (s *session) takeAskDocs(docs []askdoc.Payload) {
	if len(docs) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for _, p := range docs {
		if slices.ContainsFunc(s.askDocs, func(d *askDocState) bool { return d.Path == p.Path && d.Title == p.Title }) {
			continue
		}
		p.Request = s.askDocs.NextRequest()
		s.recordLocked(s.actor(), kindAskDoc, p)
	}
}

func askMovedText(docs []askdoc.Payload) string {
	titles := make([]string, 0, len(docs))
	for _, p := range docs {
		titles = append(titles, strconv.Quote(p.Title))
	}
	return fmt.Sprintf(askMovedFormat, strings.Join(titles, ", "))
}

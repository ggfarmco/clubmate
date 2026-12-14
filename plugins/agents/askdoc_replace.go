package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/docrender"
)

const askMovedFormat = "[Clubmate handoff] Your ask doc %s moved here with the answers given so far and still waits for the user; the answers come to you as a prompt."

type askCarry struct {
	From     []string             `json:"from"`
	Answers  map[string]askAnswer `json:"answers,omitempty"`
	Comments []askComment         `json:"comments,omitempty"`
	DocNote  string               `json:"docNote,omitempty"`
}

func (a askAnswer) empty() bool {
	return len(a.Picks) == 0 && !a.None && a.Other == "" && a.Text == "" && a.Note == "" && !a.Skipped
}

func (s *session) waitingLocked() []*askDocState {
	var out []*askDocState
	for _, d := range s.askDocs {
		if d.waits() {
			out = append(out, d)
		}
	}
	return out
}

func (s *session) waitingAt(path string) []*askDocState {
	return slices.DeleteFunc(s.waitingLocked(), func(d *askDocState) bool { return d.Path != path })
}

func carryAsk(olds []*askDocState, doc docrender.AskDoc) *askCarry {
	c := &askCarry{Answers: map[string]askAnswer{}}
	taken := map[string]bool{}
	for _, d := range olds {
		c.From = append(c.From, d.Request)
		for _, q := range doc.Questions {
			old, ok := d.question(q.ID)
			if a := d.Answers[q.ID]; ok && !a.empty() && sameQuestion(old, q) {
				c.Answers[q.ID] = a
			}
		}
		for _, cm := range d.liveComments() {
			old, _ := d.block(cm.Block)
			b, ok := matchBlock(doc, old, taken)
			if !ok {
				c.DocNote = joinText(c.DocNote, "On "+blockName(old)+": "+cm.Text, true)
				continue
			}
			taken[b] = true
			c.Comments = append(c.Comments, askComment{ID: askCommentPrefix + strconv.Itoa(len(c.Comments)+1), Block: b, Text: cm.Text})
		}
		c.DocNote = joinText(c.DocNote, d.DocNote, true)
	}
	return c
}

func sameQuestion(old, q docrender.AskQuestion) bool {
	return old.Kind == q.Kind && slices.EqualFunc(old.Options, q.Options, func(a, b docrender.AskOption) bool { return a.Label == b.Label })
}

func matchBlock(doc docrender.AskDoc, old docrender.AskBlock, taken map[string]bool) (string, bool) {
	for _, b := range doc.Blocks {
		if !taken[b.ID] && b.Kind == old.Kind && b.Quote == old.Quote && b.Label == old.Label && !slices.ContainsFunc(doc.Questions, func(q docrender.AskQuestion) bool { return q.Block == b.ID }) {
			return b.ID, true
		}
	}
	return "", false
}

func blockName(b docrender.AskBlock) string {
	return strconv.Quote(cmp.Or(b.Quote, b.Label, b.Kind))
}

func (d *askDocState) seed(c *askCarry) {
	if c == nil {
		return
	}
	d.Answers = maps.Clone(c.Answers)
	if d.Answers == nil {
		d.Answers = map[string]askAnswer{}
	}
	d.Comments = slices.Clone(c.Comments)
	d.NextNote = len(c.Comments)
	d.DocNote = c.DocNote
}

func (c *askCarry) events(into *askDocState) []askEvent {
	var out []askEvent
	for _, q := range into.Doc.Questions {
		a, ok := c.Answers[q.ID]
		if !ok || !into.Answers[q.ID].empty() {
			continue
		}
		for _, v := range a.Picks {
			out = append(out, askEvent{Op: opPick, Q: q.ID, Value: v})
		}
		if a.None {
			out = append(out, askEvent{Op: opNone, Q: q.ID})
		}
		if a.Other != "" {
			out = append(out, askEvent{Op: opOther, Q: q.ID, Text: a.Other})
		}
		if a.Text != "" {
			out = append(out, askEvent{Op: opText, Q: q.ID, Text: a.Text})
		}
		if a.Note != "" {
			out = append(out, askEvent{Op: opNote, Q: q.ID, Text: a.Note})
		}
	}
	for _, cm := range c.Comments {
		out = append(out, askEvent{Op: opComment, B: cm.Block, Text: cm.Text, Add: true})
	}
	if c.DocNote != "" {
		out = append(out, askEvent{Op: opDocNote, Text: c.DocNote, Add: true})
	}
	return out
}

func (s *session) handOverLocked(d *askDocState) string {
	newer := s.waitingAt(d.Path)
	if len(newer) == 0 {
		return ""
	}
	into := newer[len(newer)-1]
	for _, ev := range carryAsk([]*askDocState{d}, into.Doc).events(into) {
		if into.check(ev) == nil {
			s.recordLocked(actorUser, kindAskPicked, askPicked{Request: into.Request, Event: ev})
		}
	}
	return into.Request
}

func (s *session) askDocsWaiting() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	var out []string
	for _, d := range s.waitingLocked() {
		if d.ChangeOf == "" {
			out = append(out, d.Request)
		}
	}
	return out
}

func (s *session) askDocsToMove(requests []string) []askDocPayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []askDocPayload
	for _, r := range requests {
		if _, d := s.askDocFor(r); d != nil && d.State == askCancelled {
			c := carryAsk([]*askDocState{d}, d.Doc)
			c.From = nil
			out = append(out, askDocPayload{Title: d.Title, Path: d.Path, Doc: d.Doc, Carry: c})
		}
	}
	return out
}

func (s *session) takeAskDocs(docs []askDocPayload) {
	if len(docs) == 0 {
		return
	}
	s.mu.Lock()
	s.loadLocked()
	for _, p := range docs {
		p.Request = askRequestPrefix + strconv.Itoa(len(s.askDocs)+1)
		s.recordLocked(s.actor(), kindAskDoc, p)
	}
	s.mu.Unlock()
	s.changed(changeStatus, true)
}

func askMovedText(docs []askDocPayload) string {
	titles := make([]string, 0, len(docs))
	for _, p := range docs {
		titles = append(titles, strconv.Quote(p.Title))
	}
	return fmt.Sprintf(askMovedFormat, strings.Join(titles, ", "))
}

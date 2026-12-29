package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/texts"
)

const (
	droppedFormat  = "[Clubmate] Your message to %q (%s) was not delivered: %s before it read it. It starts: %q"
	droppedClosed  = "the session closed"
	droppedHanded  = "the session was handed off (see its handoffTo in agents_sessions)"
	droppedRemoved = "its worktree was removed"
	droppedQuote   = 120
)

func (s *session) unreadLocked() []queuedPrompt {
	queue := slices.Clone(s.queue)
	if s.sending != nil {
		queue = slices.Insert(queue, 0, *s.sending)
	}
	return queue
}

func fromAgents(queue []queuedPrompt) []queuedPrompt {
	return slices.DeleteFunc(slices.Clone(queue), func(q queuedPrompt) bool { return q.From == "" || q.From == unknownCaller })
}

func (a *app) tellDropped(target record, dropped []queuedPrompt, reason string) {
	lines := map[string][]string{}
	for _, q := range dropped {
		lines[q.From] = append(lines[q.From], fmt.Sprintf(droppedFormat, texts.FirstLine(target.Title), target.ID, reason, clipRunes(texts.FirstLine(q.Text), droppedQuote)))
	}
	for from, told := range lines {
		sender := a.session(from)
		if sender == nil || a.closesToo(from) {
			continue
		}
		if err := a.submit(sender, &promptArgs{Text: strings.Join(told, "\n"), Queued: true, Notice: true}); !errors.Is(err, errClosed) {
			logError("tell a dropped prompt", err)
		}
	}
}

func (a *app) closesToo(sender string) bool {
	a.mu.Lock()
	dropping := a.dropped[sender] > 0
	a.mu.Unlock()
	return dropping || slices.ContainsFunc(a.watchdog.closingRoots(), func(root string) bool { return a.descendantOf(sender, root) })
}

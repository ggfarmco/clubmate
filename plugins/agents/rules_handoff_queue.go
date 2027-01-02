package main

import (
	"slices"
	"strings"
)

const (
	briefPrefix     = "handoff-"
	findingsMoved   = "[Clubmate handoff] A gate sent this to the earlier session, which did not read it:"
	handoffPartsGap = "\n\n"
)

// moveWay is where a waiting prompt of a session goes at a handoff.
type moveWay int

const (
	movePrompt moveWay = iota // into the queue of the next session
	moveText                  // into the text of the handoff: it is no prompt of its own
	moveUnsure                // the agent may have it: a person decides if it goes again
	moveDrop                  // it is about something that ends with the session
)

// moves is the only rule of what a handoff does with a waiting prompt.
func moves(p queuedPrompt) moveWay {
	switch {
	case p.Message != nil, p.QueueEntry != "", p.Land:
		return moveDrop
	case p.Sending, p.Steering:
		return moveUnsure
	case p.Gate:
		return moveText
	}
	return movePrompt
}

// passed is the queue of a session, sorted by what its handoff does with each prompt.
type passed struct {
	Queue   []queuedPrompt
	Unsure  []queuedPrompt
	Dropped []queuedPrompt
	// DocSent are the requests about a document that the session already gave to its agent, so the next session gives them no second time.
	DocSent []docSent
	Text    string
}

// passQueue sorts a queue. An answer sheet that still held a prompt back was sent before the handoff, so no prompt waits for it.
func passQueue(queue, unsure []queuedPrompt) passed {
	out := passed{Unsure: slices.Clone(unsure)}
	var found []string
	for _, p := range queue {
		way := moves(p)
		p.AskHold, p.Sending, p.Steering, p.AfterTool = "", false, false, false
		switch way {
		case movePrompt:
			out.Queue = append(out.Queue, p)
		case moveUnsure:
			out.Unsure = append(out.Unsure, p)
		case moveDrop:
			out.Dropped = append(out.Dropped, p)
		case moveText:
			found = append(found, p.Text)
		}
	}
	if len(found) > 0 {
		out.Text = strings.Join(append([]string{findingsMoved}, found...), handoffPartsGap)
	}
	return out
}

func hasPrompt(queue []queuedPrompt, id string) bool {
	return slices.ContainsFunc(queue, func(p queuedPrompt) bool { return p.ID == id })
}

// hasNewer reports whether the queue holds a prompt that was not in seen.
func hasNewer(queue, seen []queuedPrompt) bool {
	return slices.ContainsFunc(queue, func(q queuedPrompt) bool { return !hasPrompt(seen, q.ID) })
}

// addToBrief writes into the first prompt what became known only when the old session closed.
func addToBrief(queue []queuedPrompt, id string, parts ...string) []queuedPrompt {
	queue = slices.Clone(queue)
	i := slices.IndexFunc(queue, func(p queuedPrompt) bool { return p.ID == id })
	if i < 0 {
		return queue
	}
	for _, part := range parts {
		if part != "" && !strings.Contains(queue[i].Text, part) {
			queue[i].Text += handoffPartsGap + part
		}
	}
	return queue
}

func briefID(heir string) string { return briefPrefix + heir }

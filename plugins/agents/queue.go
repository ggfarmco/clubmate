package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/transcript"
)

const (
	queueSpillBytes = 64 << 10
	queueSpillName  = "queue.json"
)

type composerDraft struct {
	Text string `json:"text"`
	Rev  int64  `json:"rev"`
}

type queuedPrompt struct {
	ID          string       `json:"id"`
	Text        string       `json:"text,omitempty"`
	Attachments []attachment `json:"attachments,omitempty"`
	From        string       `json:"from,omitempty"`
	Voice       bool         `json:"voice,omitempty"`
	Review      *reviewSent  `json:"review,omitempty"`
	Answered    []string     `json:"answered,omitempty"`
	Sending     bool         `json:"sending,omitempty"`
	Parts       []string     `json:"-"`
	Land        bool         `json:"-"`
	QueueEntry  string       `json:"queueEntry,omitempty"`
	Gate        bool         `json:"gate,omitempty"`
	Message     *gateMessage `json:"message,omitempty"`
	Relayed     bool         `json:"relayed,omitempty"`
	AfterTool   bool         `json:"afterTool,omitempty"`
	Steering    bool         `json:"steering,omitempty"`
	Now         bool         `json:"now,omitempty"`
	WaitTold    bool         `json:"-"`
	AskHold     string       `json:"askHold,omitempty"`
	Lead        string       `json:"lead,omitempty"`
	Notice      bool         `json:"notice,omitempty"`
	At          time.Time    `json:"at,omitzero"`
	Answers     bool         `json:"answers,omitempty"`
	By          string       `json:"by,omitempty"`
	Keyless     bool         `json:"keyless,omitempty"`
	// Auto marks a prompt that Clubmate wrote to continue a turn. A Stop of its turn drops it, and it never joins another prompt.
	Auto bool `json:"auto,omitempty"`
	// Route is how the prompt went to Codex. The route of the session can be another one after a restart.
	Route string `json:"route,omitempty"`
	// Doc is the request about a document that this prompt carries, and ready is set while its check is good. Without ready it does not go.
	// The id of the prompt can change with "Send again", and Doc stays.
	Doc   string `json:"doc,omitempty"`
	ready *docReady
	// Continues marks a prompt that goes on with the turn before it and is not Auto.
	Continues bool `json:"continues,omitempty"`
}

func (q *turnQueueSection) holdUnsaved() {
	q.unsaved = true
}

func (q *turnQueueSection) release() bool {
	held := q.unsaved
	q.unsaved = false
	return held
}

func (q *turnQueueSection) sends(queue []queuedPrompt) bool {
	return len(queue) > 0 && !q.holds() && queue[0].AskHold == "" && (queue[0].Doc == "" || queue[0].ready != nil)
}

func (q *turnQueueSection) holds() bool { return q.unsaved || q.checks }

func (s *session) enqueueLocked(args promptArgs) {
	if args.Auto {
		s.queue = withoutAuto(s.queue)
	}
	s.queue = append(s.queue, s.queuedLocked(args))
	if args.Auto || args.Continues || args.Message != nil {
		s.queue = beforeDocs(s.queue)
	}
	now := time.Now().UTC()
	s.rec.Applied = pluginsdk.FinishApplied(pluginsdk.StartApplied(s.rec.Applied, args.ID, now), args.ID)
}

func withoutAuto(queue []queuedPrompt) []queuedPrompt {
	return slices.DeleteFunc(slices.Clone(queue), func(q queuedPrompt) bool { return q.Auto })
}

func (q turnQueueSection) applied(id string) bool {
	return pluginsdk.AppliedState(q.Applied, id) != ""
}

func (q *turnQueueSection) forget(request string) {
	q.Applied = slices.DeleteFunc(slices.Clone(q.Applied), func(d pluginsdk.Applied) bool { return d.ID == request })
}

// markStopping is for a record that is saved: a Stop of the user waits for the agent, so a restart does not continue the turn.
func (q *turnQueueSection) markStopping(waits bool) {
	q.Stopping = waits
}

func (q *turnQueueSection) takeStopping() bool {
	stopping := q.Stopping
	q.Stopping = false
	return stopping
}

func (q *turnQueueSection) addUnsure(p queuedPrompt) {
	p.Sending, p.AfterTool, p.Steering, p.ready = false, false, false, nil
	q.dropDoc(p.Doc)
	q.Unsure = append(slices.Clone(q.Unsure), p)
}

func (q *turnQueueSection) takeUnsure(id string) (queuedPrompt, bool) {
	i := slices.IndexFunc(q.Unsure, func(p queuedPrompt) bool { return p.ID == id })
	if i < 0 {
		return queuedPrompt{}, false
	}
	p := q.Unsure[i]
	q.Unsure = slices.Delete(slices.Clone(q.Unsure), i, i+1)
	return p, true
}

// claimReturn and giveBack run under the same session lock. A retry
// after took must not add another copy to the receiving composer.
func (q *turnQueueSection) claimReturn(key string) bool {
	if key == "" {
		return true
	}
	if q.applied(key) {
		return false
	}
	q.Applied = pluginsdk.FinishApplied(pluginsdk.StartApplied(q.Applied, key, time.Now().UTC()), key)
	return true
}

func (q *turnQueueSection) giveBack(it sdui.Returned) {
	it.ID, it.At = rand.Text(), time.Now().UTC()
	q.Returned = append(slices.Clone(q.Returned), it)
}

func (q *turnQueueSection) took(id, device string, now time.Time) bool {
	for i, it := range returnedAt(q.Returned, now) {
		if it.ID != id {
			continue
		}
		if it.Device != "" && it.Device != device {
			return false
		}
		q.Returned = slices.Delete(slices.Clone(q.Returned), i, i+1)
		break
	}
	return true
}

// returnOldDraft names the item by the draft, so a stop before the record is written cannot make two of it.
func (q *turnQueueSection) returnOldDraft(at time.Time) bool {
	d := q.ComposerDraft
	if d == nil && q.DraftRev == 0 {
		return false
	}
	q.ComposerDraft, q.DraftRev = nil, 0
	if d != nil && strings.TrimSpace(d.Text) != "" {
		q.Returned = append(slices.Clone(q.Returned), sdui.Returned{ID: fmt.Sprintf("draft-%d", d.Rev), Text: d.Text, At: at})
	}
	return true
}

func (q turnQueueSection) oldDraft() *composerDraft {
	for _, it := range slices.Backward(q.Returned) {
		if it.Text != "" {
			return &composerDraft{Text: it.Text, Rev: it.At.UnixMilli()}
		}
	}
	return nil
}

// take adds the prompts that the next session does not have yet. A repeat after an error adds none a second time.
func (q *turnQueueSection) take(queue []queuedPrompt, from passed, now time.Time) []queuedPrompt {
	for _, p := range from.Queue {
		if q.applied(p.ID) || hasPrompt(queue, p.ID) {
			continue
		}
		queue = append(slices.Clone(queue), p)
		q.Applied = pluginsdk.FinishApplied(pluginsdk.StartApplied(q.Applied, p.ID, now), p.ID)
	}
	for _, p := range from.Unsure {
		if !hasPrompt(q.Unsure, p.ID) {
			q.addUnsure(p)
		}
	}
	for _, d := range from.DocSent {
		if q.sentDoc(d.ID) == nil {
			// The numbers of its turns are of the earlier session.
			d.Turn = 0
			q.DocSent = append(slices.Clone(q.DocSent), d)
		}
	}
	return queue
}

// ended is what a session had when another one took its work: the write that ends it can fail, and then it has all of it again.
type ended struct {
	queue, unsure []queuedPrompt
	wait          *limitWait
	tail          *turnTail
}

// end takes the work out of a session that another one continues.
func (q *turnQueueSection) end(queue []queuedPrompt) ended {
	e := ended{queue: queue, unsure: q.Unsure, tail: q.Tail, wait: q.takeLimitWait()}
	q.Unsure = nil
	q.leaveTail()
	return e
}

// reopen gives the work back. Nothing else changes the section between the two: the session starts no turn.
func (q *turnQueueSection) reopen(e ended) []queuedPrompt {
	q.Unsure, q.LimitWait, q.Tail = e.unsure, e.wait, e.tail
	return e.queue
}

func (s *session) requeueLocked(args promptArgs) {
	if strings.TrimSpace(args.Text) == "" && len(args.Attachments) == 0 {
		return
	}
	s.queue = slices.Insert(s.queue, 0, s.queuedLocked(args))
}

func (s *session) unqueue(id string) {
	s.mu.Lock()
	s.queue = slices.DeleteFunc(s.queue, func(q queuedPrompt) bool { return q.ID == id })
	s.rec.takeUnsure(id)
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

func storedQueue(queue []queuedPrompt) []queuedPrompt {
	out := make([]queuedPrompt, 0, len(queue))
	for _, q := range queue {
		if q.Land || slices.ContainsFunc(q.Attachments, func(a attachment) bool { return a.Data != "" && a.Path == "" }) {
			continue
		}
		q.Attachments = slices.Clone(q.Attachments)
		for i := range q.Attachments {
			if q.Attachments[i].Path != "" {
				q.Attachments[i].Data = ""
			}
		}
		out = append(out, q)
	}
	return out
}

func liveQueue(queue []queuedPrompt, live map[string]bool) []queuedPrompt {
	return slices.DeleteFunc(slices.Clone(queue), func(q queuedPrompt) bool { return q.QueueEntry != "" && !live[q.QueueEntry] })
}

// loadedQueue is what the start of the plugin learns of the queue of one session.
type loadedQueue struct {
	unsent  bool          // the prompt whose sending the stop cut short did not go
	cut     *queuedPrompt // the prompt that went out with no answer before the stop
	waits   bool          // a prompt waits
	settled bool          // the record changed
}

// loadQueue takes the stored queue back at the start of the plugin. A closed session has none, except while its handoff is not
// finished: the prompts wait there for the next session.
func (s *session) loadQueue(stateDir string, queue []queuedPrompt, spilled bool) loadedQueue {
	rec := s.snapshot()
	if rec.closed() && !rec.handingOff() {
		return loadedQueue{}
	}
	if spilled {
		var err error
		if queue, err = readSpilledQueue(stateDir, rec.ID); err != nil {
			fmt.Fprintln(os.Stderr, "agents: read spilled queue:", err)
		}
	}
	stored := slices.Clone(queue)
	queue, unsent, cut := restoredQueue(stateDir, rec, queue)
	s.restoreQueue(queue)
	queue = s.queued()
	docPrompt{s: s}.restore(stored, queue)
	return loadedQueue{unsent: unsent, cut: cut, waits: len(queue) > 0, settled: s.settleDelivered(stored, queue)}
}

func (s *session) restoreQueue(queue []queuedPrompt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = nil
	for _, q := range queue {
		if afterCut(q.Steering, false) == harness.SteerUnknown {
			s.rec.addUnsure(q)
			continue
		}
		q.AfterTool, q.Steering = false, false
		s.queue = append(s.queue, q)
	}
}

func (s *session) queued() []queuedPrompt {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.queue)
}

func (s *session) queuedLocked(args promptArgs) queuedPrompt {
	s.leakLocked(promptSurface(args), maskPromptArgs(s.masks, &args))
	if args.At.IsZero() {
		args.At = time.Now().UTC()
	}
	return queuedPrompt{ID: cmp.Or(args.ID, rand.Text()), Text: args.Text, Attachments: args.Attachments, From: args.From, Voice: args.Voice, Review: args.Review, Answered: args.Answered, Land: args.Land, QueueEntry: args.QueueEntry, Gate: args.Gate, Message: args.Message, Relayed: !args.User, AskHold: args.AskHold, Lead: args.Lead, Notice: args.Notice, At: args.At, Answers: args.Answers, By: args.By, Keyless: args.Keyless, Auto: args.Auto, Doc: args.Doc, ready: args.ready, Continues: args.Continues}
}

// sign names the author of a prompt before the write to the queue, and refuses one who may not start agents. An answer to what
// the session asked needs no key: the session waits for it.
func (p *promptArgs) sign(ctx context.Context) error {
	p.By = pluginsdk.AskedBy(ctx)
	_, plugin := pluginsdk.OnBehalf(ctx)
	p.Keyless = p.By != "" && (plugin || p.Keyless || p.Answers || p.question != "" || len(p.Answered) > 0)
	if p.Keyless {
		return nil
	}
	return pluginsdk.NeedsKey(p.By, doingMessage)
}

func (q queuedPrompt) mayRun() bool {
	return q.Keyless || contract.AuthorMayStart(q.By)
}

// holdUnkeyed takes the prompts out of the queue whose author lost the right to start agents since they were written.
// The text stays in the chat, and a person who may send it does so with "Send again".
func (q *turnQueueSection) holdUnkeyed(queue []queuedPrompt) (run []queuedPrompt, some bool) {
	run = make([]queuedPrompt, 0, len(queue))
	held := slices.Clone(q.Unsure)
	for _, p := range queue {
		if p.mayRun() {
			run = append(run, p)
		} else {
			held = append(held, p)
		}
	}
	if len(run) == len(queue) {
		return queue, false
	}
	q.Unsure = held
	return run, true
}

func (s *session) dequeueLocked() (promptArgs, bool) {
	s.requeueSendingLocked()
	if s.rec.handingOff() || !s.rec.sends(s.queue) || s.steeringLocked() {
		return promptArgs{}, false
	}
	from, voice := s.queue[0].From, s.queue[0].Voice
	n := slices.IndexFunc(s.queue, func(q queuedPrompt) bool {
		return q.From != from || q.Voice != voice || q.Review != nil || q.Message != nil || q.AskHold != "" || q.Lead != "" || q.Answers || q.Auto || q.Doc != "" || q.By != s.queue[0].By || q.Keyless != s.queue[0].Keyless
	})
	switch {
	case s.queue[0].Route != "", s.queue[0].Review != nil, s.queue[0].Message != nil, s.queue[0].Lead != "", s.queue[0].Answers, s.queue[0].Auto, s.queue[0].Doc != "":
		n = 1
	case n < 0:
		n = len(s.queue)
	}
	parts := s.queue[:n]
	s.queue = slices.Clone(s.queue[n:])
	args := promptArgs{From: from, Voice: voice, Review: parts[0].Review, Lead: parts[0].Lead, Answers: parts[0].Answers, By: parts[0].By, Keyless: parts[0].Keyless, Auto: parts[0].Auto, Doc: parts[0].Doc, ready: parts[0].ready, Continues: parts[0].Continues, User: slices.ContainsFunc(parts, func(q queuedPrompt) bool { return !q.Relayed })}
	var texts, ids []string
	for _, q := range parts {
		ids = append(ids, q.ID)
		ids = append(ids, q.Parts...)
		if strings.TrimSpace(q.Text) != "" {
			texts = append(texts, q.Text)
		}
		args.Attachments = append(args.Attachments, q.Attachments...)
		args.Answered = append(args.Answered, q.Answered...)
		args.Message = cmp.Or(args.Message, q.Message)
		args.At = later(args.At, q.At)
	}
	args.Text = strings.Join(texts, "\n\n")
	sending := s.queuedLocked(args)
	sending.Sending, sending.Parts = true, ids
	if n == 1 {
		sending.ID = parts[0].ID // the id goes to the agent, so it stays the same for a prompt that comes back
	}
	sending.Land = !slices.ContainsFunc(parts, func(q queuedPrompt) bool { return !q.Land })
	if !slices.ContainsFunc(parts, func(q queuedPrompt) bool { return q.QueueEntry != parts[0].QueueEntry }) {
		sending.QueueEntry = parts[0].QueueEntry
	}
	sending.Gate = !slices.ContainsFunc(parts, func(q queuedPrompt) bool { return !q.Gate })
	sending.Notice = !slices.ContainsFunc(parts, func(q queuedPrompt) bool { return !q.Notice })
	s.sending = &sending
	if args.ready != nil {
		args.Text = args.ready.text
	}
	return args, true
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (s *session) requeueSendingLocked() {
	q := s.sending
	s.sending = nil
	if q == nil || strings.TrimSpace(q.Text) == "" && len(q.Attachments) == 0 {
		return
	}
	q.Sending, q.Route, q.ready = false, "", nil
	s.queue = slices.Insert(s.queue, 0, *q)
}

func (s *session) recordSentLocked(p promptPayload) {
	if q := s.sending; q != nil {
		p.Sent, p.Queued = q.ID, q.Parts
		if q.ready != nil {
			s.rec.openDoc(q.Doc, s.turn, q.ready.told)
		}
		s.sending, s.rec.unanswered = nil, nil
		if keepsUnanswered(s.rec.Agent) {
			s.rec.unanswered = q
		}
		if q.Message != nil {
			s.rec.Calls = toldCalls(s.rec.Calls, q.Message.Call, true)
			delete(s.telling, q.Message.Call)
		}
	}
	s.recordLocked(promptActor(p.From), kindPrompt, p)
}

func (s *session) sendingEntry() *entry {
	s.mu.Lock()
	if s.sending == nil {
		s.mu.Unlock()
		return nil
	}
	q, turn, root := *s.sending, s.turn, s.rec.Worktree
	s.mu.Unlock()
	atts := slices.Clone(q.Attachments)
	var images []string
	for i := range atts {
		atts[i].Data = ""
		if atts[i].Kind == "image" {
			images = append(images, atts[i].Path)
		}
	}
	blocks := promptBlocks(promptArgs{Text: q.Text, Attachments: atts}, root, harness.PromptCaps{Image: true})
	en := &entry{Kind: entryUser, ID: promptEntryID(turn), Turn: turn}
	fillPrompt(en, promptPayload{SentPrompt: harness.SentPrompt{Prompt: blocks}, From: q.From, Voice: q.Voice, Review: q.Review})
	en.Images = transcript.SentImageRefs(images)
	return en
}

func (s *session) storedQueueLocked() []queuedPrompt {
	first := cmp.Or(s.sending, s.rec.unanswered)
	if first == nil {
		return storedQueue(s.queue)
	}
	return storedQueue(append([]queuedPrompt{*first}, s.queue...))
}

func restoredQueue(stateDir string, rec record, queue []queuedPrompt) (_ []queuedPrompt, unsent bool, cut *queuedPrompt) {
	if len(queue) == 0 {
		return queue, false, nil
	}
	sent := sentInLog(logPath(stateDir, rec.ID), queue)
	first := queue[0]
	cut = cutPrompt(rec.Agent, queue, sent)
	queue = slices.DeleteFunc(queue, func(q queuedPrompt) bool { return afterCut(q.Steering, sent[q.ID]) == harness.SteerSent })
	unsent = first.Sending && !sent[first.ID]
	if unsent {
		queue[0].Sending = false
	}
	return queue, unsent, cut
}

func sentInLog(path string, queue []queuedPrompt) map[string]bool {
	ids := make([][]byte, 0, len(queue))
	for _, q := range queue {
		ids = append(ids, []byte(q.ID))
	}
	sent := map[string]bool{}
	err := newEventLog(path).Scan(func(line []byte) bool {
		return slices.ContainsFunc(ids, func(id []byte) bool { return bytes.Contains(line, id) })
	}, func(e envelope) {
		var p promptPayload
		if e.Kind == kindUnsent {
			var u unsentPayload
			if json.Unmarshal(e.Payload, &u) == nil {
				delete(sent, u.Prompt)
			}
			return
		}
		if e.Kind != kindPrompt || json.Unmarshal(e.Payload, &p) != nil {
			return
		}
		sent[p.Sent] = true
		for _, id := range p.Queued {
			sent[id] = true
		}
	})
	if err != nil {
		return nil
	}
	delete(sent, "")
	return sent
}

func queueSpillPath(stateDir, session string) string {
	return filepath.Join(uploads(stateDir, session), queueSpillName)
}

func spillQueue(stateDir, session string, queue []queuedPrompt) (bool, error) {
	path := queueSpillPath(stateDir, session)
	raw, err := json.Marshal(queue)
	if err != nil || len(raw) <= queueSpillBytes {
		return false, err
	}
	if err := files.Save(path, raw); err != nil {
		return false, err
	}
	return true, nil
}

func dropSpilledQueue(stateDir, session string) error {
	if err := os.Remove(queueSpillPath(stateDir, session)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func readSpilledQueue(stateDir, session string) ([]queuedPrompt, error) {
	path := queueSpillPath(stateDir, session)
	raw, err := os.ReadFile(path)
	var queue []queuedPrompt
	if err == nil {
		err = json.Unmarshal(raw, &queue)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		err = errors.Join(err, os.Rename(path, path+".bad"))
	}
	return queue, err
}

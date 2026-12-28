package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/id"
)

const (
	timelineChunk = 50
	timelineBytes = 128 << 10
	journalChunk  = 200
)

type Entry struct {
	ID   string    `json:"id"`
	At   time.Time `json:"at"`
	By   Address   `json:"by"`
	Kind string    `json:"kind"`
	From string    `json:"from,omitempty"`
	To   string    `json:"to,omitempty"`
	Step string    `json:"step,omitempty"`
	Why  string    `json:"why,omitempty"`
	Text string    `json:"text,omitempty"`
	Run  string    `json:"run,omitempty"`
	Back bool      `json:"back,omitempty"`

	ByFallback bool   `json:"byFallback,omitempty"`
	Ran        string `json:"ran,omitempty"`
	Aside      bool   `json:"aside,omitempty"`
	Council    string `json:"council,omitempty"`
	Role       string `json:"role,omitempty"`
	Word       string `json:"word,omitempty"`
	Talk       string `json:"talk,omitempty"`

	Cards []string `json:"cards,omitempty"`
	Send  string   `json:"send,omitempty"`
}

type JournalRef struct {
	Card  string `json:"card"`
	Entry string `json:"entry"`
}

type timeline struct {
	h       storage
	now     func() time.Time
	boardOf func(ws, card string) (string, bool)
	guard   func(ctx context.Context, ws, board string) error
	watch   []func(ws, card string)
	cards   sync.Map
	boards  sync.Map
}

type cardLine struct {
	mu      sync.Mutex
	loaded  bool
	entries []Entry
	last    piece
}

type piece struct {
	chunk int
	part  int
	from  int
	bytes int
}

func (p piece) next(pos, size int) piece {
	if chunk := pos / timelineChunk; chunk > p.chunk {
		return piece{chunk: chunk, from: pos, bytes: size}
	}
	if p.bytes > 0 && p.bytes+size > timelineBytes {
		return piece{chunk: p.chunk, part: p.part + 1, from: pos, bytes: size}
	}
	p.bytes += size
	return p
}

type journalIndex struct {
	wr      sync.Mutex
	mu      sync.Mutex
	loaded  bool
	checked bool
	refs    []JournalRef
	have    map[string]bool
}

func newTimeline(h storage, now func() time.Time, boardOf func(ws, card string) (string, bool)) *timeline {
	return &timeline{h: h, now: now, boardOf: boardOf}
}

func (t *timeline) load(ctx context.Context, ws, card string) error {
	line := t.line(ws, card)
	line.mu.Lock()
	defer line.mu.Unlock()
	return t.loadLine(ctx, line, ws, card)
}

func (t *timeline) append(ctx context.Context, ws, card string, e Entry) (Entry, error) {
	board, ok := t.boardOf(ws, card)
	if !ok {
		return Entry{}, errCardNotFound
	}
	if err := checkEntry(e); err != nil {
		return Entry{}, err
	}
	if t.guard != nil {
		if err := t.guard(ctx, ws, board); err != nil {
			return Entry{}, err
		}
	}
	line := t.line(ws, card)
	line.mu.Lock()
	defer line.mu.Unlock()
	if err := t.loadLine(ctx, line, ws, card); err != nil {
		return Entry{}, err
	}
	if e.ID != "" {
		if i := slices.IndexFunc(line.entries, func(old Entry) bool { return old.ID == e.ID }); i >= 0 {
			return line.entries[i], t.refer(ctx, ws, board, card, e.ID)
		}
	} else {
		e.ID = id.New(entryPrefix)
	}
	if e.At.IsZero() {
		e.At = t.now()
	}
	size, err := entrySize(e)
	if err != nil {
		return Entry{}, err
	}
	last := line.last.next(len(line.entries), size)
	stored := append(slices.Clone(line.entries[last.from:]), e)
	if err := t.h.StorageSet(ctx, tlKey(ws, card, last), stored); err != nil {
		return Entry{}, err
	}
	line.entries = append(line.entries, e)
	line.last = last
	for _, fn := range t.watch {
		fn(ws, card)
	}
	return e, t.refer(ctx, ws, board, card, e.ID)
}

func (t *timeline) refer(ctx context.Context, ws, board, card, entry string) error {
	if derivedBoard(board) {
		return nil
	}
	if err := t.index(ctx, ws, board, JournalRef{Card: card, Entry: entry}); err != nil {
		return fmt.Errorf("journal index: %w", err)
	}
	return nil
}

func (t *timeline) list(ws, card string, before, n int) []Entry {
	v, ok := t.cards.Load(ws + "/" + card)
	if !ok || n <= 0 {
		return nil
	}
	line := v.(*cardLine)
	line.mu.Lock()
	defer line.mu.Unlock()
	end := len(line.entries)
	if before > 0 {
		end = min(before, end)
	}
	return slices.Clone(line.entries[max(0, end-n):end])
}

func (t *timeline) count(ws, card string) int {
	v, ok := t.cards.Load(ws + "/" + card)
	if !ok {
		return 0
	}
	line := v.(*cardLine)
	line.mu.Lock()
	defer line.mu.Unlock()
	return len(line.entries)
}

func (t *timeline) line(ws, card string) *cardLine {
	v, _ := t.cards.LoadOrStore(ws+"/"+card, &cardLine{})
	return v.(*cardLine)
}

func (t *timeline) loadLine(ctx context.Context, line *cardLine, ws, card string) error {
	if line.loaded {
		return nil
	}
	keys, err := t.h.StorageList(ctx, tlPrefix(ws, card))
	if err != nil {
		return fmt.Errorf("list timeline: %w", err)
	}
	slices.Sort(keys)
	var entries []Entry
	var last piece
	seen := map[string]bool{}
	for _, key := range keys {
		var chunk []Entry
		if ok, err := t.h.StorageGet(ctx, key, &chunk); err != nil || !ok {
			return fmt.Errorf("read %s: %w", key, err)
		}
		if last, err = pieceOf(strings.TrimPrefix(key, tlPrefix(ws, card))); err != nil {
			return fmt.Errorf("read %s: %w", key, err)
		}
		last.from = len(entries)
		for _, e := range chunk {
			if seen[e.ID] {
				continue
			}
			size, err := entrySize(e)
			if err != nil {
				return fmt.Errorf("read %s: %w", key, err)
			}
			seen[e.ID] = true
			entries = append(entries, e)
			last.bytes += size
		}
	}
	line.entries, line.last = entries, last
	line.loaded = true
	return nil
}

func pieceOf(name string) (piece, error) {
	chunk, part, cut := strings.Cut(name, "-")
	n, err := strconv.Atoi(chunk)
	if err != nil {
		return piece{}, err
	}
	p := piece{chunk: n}
	if cut {
		p.part, err = strconv.Atoi(part)
	}
	return p, err
}

func entrySize(e Entry) (int, error) {
	raw, err := json.Marshal(e)
	return len(raw) + len(","), err
}

func (t *timeline) index(ctx context.Context, ws, board string, ref JournalRef) error {
	idx := t.boardIndex(ws, board)
	idx.wr.Lock()
	defer idx.wr.Unlock()
	if err := t.loadIndex(ctx, idx, ws, board); err != nil {
		return err
	}
	if idx.have[ref.Entry] {
		return nil
	}
	chunk := len(idx.refs) / journalChunk
	stored := append(slices.Clone(idx.refs[chunk*journalChunk:]), ref)
	if err := t.h.StorageSet(ctx, tlbKey(ws, board, chunk), stored); err != nil {
		idx.setChecked(false)
		return err
	}
	idx.mu.Lock()
	idx.refs = append(idx.refs, ref)
	idx.have[ref.Entry] = true
	idx.mu.Unlock()
	return nil
}

func (t *timeline) journal(ws, board string) []JournalRef {
	v, ok := t.boards.Load(ws + "/" + board)
	if !ok {
		return nil
	}
	idx := v.(*journalIndex)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return slices.Clone(idx.refs)
}

func (t *timeline) loadJournal(ctx context.Context, ws, board string, cards []string) error {
	idx := t.boardIndex(ws, board)
	idx.wr.Lock()
	err := t.loadIndex(ctx, idx, ws, board)
	idx.wr.Unlock()
	if err != nil {
		return err
	}
	if idx.isChecked() {
		return nil
	}
	at := map[string]time.Time{}
	var all []JournalRef
	for _, card := range cards {
		if err := t.load(ctx, ws, card); err != nil {
			return err
		}
		for _, e := range t.list(ws, card, 0, t.count(ws, card)) {
			at[e.ID] = e.At
			all = append(all, JournalRef{Card: card, Entry: e.ID})
		}
	}
	idx.wr.Lock()
	defer idx.wr.Unlock()
	return t.reconcile(ctx, idx, ws, board, all, at)
}

func (t *timeline) reconcile(ctx context.Context, idx *journalIndex, ws, board string, all []JournalRef, at map[string]time.Time) error {
	var missing []JournalRef
	for _, ref := range all {
		if !idx.have[ref.Entry] {
			missing = append(missing, ref)
		}
	}
	if len(missing) == 0 {
		idx.setChecked(true)
		return nil
	}
	slices.SortFunc(missing, func(x, y JournalRef) int {
		return cmp.Or(at[x.Entry].Compare(at[y.Entry]), cmp.Compare(x.Entry, y.Entry))
	})
	refs := slices.Clone(idx.refs)
	for _, m := range missing {
		pos := slices.IndexFunc(refs, func(r JournalRef) bool {
			when, known := at[r.Entry]
			return known && when.After(at[m.Entry])
		})
		if pos < 0 {
			pos = len(refs)
		}
		refs = slices.Insert(refs, pos, m)
	}
	for chunk := 0; chunk*journalChunk < len(refs); chunk++ {
		part := refs[chunk*journalChunk : min(len(refs), (chunk+1)*journalChunk)]
		if err := t.h.StorageSet(ctx, tlbKey(ws, board, chunk), part); err != nil {
			return fmt.Errorf("rebuild journal index: %w", err)
		}
	}
	idx.mu.Lock()
	idx.refs = refs
	for _, m := range missing {
		idx.have[m.Entry] = true
	}
	idx.checked = true
	idx.mu.Unlock()
	return nil
}

func (t *timeline) boardIndex(ws, board string) *journalIndex {
	v, _ := t.boards.LoadOrStore(ws+"/"+board, &journalIndex{})
	return v.(*journalIndex)
}

func (t *timeline) loadIndex(ctx context.Context, idx *journalIndex, ws, board string) error {
	if idx.loaded {
		return nil
	}
	keys, err := t.h.StorageList(ctx, tlbPrefix(ws, board))
	if err != nil {
		return err
	}
	slices.Sort(keys)
	var refs []JournalRef
	for _, key := range keys {
		var chunk []JournalRef
		if ok, err := t.h.StorageGet(ctx, key, &chunk); err != nil || !ok {
			return fmt.Errorf("read %s: %w", key, err)
		}
		refs = append(refs, chunk...)
	}
	have := make(map[string]bool, len(refs))
	for _, ref := range refs {
		have[ref.Entry] = true
	}
	idx.mu.Lock()
	idx.refs, idx.have, idx.loaded = refs, have, true
	idx.mu.Unlock()
	return nil
}

func (idx *journalIndex) setChecked(v bool) {
	idx.mu.Lock()
	idx.checked = v
	idx.mu.Unlock()
}

func (idx *journalIndex) isChecked() bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.checked
}

func checkEntry(e Entry) error {
	switch e.Kind {
	case entryMove, entryPost, entryVerdict, entryMark, entryRetro, entryOpinion, entryVote:
	default:
		return fmt.Errorf("timeline entry kind %q is not known", e.Kind)
	}
	if _, _, err := ParseAddress(string(e.By)); err != nil {
		return errors.Join(errors.New("timeline entry needs a valid by"), err)
	}
	return nil
}

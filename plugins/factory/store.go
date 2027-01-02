package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/plugins/internal/agentsapi"
)

type storage interface {
	StorageList(ctx context.Context, prefix string) ([]string, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageDeletePrefix(ctx context.Context, prefix string) error
}

// noStorage is under the copy that a reader sees: the copy is complete, so nothing is read or written there.
type noStorage struct{}

func (noStorage) StorageList(context.Context, string) ([]string, error) { return nil, nil }
func (noStorage) StorageGet(context.Context, string, any) (bool, error) { return false, nil }
func (noStorage) StorageSet(context.Context, string, any) error         { return errReadOnly }
func (noStorage) StorageDelete(context.Context, string) error           { return errReadOnly }
func (noStorage) StorageDeletePrefix(context.Context, string) error     { return errReadOnly }

var (
	errBoardNotFound = errors.New("board not found")
	errCardNotFound  = errors.New("card not found")
	errReadOnly      = errors.New("you can only read this board")
)

type store struct {
	h     storage
	now   func() time.Time
	locks sync.Map
	mu    sync.RWMutex
	state map[string]*workspaceState
	auto  sync.Map

	readOnly bool
	machine  func(ctx context.Context) (string, error)
	watchers []func(ws, card, board string)
	loadMore func(ctx context.Context, ws string) error
}

func (s *store) touched(ws, card, board string) {
	for _, fn := range s.watchers {
		fn(ws, card, board)
	}
}

func (s *store) watch(fn func(ws, card, board string)) {
	s.watchers = append(s.watchers, fn)
}

func (s *store) mayWrite(ctx context.Context, ws string) error {
	if s.readOnly {
		return errReadOnly
	}
	return s.ensure(ctx, ws)
}

type workspaceState struct {
	boards   map[string]Board
	cards    map[string]Card
	logs     map[string][]spell
	spends   map[string]cardSpending
	weeks    []agentsapi.SpendWeek
	requests map[string]Request
	byCard   map[string]map[string]bool
	agents   map[string]Agent
	claims   map[string]claim
	past     map[string][]pastRun
	opinions map[string]opinion
	retros   map[string]Retro
	wakes    map[string]heldWake
	sent     map[string]map[string]delivery
	stood    map[string]stood
	seq      int
}

func newStore(h storage, now func() time.Time) *store {
	return &store{h: h, now: now, machine: readMachine, state: map[string]*workspaceState{}}
}

func (s *store) board(ws, id string) (Board, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return Board{}, false
	}
	return st.board(id)
}

func (st *workspaceState) board(id string) (Board, bool) {
	b, ok := st.boards[id]
	if live, parent, derived := strings.Cut(id, partMark); derived {
		c, found := st.cards[parent]
		if b, ok = st.boards[live]; !ok || !found || c.Board != live {
			return Board{}, false
		}
		return partBoard(b, c), true
	}
	return b.clone(), ok
}

func (s *store) storedBoard(ws, id string) (Board, bool) {
	if derivedBoard(id) {
		return Board{}, false
	}
	return s.board(ws, id)
}

func (s *store) boards(ws string) []Board {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]Board, 0, len(st.boards))
	for _, b := range st.boards {
		out = append(out, b.clone())
	}
	sortBoards(out)
	return out
}

func (s *store) card(ws, id string) (Card, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return Card{}, false
	}
	c, ok := st.cards[id]
	return c.clone(), ok
}

// cards gives the ordinary cards: what a board shows and counts. An empty board means every board.
func (s *store) cards(ws, board string) []Card {
	return s.cardsWhere(ws, func(c Card) bool { return c.Epic == nil && c.Part == nil && (board == "" || c.Board == board) })
}

func (s *store) addBoard(ctx context.Context, ws string, b Board, by Editor) (Board, error) {
	if err := s.ensure(ctx, ws); err != nil {
		return Board{}, err
	}
	defer s.lock(ws)()
	if b.ID == "" {
		b.ID = id.New("fb")
	}
	if stored, ok := s.board(ws, b.ID); ok {
		return stored, nil
	}
	if err := mayBuildAll(ctx); err != nil {
		return Board{}, err
	}
	b.Edit, b.Edited = 1, &by
	if err := s.h.StorageSet(ctx, boardKey(ws, b.ID), b); err != nil {
		return Board{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].boards[b.ID] = b.clone()
	s.touched(ws, "", b.ID)
	return b.clone(), nil
}

func (s *store) mutateBoard(ctx context.Context, ws, id string, by Editor, fn func(*Board) error) (Board, error) {
	if err := s.mayWrite(ctx, ws); err != nil {
		return Board{}, err
	}
	defer s.lock(ws)()
	b, ok := s.storedBoard(ws, id)
	if !ok {
		return Board{}, errBoardNotFound
	}
	if err := mayChange(ctx, b.ID, contract.RightBoardBuild); err != nil {
		return Board{}, err
	}
	before := b.clone()
	if err := fn(&b); err != nil {
		return Board{}, err
	}
	if err := s.mayFree(ctx, ws, before, b, nil); err != nil {
		return Board{}, err
	}
	err := s.putBoardLocked(ctx, ws, before, &b, by)
	return b, err
}

func (s *store) mutateBoardCards(ctx context.Context, ws, id string, by Editor, fn func(*Board, []Card) ([]Card, error)) (Board, []Card, error) {
	if err := s.mayWrite(ctx, ws); err != nil {
		return Board{}, nil, err
	}
	defer s.lock(ws)()
	b, ok := s.storedBoard(ws, id)
	if !ok {
		return Board{}, nil, errBoardNotFound
	}
	if err := mayChange(ctx, b.ID, contract.RightBoardBuild); err != nil {
		return Board{}, nil, err
	}
	before := b.clone()
	changed, err := fn(&b, s.cardsAll(ws, id))
	if err != nil {
		return Board{}, nil, err
	}
	if err := s.mayFree(ctx, ws, before, b, changed); err != nil {
		return Board{}, nil, err
	}
	if err := s.putBoardLocked(ctx, ws, before, &b, by); err != nil {
		return Board{}, nil, err
	}
	var errs []error
	stored := make([]Card, 0, len(changed))
	for _, c := range changed {
		c.Updated = s.now()
		if err := s.putCardLocked(ctx, ws, &c, c.Updated, nil); err != nil {
			errs = append(errs, fmt.Errorf("card #%d: %w", c.Number, err))
			continue
		}
		s.touched(ws, c.ID, "")
		stored = append(stored, c)
	}
	return b, stored, errors.Join(errs...)
}

// mayFree asks for the team key when an edit of the board would start an agent on a card that waits for the owner's start. Changed are the cards that the edit moves.
func (s *store) mayFree(ctx context.Context, ws string, before, after Board, changed []Card) error {
	was := s.cardsAll(ws, before.ID)
	now := slices.Clone(was)
	for _, c := range changed {
		if i := slices.IndexFunc(now, func(o Card) bool { return o.ID == c.ID }); i >= 0 {
			now[i] = c
		}
	}
	if !freesUnstarted(before, after, was, now) {
		return nil
	}
	return mayWake(ctx, "Giving a card that a person brought to an agent")
}

func (s *store) putBoardLocked(ctx context.Context, ws string, before Board, b *Board, by Editor) error {
	if !settle(before, b, by) {
		return nil
	}
	if err := s.h.StorageSet(ctx, boardKey(ws, b.ID), b); err != nil {
		*b = Board{}
		return err
	}
	s.mu.Lock()
	s.state[ws].boards[b.ID] = b.clone()
	s.mu.Unlock()
	s.touched(ws, "", b.ID)
	return nil
}

func (s *store) mutateCard(ctx context.Context, ws, id string, fn func(*Card) error) (Card, error) {
	if err := s.mayWrite(ctx, ws); err != nil {
		return Card{}, err
	}
	defer s.lock(ws)()
	c, ok := s.card(ws, id)
	if !ok {
		return Card{}, errCardNotFound
	}
	if err := mayChange(ctx, c.Board, contract.RightBoardAct); err != nil {
		return Card{}, err
	}
	if c.Part != nil {
		return Card{}, errPartHistory
	}
	if err := fn(&c); err != nil {
		return Card{}, err
	}
	c.ID = id
	c.Updated = s.now()
	if err := s.putCardLocked(ctx, ws, &c, c.Updated, nil); err != nil {
		return Card{}, err
	}
	s.touched(ws, id, "")
	return c, nil
}

func (s *store) addCard(ctx context.Context, ws string, c Card) (Card, error) {
	if err := s.mayWrite(ctx, ws); err != nil {
		return Card{}, err
	}
	defer s.lock(ws)()
	return s.addCardLocked(ctx, ws, c)
}

func (s *store) addCardLocked(ctx context.Context, ws string, c Card) (Card, error) {
	if old, ok := s.card(ws, c.ID); ok {
		return old, nil
	}
	if err := mayChange(ctx, c.Board, contract.RightBoardAct); err != nil {
		return Card{}, err
	}
	var err error
	if c.Number, err = s.reserveNumbersLocked(ctx, ws, 1); err != nil {
		return Card{}, err
	}
	return s.putNewLocked(ctx, ws, c)
}

// reserveNumbersLocked takes the next n card numbers and gives the first one. No other card gets them, also when a card with one is never stored.
func (s *store) reserveNumbersLocked(ctx context.Context, ws string, n int) (int, error) {
	s.mu.RLock()
	seq := s.state[ws].seq
	s.mu.RUnlock()
	if err := s.h.StorageSet(ctx, seqKey(ws), seq+n); err != nil {
		return 0, err
	}
	s.mu.Lock()
	s.state[ws].seq = seq + n
	s.mu.Unlock()
	return seq + 1, nil
}

// putNewLocked stores a new card under the number it has. A card with the same id comes back as it is stored.
func (s *store) putNewLocked(ctx context.Context, ws string, c Card) (Card, error) {
	if old, ok := s.card(ws, c.ID); ok {
		return old, nil
	}
	if err := mayChange(ctx, c.Board, contract.RightBoardAct); err != nil {
		return Card{}, err
	}
	c.ID = cmp.Or(c.ID, id.New(cardIDPrefix))
	c.Unstarted = isPerson(c.BroughtBy)
	if c.Since.IsZero() {
		c.Since = s.now()
	}
	c.Updated = c.Since
	if err := s.putCardLocked(ctx, ws, &c, c.Updated, nil); err != nil {
		return Card{}, err
	}
	s.touched(ws, c.ID, "")
	return c, nil
}

func (s *store) ensure(ctx context.Context, ws string) error {
	if s.loaded(ws) {
		return nil
	}
	defer s.lock(ws)()
	if s.loaded(ws) {
		return nil
	}
	st, err := s.load(ctx, ws)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws] = st
	return nil
}

func (s *store) loaded(ws string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state[ws] != nil
}

func emptyState() *workspaceState {
	return &workspaceState{
		boards:   map[string]Board{},
		cards:    map[string]Card{},
		logs:     map[string][]spell{},
		spends:   map[string]cardSpending{},
		requests: map[string]Request{},
		byCard:   map[string]map[string]bool{},
		agents:   map[string]Agent{},
		claims:   map[string]claim{},
		past:     map[string][]pastRun{},
		opinions: map[string]opinion{},
		retros:   map[string]Retro{},
		wakes:    map[string]heldWake{},
		sent:     map[string]map[string]delivery{},
		stood:    map[string]stood{},
	}
}

func (s *store) load(ctx context.Context, ws string) (*workspaceState, error) {
	st := emptyState()
	boardKeys, err := s.h.StorageList(ctx, boardKey(ws, ""))
	if err != nil {
		return nil, fmt.Errorf("list boards: %w", err)
	}
	for _, key := range boardKeys {
		var b Board
		if ok, err := s.h.StorageGet(ctx, key, &b); err != nil || !ok {
			return nil, fmt.Errorf("read %s: %w", key, err)
		}
		st.boards[b.ID] = b
	}
	cardKeys, err := s.h.StorageList(ctx, cardKey(ws, ""))
	if err != nil {
		return nil, fmt.Errorf("list cards: %w", err)
	}
	for _, key := range cardKeys {
		var c storedCard
		if ok, err := s.h.StorageGet(ctx, key, &c); err != nil || !ok {
			return nil, fmt.Errorf("read %s: %w", key, err)
		}
		c.council, c.ballot, c.acts = c.Council, c.Ballot, c.Acts
		if c.State == stateCapReached && c.CapID == "" {
			c.CapID = capBefore
		}
		st.cards[c.ID] = c.Card
		if len(c.Log) > 0 {
			st.logs[c.ID] = c.Log
		}
		st.seq = max(st.seq, c.Number)
	}
	if err := s.fixBases(ctx, ws, st); err != nil {
		return nil, err
	}
	reqKeys, err := s.h.StorageList(ctx, reqKey(ws, ""))
	if err != nil {
		return nil, fmt.Errorf("list requests: %w", err)
	}
	for _, key := range reqKeys {
		var r Request
		if ok, err := s.h.StorageGet(ctx, key, &r); err != nil || !ok {
			return nil, fmt.Errorf("read %s: %w", key, err)
		}
		st.keepRequest(r)
	}
	if err := s.loadTeam(ctx, ws, st); err != nil {
		return nil, err
	}
	if err := loadEach(ctx, s.h, wakePrefix(ws), func(w heldWake) { st.wakes[w.ID] = w }); err != nil {
		return nil, fmt.Errorf("held wakes: %w", err)
	}
	if err := loadEach(ctx, s.h, deliveryPrefix(ws, ""), st.keepDelivery); err != nil {
		return nil, fmt.Errorf("deliveries: %w", err)
	}
	if err := s.loadOpinions(ctx, ws, st); err != nil {
		return nil, fmt.Errorf("opinions: %w", err)
	}
	if err := s.loadStood(ctx, ws, st); err != nil {
		return nil, err
	}
	if err := s.endShares(ctx, ws, st); err != nil {
		return nil, fmt.Errorf("boards that were shared: %w", err)
	}
	if err := s.loadSpend(ctx, ws, st); err != nil {
		return nil, err
	}
	if s.loadMore != nil {
		if err := s.loadMore(ctx, ws); err != nil {
			return nil, err
		}
	}
	var seq int
	if _, err := s.h.StorageGet(ctx, seqKey(ws), &seq); err != nil {
		return nil, fmt.Errorf("read seq: %w", err)
	}
	st.seq = max(st.seq, seq)
	return st, nil
}

func (s *store) fixBases(ctx context.Context, ws string, st *workspaceState) error {
	for id, c := range st.cards {
		b, ok := st.board(c.Board)
		if c.Branch == "" || c.BaseFixed || !ok {
			continue
		}
		takeBranch(&c, b, c.Branch)
		if err := s.h.StorageSet(ctx, cardKey(ws, id), storedCard{Card: c, Log: st.logs[id]}); err != nil {
			return fmt.Errorf("fix the branch that card #%s lands in: %w", cardNo(c), err)
		}
		st.cards[id] = c
	}
	return nil
}

func (s *store) lock(ws string) func() {
	mu, _ := s.locks.LoadOrStore(ws, &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

func (s *store) autoCount(ctx context.Context, ws, board, day string) (int, error) {
	var n int
	_, err := s.h.StorageGet(ctx, autoKey(ws, board, day), &n)
	if err == nil {
		s.auto.Store(autoKey(ws, board, day), n)
	}
	return n, err
}

func (s *store) setAutoCount(ctx context.Context, ws, board, day string, n int) error {
	if err := s.h.StorageSet(ctx, autoKey(ws, board, day), n); err != nil {
		return err
	}
	s.auto.Store(autoKey(ws, board, day), n)
	s.touched(ws, "", board)
	return nil
}

func (s *store) autoSeen(ws, board, day string) (int, bool) {
	v, ok := s.auto.Load(autoKey(ws, board, day))
	if !ok {
		return 0, false
	}
	return v.(int), true
}

func (s *store) pruneAuto(ctx context.Context, ws, board, day string) {
	keys, err := s.h.StorageList(ctx, autoKey(ws, board, ""))
	if err != nil {
		return
	}
	for _, key := range keys {
		if !strings.HasSuffix(key, "/"+day) {
			_ = s.h.StorageDelete(ctx, key)
		}
	}
}

func boardKey(ws, id string) string {
	return "board/" + ws + "/" + id
}

func cardKey(ws, id string) string {
	return "card/" + ws + "/" + id
}

func reqKey(ws, id string) string {
	return "req/" + ws + "/" + id
}

func seqKey(ws string) string {
	return "seq/" + ws
}

func tlKey(ws, card string, p piece) string {
	key := tlPrefix(ws, card) + chunkName(p.chunk)
	if p.part > 0 {
		key += fmt.Sprintf("-%02d", p.part)
	}
	return key
}

func tlPrefix(ws, card string) string {
	return "tl/" + ws + "/" + card + "/"
}

func tlbKey(ws, board string, chunk int) string {
	return tlbPrefix(ws, board) + chunkName(chunk)
}

func tlbPrefix(ws, board string) string {
	return "tlb/" + ws + "/" + board + "/"
}

func autoKey(ws, board, day string) string {
	return "auto/" + ws + "/" + board + "/" + day
}

func chunkName(chunk int) string {
	return fmt.Sprintf("%06d", chunk)
}

func sortBoards(boards []Board) {
	slices.SortFunc(boards, func(a, b Board) int {
		return cmp.Or(strings.Compare(a.Title, b.Title), strings.Compare(a.ID, b.ID))
	})
}

func sortCards(cards []Card) {
	slices.SortFunc(cards, func(a, b Card) int { return cmp.Or(a.Number-b.Number, a.part()-b.part()) })
}

func boardRef(ws, board string) string { return ws + "/" + board }

// cardsAll gives the ordinary cards and the epics, for what names, links or searches a card. Parts are never in it: partsOf gives those of one card.
func (s *store) cardsAll(ws, board string) []Card {
	return s.cardsWhere(ws, func(c Card) bool { return c.Part == nil && (board == "" || c.Board == board) })
}

// withPartsOf puts the parts of a cut card after it. The time and the spend of a closed card are in its parts.
func (s *store) withPartsOf(ws string, cards []Card) []Card {
	out := make([]Card, 0, len(cards))
	for _, c := range cards {
		out = append(out, c)
		if c.Split != nil {
			out = append(out, s.partsOf(ws, c.ID)...)
		}
	}
	return out
}

func (s *store) partsOf(ws, parent string) []Card {
	return s.cardsWhere(ws, func(c Card) bool { return c.Part != nil && c.Part.Parent == parent })
}

func (s *store) cardsWhere(ws string, keep func(Card) bool) []Card {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]Card, 0, len(st.cards))
	for _, c := range st.cards {
		if keep(c) {
			out = append(out, c.clone())
		}
	}
	sortCards(out)
	return out
}

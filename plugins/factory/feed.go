package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/pluginsdk"
)

const (
	batchBytes   = 2 << 20
	batchRecords = 500
	blobsAsked   = 500
	cardPrefix   = "card/"
)

var (
	errFeedEnds   = errors.New("the board is not on a server any more")
	errFileMoved  = errors.New("a document changed while it was sent")
	errStaleBoard = errors.New("the team server has another state of this board")
)

type feedPace struct {
	delay   time.Duration
	ping    time.Duration
	docs    time.Duration
	first   time.Duration
	most    time.Duration
	records int
}

var defaultPace = feedPace{delay: 200 * time.Millisecond, ping: 20 * time.Second, docs: time.Minute, first: time.Second, most: time.Minute, records: batchRecords}

type feeds struct {
	pace feedPace
	home string

	mu  sync.Mutex
	all map[string]*boardFeed
}

type boardFeed struct {
	a     *app
	ws    string
	board string
	wake  chan struct{}

	mu     sync.Mutex
	cards  map[string]bool
	rules  bool
	whole  bool
	status feedStatus

	people  bool
	linked  bool
	heeds   *boardClient
	unheed  context.CancelFunc
	known   map[string]string
	follows boardwire.Revision
}

type feedStatus struct {
	Error    string
	Code     string
	NoAnswer bool
	Since    time.Time
	Cards    int
	AllCards int
}

func newFeeds() *feeds {
	home, _ := os.UserHomeDir()
	return &feeds{pace: defaultPace, home: home, all: map[string]*boardFeed{}}
}

func (a *app) startFeed(ws, board string) {
	pl := a.pl
	if pl == nil || pl.bg.Err() != nil {
		return
	}
	a.feeds.mu.Lock()
	defer a.feeds.mu.Unlock()
	key := boardRef(ws, board)
	if f := a.feeds.all[key]; f != nil {
		f.poke()
		return
	}
	f := &boardFeed{a: a, ws: ws, board: board, wake: make(chan struct{}, 1), cards: map[string]bool{}}
	a.feeds.all[key] = f
	pl.wg.Add(1)
	go func() {
		defer pl.wg.Done()
		f.run(pl.bg)
	}()
}

func (a *app) pokeFeed(ws, board string) {
	if f := a.feedOf(ws, board); f != nil {
		f.poke()
	}
}

func (a *app) feedOf(ws, board string) *boardFeed {
	a.feeds.mu.Lock()
	defer a.feeds.mu.Unlock()
	return a.feeds.all[boardRef(ws, board)]
}

func (a *app) feedStatus(ws, board string) feedStatus {
	f := a.feedOf(ws, board)
	if f == nil {
		return feedStatus{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (a *app) touchFeeds(ws, card, board string) {
	a.feeds.mu.Lock()
	defer a.feeds.mu.Unlock()
	for _, f := range a.feeds.all {
		if f.ws != ws || board != "" && f.board != board {
			continue
		}
		f.mu.Lock()
		if card != "" {
			f.cards[card] = true
		}
		f.rules = f.rules || card == "" && board != ""
		f.mu.Unlock()
		f.poke()
	}
}

func (f *boardFeed) poke() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

func (f *boardFeed) run(ctx context.Context) {
	defer f.deaf()
	pace := f.a.feeds.pace
	ping, docs := time.NewTicker(pace.ping), time.NewTicker(pace.docs)
	defer ping.Stop()
	defer docs.Stop()
	again := time.NewTimer(0)
	defer again.Stop()
	wait := time.Duration(0)
	for {
		beat := false
		select {
		case <-ctx.Done():
			return
		case <-again.C:
		case <-f.wake:
			if wait > 0 && !f.leaves() {
				continue
			}
			if !pluginsdk.Sleep(ctx, pace.delay) {
				return
			}
		case <-ping.C:
			if wait > 0 {
				continue
			}
			beat = true
		case <-docs.C:
			if !f.openGates() || wait > 0 {
				continue
			}
		}
		err := f.step(ctx, beat)
		if errors.Is(err, errFeedEnds) && f.ends() {
			return
		}
		if ctx.Err() != nil {
			return
		}
		f.note(err)
		if err == nil || errors.Is(err, errFeedEnds) {
			wait = 0
			continue
		}
		wait = min(max(wait*2, pace.first), pace.most)
		again.Reset(wait)
	}
}

func (f *boardFeed) leaves() bool {
	sh, ok := f.a.store.share(f.ws, f.board)
	return !ok || sh.Phase == phaseReturning
}

func (f *boardFeed) ends() bool {
	all, key := f.a.feeds, boardRef(f.ws, f.board)
	all.mu.Lock()
	delete(all.all, key)
	all.mu.Unlock()
	if _, ok := f.a.store.share(f.ws, f.board); !ok {
		return true
	}
	all.mu.Lock()
	defer all.mu.Unlock()
	if all.all[key] != nil {
		return true
	}
	all.all[key] = f
	f.linked = false
	f.poke()
	return false
}

func (f *boardFeed) note(err error) {
	f.mu.Lock()
	was := f.status
	if err == nil || errors.Is(err, errFeedEnds) {
		f.status.Error, f.status.Code, f.status.NoAnswer, f.status.Since = "", "", false, time.Time{}
	} else {
		f.status.Error, f.status.Code = err.Error(), ""
		f.status.NoAnswer = errors.Is(err, errNoServer) || errors.Is(err, context.DeadlineExceeded)
		if refusal, ok := errors.AsType[*boardwire.Error](err); ok {
			f.status.Code = refusal.Code
		}
		if f.status.Since.IsZero() {
			f.status.Since = f.a.now()
		}
	}
	changed := was != f.status
	f.mu.Unlock()
	if !changed {
		return
	}
	if err != nil && was.Error != err.Error() {
		fmt.Fprintf(os.Stderr, "factory: send board %s: %v\n", f.board, err)
	}
	f.a.touch(f.ws, "", f.board)
}

func (f *boardFeed) heldCards() {
	f.mu.Lock()
	rules := f.rules
	f.rules = false
	f.mu.Unlock()
	b, ok := f.a.store.board(f.ws, f.board)
	if !rules || !ok {
		return
	}
	for _, c := range f.a.store.cards(f.ws, f.board) {
		if !onFinal(b, c) || closed(c.State) || !f.a.hasOpenRequest(f.ws, c.ID) {
			continue
		}
		f.mu.Lock()
		f.cards[c.ID] = true
		f.mu.Unlock()
	}
}

func (f *boardFeed) openGates() bool {
	any := false
	for _, c := range f.a.store.cards(f.ws, f.board) {
		r, ok := f.a.openGateOf(f.ws, c)
		if !ok || !isUserAddress(r.To) {
			continue
		}
		f.mu.Lock()
		f.cards[c.ID] = true
		f.mu.Unlock()
		any = true
	}
	return any
}

func (f *boardFeed) step(ctx context.Context, beat bool) error {
	sh, ok := f.a.store.share(f.ws, f.board)
	if !ok {
		return errFeedEnds
	}
	if err := f.a.still(ctx, f.ws, f.board); err != nil {
		f.linked = false
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	client, err := f.a.teams.client(ctx, sh.Server, f.board)
	if err != nil {
		return err
	}
	if err := f.exchange(ctx, client, sh, beat); err != nil {
		f.linked = false
		return f.a.engineRefused(ctx, f.ws, f.board, err)
	}
	return nil
}

func (f *boardFeed) exchange(ctx context.Context, client *boardClient, sh boardShare, beat bool) error {
	if sh.Phase == phaseReturning {
		return f.retire(ctx, client, sh)
	}
	if sh.Engine == 0 {
		if sh.Replace {
			return f.replace(ctx, client, sh)
		}
		return f.create(ctx, client)
	}
	if !f.linked {
		if err := f.connect(ctx, client, sh); err != nil || !f.linked {
			return err
		}
	} else if beat {
		if err := client.call(ctx, boardwire.MethodPing, f.board, boardwire.EngineArgs{Engine: sh.Engine}, nil); err != nil {
			return err
		}
		f.a.engines.heard(f.ws, f.board)
	}
	if err := f.settlePeople(ctx, client, sh); err != nil {
		return err
	}
	if err := f.send(ctx, client, sh); err != nil {
		return err
	}
	return f.open(ctx, client)
}

func (f *boardFeed) settlePeople(ctx context.Context, client *boardClient, sh boardShare) error {
	f.mu.Lock()
	read := f.people
	f.people = false
	f.mu.Unlock()
	for _, p := range sh.People {
		if !p.Unsent {
			continue
		}
		if err := f.a.settlePerson(ctx, client, f.ws, f.board, p); err != nil && !errors.Is(err, errJoinClosed) {
			f.askPeople(read)
			return err
		}
		f.a.touch(f.ws, "", "")
	}
	if !read {
		return nil
	}
	there, err := f.a.readPeople(ctx, client, f.ws, f.board, sh.Engine)
	if err == nil {
		err = f.a.followServer(ctx, f.ws, f.board, there, false)
	}
	if err != nil {
		f.askPeople(true)
	}
	return err
}

func (f *boardFeed) askPeople(read bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.people = f.people || read
}

func (f *boardFeed) heed(ctx context.Context, client *boardClient) {
	if f.heeds == client {
		return
	}
	f.deaf()
	ctx, f.unheed = context.WithCancel(ctx)
	f.heeds = client
	news := func() {
		f.askPeople(true)
		f.poke()
	}
	f.a.pl.wg.Add(1)
	go func() {
		defer f.a.pl.wg.Done()
		seen := int64(0)
		client.follow(ctx, news, func() {}, func(ev boardwire.Event) {
			if ev.Board == f.board && ev.People != seen {
				seen = ev.People
				news()
			}
		})
	}()
}

func (f *boardFeed) deaf() {
	if f.unheed != nil {
		f.unheed()
	}
	f.heeds, f.unheed = nil, nil
}

func (f *boardFeed) create(ctx context.Context, client *boardClient) error {
	var made boardwire.CreateReply
	if err := client.call(ctx, boardwire.MethodBoardCreate, f.board, struct{}{}, &made); err != nil {
		return err
	}
	if _, err := f.a.store.mutateShare(ctx, f.ws, f.board, func(sh *boardShare) error {
		sh.Engine, sh.Rev, sh.Sending = made.Engine, boardwire.Revision{}, nil
		return nil
	}); err != nil {
		return err
	}
	f.poke()
	return nil
}

func (f *boardFeed) replace(ctx context.Context, client *boardClient, sh boardShare) error {
	var took boardwire.EngineTakeReply
	if err := client.call(ctx, boardwire.MethodEngineTake, f.board, struct{}{}, &took); err != nil {
		return err
	}
	if err := f.a.teams.keepBoardToken(ctx, sh.Server, f.board, took.Token); err != nil {
		return err
	}
	client, err := f.a.teams.client(ctx, sh.Server, f.board)
	if err != nil {
		return err
	}
	if err := client.call(ctx, boardwire.MethodBoardRetire, f.board, boardwire.EngineArgs{Engine: took.Engine}, nil); err != nil {
		return err
	}
	if _, err := f.a.store.mutateShare(ctx, f.ws, f.board, func(sh *boardShare) error {
		sh.Replace = false
		return nil
	}); err != nil {
		return err
	}
	return f.create(ctx, client)
}

func (f *boardFeed) retire(ctx context.Context, client *boardClient, sh boardShare) error {
	if sh.Engine != 0 {
		if err := client.call(ctx, boardwire.MethodBoardRetire, f.board, boardwire.EngineArgs{Engine: sh.Engine}, nil); err != nil {
			return err
		}
	}
	if err := f.a.endShare(ctx, f.ws, f.board); err != nil {
		return err
	}
	return errFeedEnds
}

func (f *boardFeed) open(ctx context.Context, client *boardClient) error {
	sh, ok := f.a.store.share(f.ws, f.board)
	if !ok || sh.Phase != phaseUploading {
		return nil
	}
	if err := client.call(ctx, boardwire.MethodBoardOpen, f.board, boardwire.EngineArgs{Engine: sh.Engine}, nil); err != nil {
		return err
	}
	_, err := f.a.store.mutateShare(ctx, f.ws, f.board, func(sh *boardShare) error {
		if sh.Phase == phaseUploading {
			sh.Phase = phaseLive
		}
		return nil
	})
	f.a.touch(f.ws, "", f.board)
	return err
}

func (f *boardFeed) connect(ctx context.Context, client *boardClient, sh boardShare) error {
	engine := boardwire.EngineArgs{Engine: sh.Engine}
	var hello boardwire.ConnectReply
	if err := client.call(ctx, boardwire.MethodConnect, f.board, engine, &hello); err != nil {
		return err
	}
	f.a.engines.heard(f.ws, f.board)
	if hello.State == boardwire.BoardRetired {
		return f.create(ctx, client)
	}
	if sh.behind(hello.Revision) {
		return &boardwire.Error{Code: boardwire.CodeStaleStorage, Message: errStaleBoard.Error(), Revision: &hello.Revision}
	}
	if sh.Adopt {
		if err := f.adopt(ctx, client, sh, hello.Restored); err != nil {
			return err
		}
		sh, _ = f.a.store.share(f.ws, f.board)
	}
	again := hello.State == boardwire.BoardHidden && sh.Phase == phaseLive
	if hello.Restored || again {
		if err := f.syncPeople(ctx, client, sh); err != nil {
			return err
		}
	}
	if slices.Contains(sh.Sending, hello.Revision) {
		if _, err := f.a.store.mutateShare(ctx, f.ws, f.board, func(sh *boardShare) error {
			sh.Rev, sh.Sending = hello.Revision, nil
			return nil
		}); err != nil {
			return err
		}
	}
	var there boardwire.ManifestReply
	if err := client.call(ctx, boardwire.MethodManifest, f.board, engine, &there); err != nil {
		return err
	}
	if there.Records == nil {
		there.Records = map[string]string{}
	}
	f.known, f.follows = there.Records, there.Revision
	f.mu.Lock()
	f.whole, f.people = true, true
	f.mu.Unlock()
	f.linked = true
	f.heed(f.a.pl.bg, client)
	if again {
		if err := f.send(ctx, client, sh); err != nil {
			return err
		}
		return client.call(ctx, boardwire.MethodBoardOpen, f.board, engine, nil)
	}
	return nil
}

func (f *boardFeed) adopt(ctx context.Context, client *boardClient, sh boardShare, restored bool) error {
	there, err := f.a.readPeople(ctx, client, f.ws, f.board, sh.Engine)
	if err != nil {
		return err
	}
	return f.a.followServer(ctx, f.ws, f.board, there, restored)
}

func (f *boardFeed) syncPeople(ctx context.Context, client *boardClient, sh boardShare) error {
	args := boardwire.PeopleSyncArgs{Engine: sh.Engine}
	for _, p := range sh.People {
		args.People = append(args.People, boardwire.Member{Person: p.ID, Name: p.Name, Colour: p.Colour, Level: p.Level, State: p.State, Key: p.Key})
	}
	var done boardwire.PeopleSyncReply
	if err := client.call(ctx, boardwire.MethodPeopleSync, f.board, args, &done); err != nil {
		return err
	}
	_, err := f.a.store.mutateShare(ctx, f.ws, f.board, func(now *boardShare) error {
		changed := false
		for _, p := range sh.People {
			q, ok := now.person(p.ID)
			lost := slices.Contains(done.Unknown, p.ID) && p.State == boardwire.MemberIn && p.Level != boardwire.LevelOwner
			if !ok || q.State != p.State || q.Join != p.Join || !q.Unsent && !lost {
				continue
			}
			q.Unsent, q.Join = false, ""
			if lost {
				q.State, q.Removed = boardwire.MemberRemoved, f.a.now()
			}
			now.putPerson(q)
			changed = true
		}
		if !changed {
			return errNoChange
		}
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

func (f *boardFeed) send(ctx context.Context, client *boardClient, sh boardShare) error {
	f.heldCards()
	f.mu.Lock()
	cards, whole := slices.Sorted(maps.Keys(f.cards)), f.whole
	f.cards, f.whole = map[string]bool{}, false
	f.mu.Unlock()
	if err := f.sendCards(ctx, client, sh, cards, whole); err != nil {
		f.mu.Lock()
		f.whole = f.whole || whole
		for _, card := range cards {
			f.cards[card] = true
		}
		f.mu.Unlock()
		return err
	}
	return nil
}

func (f *boardFeed) sendCards(ctx context.Context, client *boardClient, sh boardShare, cards []string, whole bool) error {
	out, err := f.outgoing(ctx, sh)
	if err != nil {
		return err
	}
	whole = whole || slices.ContainsFunc(cards, f.lost)
	var all sendable
	if whole {
		all, err = f.a.boardRecords(ctx, out)
	} else {
		all, err = f.a.changedRecords(ctx, out, cards)
	}
	if err != nil {
		return err
	}
	put, drop := f.difference(all.records, cards, whole)
	f.count()
	for _, batch := range batches(put, drop, f.a.feeds.pace.records) {
		if err := f.putFiles(ctx, client, out.who, batch.Put, all.files); err != nil {
			return err
		}
		if err := f.publish(ctx, client, batch); err != nil {
			return err
		}
		f.count()
	}
	return nil
}

func (f *boardFeed) lost(card string) bool {
	if _, there := f.known[boardwire.KindCard+"/"+card]; !there {
		return false
	}
	c, ok := f.a.store.card(f.ws, card)
	return !ok || c.Board != f.board
}

func (f *boardFeed) outgoing(ctx context.Context, sh boardShare) (outgoing, error) {
	b, ok := f.a.store.board(f.ws, f.board)
	if !ok {
		return outgoing{}, errBoardNotFound
	}
	folders := slices.Clone(sh.Folders)
	if f.a.docDirs != nil {
		folders = append(folders, f.a.docDirs(ctx, f.ws)...)
	}
	branches := []string{b.Base}
	for _, c := range f.a.store.cardsOn(f.ws, f.board) {
		branches = append(branches, c.Branch, c.Base)
	}
	who := newScrubber(f.a.feeds.home, b.Repo, folders).withBranches(branches)
	who.stored = f.a.storedSecrets(ctx)
	return outgoing{ws: f.ws, board: f.board, who: who, share: sh}, nil
}

func (f *boardFeed) difference(records []boardwire.Record, cards []string, whole bool) (put []boardwire.Record, drop []string) {
	have := make(map[string]bool, len(records))
	for _, r := range records {
		have[r.Key] = true
		if f.known[r.Key] != r.Hash {
			put = append(put, r)
		}
	}
	for key := range f.known {
		if !have[key] && (whole || ofTheseCards(key, cards)) {
			drop = append(drop, key)
		}
	}
	slices.Sort(drop)
	return put, drop
}

func ofTheseCards(key string, cards []string) bool {
	kind, rest, _ := strings.Cut(key, "/")
	switch kind {
	case boardwire.KindAgent, boardwire.KindPerson:
		return true
	case boardwire.KindDocs, boardwire.KindEntry, boardwire.KindDossier:
		card, _, _ := strings.Cut(rest, "/")
		return slices.Contains(cards, card)
	}
	return false
}

func batches(put []boardwire.Record, drop []string, most int) []boardwire.PublishArgs {
	var out []boardwire.PublishArgs
	var cur boardwire.PublishArgs
	size := 0
	flush := func() {
		if len(cur.Put)+len(cur.Delete) > 0 {
			out = append(out, cur)
		}
		cur, size = boardwire.PublishArgs{}, 0
	}
	for _, group := range byCard(put) {
		bytes := 0
		for _, r := range group {
			bytes += len(r.Body)
		}
		if size+bytes > batchBytes || len(cur.Put)+len(group) > most {
			flush()
		}
		for _, r := range group {
			if len(cur.Put) == most || size > 0 && size+len(r.Body) > batchBytes {
				flush()
			}
			cur.Put = append(cur.Put, r)
			size += len(r.Body)
		}
	}
	cur.Delete = drop
	flush()
	return out
}

func byCard(records []boardwire.Record) [][]boardwire.Record {
	var out [][]boardwire.Record
	at := map[string]int{}
	for _, r := range records {
		i, ok := at[r.Card]
		if !ok {
			i = len(out)
			at[r.Card] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], r)
	}
	return out
}

func (f *boardFeed) putFiles(ctx context.Context, client *boardClient, who scrubber, put []boardwire.Record, files map[string]sharedFile) error {
	need := map[string]bool{}
	for _, r := range put {
		for _, sum := range r.Blobs {
			need[sum] = true
		}
	}
	sh, _ := f.a.store.share(f.ws, f.board)
	for sums := range slices.Chunk(slices.Sorted(maps.Keys(need)), blobsAsked) {
		var there boardwire.BlobsHaveReply
		if err := client.call(ctx, boardwire.MethodBlobsHave, f.board, boardwire.BlobsHaveArgs{Engine: sh.Engine, Hashes: sums}, &there); err != nil {
			return err
		}
		for _, sum := range there.Missing {
			raw, err := files[sum].bytes(who)
			if err != nil {
				if errors.Is(err, errNoMask) {
					return err
				}
				return fmt.Errorf("%w: %w", errFileMoved, err)
			}
			if got := sha256.Sum256(raw); hex.EncodeToString(got[:]) != sum {
				return errFileMoved
			}
			if err := client.putBlob(ctx, f.board, sum, raw); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f *boardFeed) publish(ctx context.Context, client *boardClient, batch boardwire.PublishArgs) error {
	sh, err := f.a.store.mutateShare(ctx, f.ws, f.board, func(sh *boardShare) error {
		batch.Batch = sh.next(f.follows)
		sh.Sending = append(sh.Sending[max(0, len(sh.Sending)+1-mostUnsure):], batch.Batch)
		return nil
	})
	if err != nil {
		return err
	}
	batch.Engine, batch.Follows = sh.Engine, f.follows
	var done boardwire.PublishReply
	if err := client.call(ctx, boardwire.MethodPublish, f.board, batch, &done); err != nil {
		return err
	}
	if _, err := f.a.store.mutateShare(ctx, f.ws, f.board, func(sh *boardShare) error {
		sh.Rev, sh.Sending, sh.SentAt = batch.Batch, nil, f.a.now()
		return nil
	}); err != nil {
		return err
	}
	f.follows = batch.Batch
	for _, r := range batch.Put {
		f.known[r.Key] = r.Hash
	}
	for _, key := range batch.Delete {
		delete(f.known, key)
	}
	f.a.engines.heard(f.ws, f.board)
	return nil
}

func (f *boardFeed) count() {
	sent := 0
	for key := range f.known {
		if strings.HasPrefix(key, cardPrefix) {
			sent++
		}
	}
	all := len(f.a.store.cards(f.ws, f.board))
	f.mu.Lock()
	changed := f.status.Cards != sent || f.status.AllCards != all
	f.status.Cards, f.status.AllCards = sent, all
	f.mu.Unlock()
	if changed {
		f.a.touch(f.ws, "", f.board)
	}
}

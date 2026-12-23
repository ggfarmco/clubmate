package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	linkPrefix  = "link/"
	sharedDir   = "shared"
	recordsFile = "records.json"

	linkRefused = "refused"
	linkRetired = "retired"

	askOften  = 15 * time.Minute
	ownerAway = 45 * time.Second
)

var (
	errHostInvite   = errors.New("invalid_params: this is the link of a team server, not an invitation to a board: connect the server when you move a board to it")
	errBoardHere    = errors.New("this board is on this Mac already")
	errOtherServer  = errors.New("this Mac reads this board from another team server already")
	errNoLink       = errors.New("this Mac does not read this board")
	errBadBoard     = errors.New("the team server gave a board that this Clubmate cannot read")
	errNoWorkspace  = errors.New("invalid_params: into is not a workspace of this Mac")
	errNotReachable = errors.New("the board is closed for a while")
)

type link struct {
	Server    string    `json:"server"`
	Board     string    `json:"board"`
	Workspace string    `json:"workspace"`
	Person    string    `json:"person"`
	Device    string    `json:"device"`
	Join      string    `json:"join,omitempty"`
	Level     string    `json:"level,omitempty"`
	State     string    `json:"state"`
	Since     time.Time `json:"since"`
	Title     string    `json:"title,omitempty"`
	Owner     string    `json:"owner,omitempty"`
	SeenAt    time.Time `json:"seenAt,omitzero"`
	LastSeen  time.Time `json:"lastSeen,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
}

type linkStatus struct {
	link
	Offline bool
	Away    bool
	Trouble string
	err     error
}

type viewPace struct {
	poll  time.Duration
	ask   time.Duration
	gap   time.Duration
	save  time.Duration
	large time.Duration
	fetch time.Duration
}

var defaultViewPace = viewPace{poll: time.Minute, ask: 10 * time.Second, gap: 200 * time.Millisecond, save: 10 * time.Second, large: time.Hour, fetch: 8 * time.Second}

type links struct {
	h    storage
	dir  string
	pace viewPace

	loading sync.Mutex
	loaded  bool

	mu  sync.Mutex
	all map[string]*watched
}

type watched struct {
	wake   chan struct{}
	cancel context.CancelFunc
	done   chan struct{}

	mu      sync.Mutex
	link    link
	view    *app
	offline bool
	away    bool
	trouble error

	seq     int64
	records map[string]boardwire.Record
	bodies  map[string]decoded
	savedAt time.Time
	unsaved bool
	restOf  time.Time
	linkAt  time.Time

	saving  sync.Mutex
	drawing sync.Mutex
}

type decoded struct {
	hash string
	body boardwire.Body
}

type keptRecords struct {
	Seq     int64              `json:"seq"`
	Records []boardwire.Record `json:"records"`
}

func newLinks(h storage) *links {
	return &links{h: h, dir: filepath.Join(pluginsdk.StateDir(), sharedDir), pace: defaultViewPace, all: map[string]*watched{}}
}

func linkKey(server, board string) string {
	return linkPrefix + serverHash(server) + "/" + board
}

func (l link) ended() bool {
	return l.State == boardwire.MemberRemoved || l.State == linkRefused || l.State == linkRetired
}

func (l *links) folder(lk link) string {
	return filepath.Join(l.dir, serverHash(lk.Server), lk.Board)
}

func (l *links) of(board string) *watched {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.all[board]
}

func (l *links) in(ws string) []*watched {
	l.mu.Lock()
	all := slices.Collect(maps.Values(l.all))
	l.mu.Unlock()
	all = slices.DeleteFunc(all, func(w *watched) bool { return w.status().Workspace != ws })
	slices.SortFunc(all, func(x, y *watched) int {
		a, b := x.status(), y.status()
		return cmp.Or(a.Since.Compare(b.Since), strings.Compare(a.Board, b.Board))
	})
	return all
}

func (w *watched) status() linkStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := linkStatus{link: w.link, Offline: w.offline, Away: w.away, err: w.trouble}
	if w.trouble != nil {
		out.Trouble = titleCase(w.trouble.Error())
	}
	return out
}

func (w *watched) viewer() *app {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.view
}

func (w *watched) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (l *links) ensure(ctx context.Context) error {
	l.loading.Lock()
	defer l.loading.Unlock()
	if l.loaded {
		return nil
	}
	var all []link
	if err := loadEach(ctx, l.h, linkPrefix, func(lk link) { all = append(all, lk) }); err != nil {
		return fmt.Errorf("shared boards: %w", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, lk := range all {
		if l.all[lk.Board] == nil {
			l.all[lk.Board] = &watched{link: lk, wake: make(chan struct{}, 1)}
		}
	}
	l.loaded = true
	return nil
}

func (a *app) startLinks() {
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		ctx := a.pl.bg
		for a.links.ensure(ctx) != nil {
			if !pluginsdk.Sleep(ctx, a.links.pace.poll) {
				return
			}
		}
		a.rehomeLinks(ctx)
		a.links.mu.Lock()
		all := slices.Collect(maps.Values(a.links.all))
		a.links.mu.Unlock()
		for _, w := range all {
			a.runLink(w)
		}
	}()
}

func (a *app) runLink(w *watched) {
	if a.pl == nil || a.pl.bg.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(a.pl.bg)
	done := make(chan struct{})
	w.mu.Lock()
	if w.done != nil {
		w.mu.Unlock()
		cancel()
		w.poke()
		return
	}
	w.cancel, w.done = cancel, done
	w.mu.Unlock()
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		defer close(done)
		a.watch(ctx, w)
	}()
}

func (w *watched) stop() {
	w.mu.Lock()
	cancel, done := w.cancel, w.done
	w.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
	w.mu.Lock()
	w.cancel, w.done = nil, nil
	w.mu.Unlock()
}

func (a *app) watch(ctx context.Context, w *watched) {
	a.restore(w)
	var listen sync.WaitGroup
	defer listen.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	listening := false
	for ctx.Err() == nil && !w.status().ended() {
		a.syncLink(ctx, w)
		lk := w.status()
		if lk.State == boardwire.MemberIn && !listening {
			listening = true
			listen.Go(func() { a.listen(ctx, w) })
		}
		if !pluginsdk.Sleep(ctx, a.links.pace.gap) {
			break
		}
		wait := a.links.pace.poll
		if lk.State == boardwire.MemberWaiting && a.now().Sub(lk.Since) < askOften {
			wait = a.links.pace.ask
		}
		tick := time.NewTimer(wait)
		select {
		case <-ctx.Done():
		case <-w.wake:
		case <-tick.C:
		}
		tick.Stop()
	}
	a.keep(w, true)
}

func (a *app) listen(ctx context.Context, w *watched) {
	lk := w.status()
	for ctx.Err() == nil {
		if client, err := a.teams.client(ctx, lk.Server, ""); err == nil {
			client.follow(ctx, w.poke, w.poke, func(ev boardwire.Event) {
				if ev.Board == lk.Board {
					w.poke()
				}
			})
		}
		if !pluginsdk.Sleep(ctx, a.links.pace.poll) {
			return
		}
	}
}

func (a *app) syncLink(ctx context.Context, w *watched) {
	lk := w.status()
	client, err := a.teams.client(ctx, lk.Server, "")
	if err == nil && lk.State == boardwire.MemberWaiting {
		if err = a.askMembership(ctx, client, w); err == nil && w.status().State != boardwire.MemberIn {
			a.noteLink(w, nil)
			return
		}
	}
	if err == nil {
		err = a.takeChanges(ctx, client, w)
	}
	if errors.Is(err, &boardwire.Error{Code: boardwire.CodeNoAccess}) {
		if err = a.askMembership(ctx, client, w); err == nil && !w.status().ended() {
			err = errNotReachable
		}
	}
	if ctx.Err() == nil {
		a.noteLink(w, err)
	}
}

func (a *app) noteLink(w *watched, err error) {
	w.mu.Lock()
	ws, was, trouble := w.link.Workspace, w.offline, w.trouble
	switch {
	case w.link.ended():
		w.offline = false
	case errors.Is(err, errBoardTooLarge), errors.Is(err, errBoardBroken), errors.Is(err, errBoardNewer), errors.Is(err, errOldClient), errors.Is(err, errOldServer):
		w.offline, w.trouble = false, err
	case err != nil:
		w.offline = true
	default:
		w.offline, w.trouble = false, nil
	}
	changed := was != w.offline || !errors.Is(w.trouble, trouble)
	w.mu.Unlock()
	if changed {
		a.touch(ws, "", "")
	}
}

func (a *app) askMembership(ctx context.Context, client *boardClient, w *watched) error {
	lk := w.status()
	var me boardwire.MeReply
	if err := client.call(ctx, boardwire.MethodMe, "", struct{}{}, &me); err != nil {
		return err
	}
	i := slices.IndexFunc(me.Boards, func(m boardwire.Membership) bool { return m.Board == lk.Board })
	switch {
	case i >= 0 && me.Boards[i].State == boardwire.MemberIn:
		if lk.State == boardwire.MemberIn {
			return nil
		}
		return a.setLink(ctx, w, func(l *link) { l.State, l.Level, l.Join = boardwire.MemberIn, me.Boards[i].Level, "" })
	case i >= 0 && me.Boards[i].State == boardwire.MemberWaiting:
		return nil
	case lk.State == boardwire.MemberWaiting:
		return a.endLink(ctx, w, linkRefused, a.now())
	}
	return a.endLink(ctx, w, boardwire.MemberRemoved, a.now())
}

func (a *app) setLink(ctx context.Context, w *watched, edit func(*link)) error {
	w.saving.Lock()
	defer w.saving.Unlock()
	lk := w.status().link
	edit(&lk)
	if err := a.links.h.StorageSet(ctx, linkKey(lk.Server, lk.Board), lk); err != nil {
		return err
	}
	w.mu.Lock()
	edit(&w.link)
	w.mu.Unlock()
	a.touch(lk.Workspace, "", "")
	return nil
}

func (a *app) endLink(ctx context.Context, w *watched, state string, at time.Time) error {
	if err := a.setLink(ctx, w, func(l *link) { l.State, l.EndedAt = state, at }); err != nil {
		return err
	}
	w.drop()
	a.touch(w.status().Workspace, "", "")
	return os.RemoveAll(a.links.folder(w.status().link))
}

func (w *watched) drop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.view, w.records, w.bodies, w.seq, w.unsaved = nil, nil, nil, 0, false
}

func (a *app) takeChanges(ctx context.Context, client *boardClient, w *watched) error {
	lk := w.status()
	w.mu.Lock()
	records, seq, rest := maps.Clone(w.records), w.seq, w.restOf
	w.mu.Unlock()
	if a.now().Before(rest) {
		return errBoardTooLarge
	}
	if records == nil {
		records = map[string]boardwire.Record{}
	}
	changed := false
	var got boardwire.ChangesReply
	for page := 1; ; page++ {
		if page > mostChangePages {
			return errBoardBroken
		}
		got = boardwire.ChangesReply{}
		if err := client.call(ctx, boardwire.MethodChanges, lk.Board, boardwire.ChangesArgs{Since: seq}, &got); err != nil {
			return err
		}
		if got.State == boardwire.BoardRetired {
			return a.endLink(ctx, w, linkRetired, got.StateAt)
		}
		if got.Reset {
			if page > 1 {
				return errBoardBroken
			}
			clear(records)
			seq = 0
		}
		changed = changed || got.Reset || len(got.Put)+len(got.Delete) > 0
		for _, key := range got.Delete {
			delete(records, key)
		}
		for _, rec := range got.Put {
			if rec.Board == lk.Board && rec.CheckSeal() == nil {
				records[rec.Key] = rec
			}
		}
		if tooLarge(records) {
			w.drop()
			w.mu.Lock()
			w.restOf = a.now().Add(a.links.pace.large)
			w.mu.Unlock()
			return errBoardTooLarge
		}
		stuck := got.More && got.Seq <= seq
		seq = got.Seq
		if !got.More || stuck {
			break
		}
	}
	w.mu.Lock()
	first := w.view == nil
	w.seq, w.records = seq, records
	w.unsaved = w.unsaved || changed
	away := !got.LastSeen.IsZero() && got.Now.Sub(got.LastSeen) > ownerAway
	turned := w.away != away
	w.away = away
	w.link.SeenAt, w.link.LastSeen = a.now(), got.LastSeen
	if got.Level != "" {
		w.link.Level = got.Level
	}
	w.mu.Unlock()
	if !changed && !first {
		if turned {
			a.touch(lk.Workspace, "", "")
		}
		a.keep(w, false)
		return nil
	}
	err := a.draw(w)
	a.keep(w, false)
	return err
}

const mostChangePages = 32 * boardwire.MaxPublish / boardwire.MaxRequest

func tooLarge(records map[string]boardwire.Record) bool {
	total, cards := 0, 0
	for _, r := range records {
		total += len(r.Key) + len(r.Body) + weightOfPart*(1+bytes.Count(r.Body, []byte{'{'}))
		if r.Kind == boardwire.KindCard {
			cards++
		}
	}
	return total > mostViewBytes || cards > mostViewCards
}

func (a *app) draw(w *watched) error {
	w.drawing.Lock()
	defer w.drawing.Unlock()
	w.mu.Lock()
	lk, records, old := w.link, w.records, w.bodies
	w.mu.Unlock()
	bodies := make(map[string]decoded, len(records))
	list := make([]boardwire.Body, 0, len(records))
	for _, key := range slices.Sorted(maps.Keys(records)) {
		rec := records[key]
		d := old[key]
		if d.body == nil || d.hash != rec.Hash {
			if rec.Check() != nil {
				continue
			}
			body, err := rec.Decode()
			if err != nil {
				continue
			}
			d = decoded{hash: rec.Hash, body: body}
		}
		bodies[key] = d
		list = append(list, d.body)
	}
	v, err := newViewer(a, lk, list)
	w.mu.Lock()
	w.view, w.bodies = v, bodies
	if v != nil {
		b, _ := v.store.board(lk.Workspace, lk.Board)
		w.link.Title, w.link.Owner = b.Title, v.guest.owner.Name
	}
	w.mu.Unlock()
	if v != nil {
		a.dropPapers(lk, v.guest)
	}
	a.touch(lk.Workspace, "", "")
	return err
}

func (a *app) keep(w *watched, now bool) {
	w.saving.Lock()
	defer w.saving.Unlock()
	w.mu.Lock()
	lk, records, seq := w.link, w.records, w.seq
	at := a.now()
	reads := lk.State == boardwire.MemberIn
	linkDue := reads && (now || at.Sub(w.linkAt) >= a.links.pace.save)
	due := reads && w.unsaved && (now || at.Sub(w.savedAt) >= a.links.pace.save)
	if linkDue {
		w.linkAt = at
	}
	if due {
		w.unsaved, w.savedAt = false, at
	}
	w.mu.Unlock()
	if linkDue {
		ctx, cancel := context.WithTimeout(context.Background(), needsTimeout)
		defer cancel()
		logUI("keep the link of "+lk.Board, a.links.h.StorageSet(ctx, linkKey(lk.Server, lk.Board), lk))
	}
	if !due {
		return
	}
	kept := keptRecords{Seq: seq, Records: slices.Collect(maps.Values(records))}
	if err := writeWhole(filepath.Join(a.links.folder(lk), recordsFile), kept); err != nil {
		logUI("keep the records of "+lk.Board, err)
		w.mu.Lock()
		w.unsaved = true
		w.mu.Unlock()
	}
}

func writeWhole(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (a *app) restore(w *watched) {
	lk := w.status()
	if lk.ended() {
		logUI("delete the files of "+lk.Board, os.RemoveAll(a.links.folder(lk.link)))
		return
	}
	w.mu.Lock()
	known := w.records != nil
	w.mu.Unlock()
	if known || lk.State != boardwire.MemberIn {
		return
	}
	raw, err := os.ReadFile(filepath.Join(a.links.folder(lk.link), recordsFile))
	if err != nil {
		return
	}
	var kept keptRecords
	if err := json.Unmarshal(raw, &kept); err != nil {
		logUI("read the records of "+lk.Board, err)
		return
	}
	records := map[string]boardwire.Record{}
	for _, rec := range kept.Records {
		if rec.Board == lk.Board && rec.CheckSeal() == nil {
			records[rec.Key] = rec
		}
	}
	w.mu.Lock()
	w.records, w.seq = records, kept.Seq
	w.mu.Unlock()
	a.noteLink(w, a.draw(w))
}

func (a *app) teamJoin(ctx context.Context, ws, text, name string) (link, error) {
	inv, err := boardwire.ParseInvite(text)
	if err != nil {
		return link{}, err
	}
	if inv.Host {
		return link{}, errHostInvite
	}
	if err := a.links.ensure(ctx); err != nil {
		return link{}, err
	}
	team, got, err := a.teamEnter(ctx, inv, name)
	if err != nil {
		return link{}, err
	}
	if !id.Valid("fb", got.Board) {
		return link{}, errBadBoard
	}
	keys, err := a.store.h.StorageList(ctx, "board/")
	if err != nil {
		return link{}, err
	}
	if slices.ContainsFunc(keys, func(key string) bool { return strings.HasSuffix(key, "/"+got.Board) }) {
		return link{}, errBoardHere
	}
	lk := link{Server: team.URL, Board: got.Board, Workspace: ws, Person: got.Person, Device: got.Device, Join: got.Join, Level: got.Level, State: boardwire.MemberWaiting, Since: a.now()}
	if got.Join == "" {
		lk.State = boardwire.MemberIn
	}
	old := a.links.of(lk.Board)
	if old != nil {
		if was := old.status(); was.Server != lk.Server && !was.ended() {
			return link{}, errOtherServer
		}
		old.stop()
	}
	if err := a.links.h.StorageSet(ctx, linkKey(lk.Server, lk.Board), lk); err != nil {
		if old != nil {
			a.runLink(old)
		}
		return link{}, err
	}
	if old != nil && old.status().Server != lk.Server {
		was := old.status()
		logUI("forget an old link", a.links.h.StorageDelete(ctx, linkKey(was.Server, was.Board)))
	}
	w := &watched{link: lk, wake: make(chan struct{}, 1)}
	a.links.mu.Lock()
	a.links.all[lk.Board] = w
	a.links.mu.Unlock()
	a.runLink(w)
	a.touch(ws, "", "")
	return lk, nil
}

func (a *app) teamLeave(ctx context.Context, board string) error {
	if err := a.links.ensure(ctx); err != nil {
		return err
	}
	w := a.links.of(board)
	if w == nil {
		return errNoLink
	}
	lk := w.status()
	if !lk.ended() {
		client, err := a.teams.client(ctx, lk.Server, "")
		if err == nil {
			err = client.call(ctx, boardwire.MethodLeave, board, struct{}{}, nil)
		}
		if err != nil && !errors.Is(err, errNotConnected) && !errors.Is(err, &boardwire.Error{Code: boardwire.CodeNoAccess}) {
			return err
		}
	}
	w.stop()
	if err := a.links.h.StorageDelete(ctx, linkKey(lk.Server, board)); err != nil {
		a.runLink(w)
		return err
	}
	a.links.mu.Lock()
	delete(a.links.all, board)
	a.links.mu.Unlock()
	a.touch(lk.Workspace, "", "")
	return os.RemoveAll(a.links.folder(lk.link))
}

func (a *app) teamShow(ctx context.Context, board, into string) error {
	if err := a.links.ensure(ctx); err != nil {
		return err
	}
	w := a.links.of(board)
	if w == nil {
		return errNoLink
	}
	if a.workspaces != nil {
		all, err := a.workspaces(ctx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(all, func(x contract.Workspace) bool { return x.ID == into }) {
			return errNoWorkspace
		}
	}
	return a.moveLink(ctx, w, into)
}

func (a *app) moveLink(ctx context.Context, w *watched, into string) error {
	from := w.status().Workspace
	if err := a.setLink(ctx, w, func(l *link) { l.Workspace = into }); err != nil {
		return err
	}
	if w.viewer() != nil {
		a.noteLink(w, a.draw(w))
	}
	a.touch(from, "", "")
	return nil
}

func (a *app) rehomeLinks(ctx context.Context) {
	if a.workspaces == nil {
		return
	}
	a.links.mu.Lock()
	all := slices.Collect(maps.Values(a.links.all))
	a.links.mu.Unlock()
	if len(all) == 0 {
		return
	}
	list, err := a.workspaces(ctx)
	if err != nil || len(list) == 0 {
		logUI("read the workspaces", err)
		return
	}
	home := list[max(0, slices.IndexFunc(list, func(w contract.Workspace) bool { return w.Home }))].ID
	for _, w := range all {
		if at := w.status().Workspace; !slices.ContainsFunc(list, func(x contract.Workspace) bool { return x.ID == at }) {
			logUI("move the board "+w.status().Board, a.moveLink(ctx, w, home))
		}
	}
}

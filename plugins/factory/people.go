package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/boardwire"
)

const (
	joinNeedPrefix = "fc_"
	joinNeedChars  = 16
	codeTail       = 4
	maxPeopleReads = 3

	removedPerson = "a removed person"
)

var (
	errJoinClosed    = errors.New("this request is closed")
	errWrongCode     = errors.New("this is not the code of the device that opened the link: ask for it again, or refuse and make a new link")
	errNoPerson      = errors.New("this person is not on the board")
	errOwnerStays    = errors.New("the owner of the board stays on it")
	errNoInvite      = errors.New("there is no such invitation")
	errPeopleBusy    = errors.New("the list of people changes right now: try again")
	errReturning     = errors.New("this board goes back to this Mac: nobody can be invited now")
	personColours    = []string{"blue", "magenta", "sky", "purple", "indigo", "graphite"}
	errNoAnswerSaved = errors.New("the team server does not answer: it gets this as soon as it is back")
)

type joinAsk struct {
	ID     string
	Need   string
	Person string
	Name   string
	Level  string
	Kind   string
	Device string
	Key    []byte
	At     time.Time
}

type invitation struct {
	ID    string
	Level string
	Until time.Time
	Link  string
}

type roster struct {
	Joins   []joinAsk
	Invites []invitation
}

type rosters struct {
	mu    sync.Mutex
	all   map[string]roster
	turns map[string]int
	links map[string]string

	closed map[string]bool
}

func newRosters() *rosters {
	return &rosters{all: map[string]roster{}, turns: map[string]int{}, links: map[string]string{}, closed: map[string]bool{}}
}

func (r *rosters) of(ws, board string) roster {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.all[boardRef(ws, board)]
}

func (r *rosters) turn(ws, board string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.turns[boardRef(ws, board)]
}

func (r *rosters) replace(ws, board string, turn int, next roster) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.turns[boardRef(ws, board)] != turn {
		return false
	}
	r.set(ws, board, func(cur *roster) { *cur = next })
	return true
}

func (r *rosters) edit(ws, board string, fn func(*roster)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.turns[boardRef(ws, board)]++
	r.set(ws, board, fn)
}

func (r *rosters) set(ws, board string, fn func(*roster)) {
	cur := r.all[boardRef(ws, board)]
	before := cur.Joins
	cur.Joins, cur.Invites = slices.Clone(cur.Joins), slices.Clone(cur.Invites)
	fn(&cur)
	for _, j := range before {
		if !slices.ContainsFunc(cur.Joins, func(k joinAsk) bool { return k.Need == j.Need }) {
			r.closed[j.Need] = true
		}
	}
	r.all[boardRef(ws, board)] = cur
}

func (r *rosters) wasClosed(need string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed[need]
}

func (r *rosters) drop(ws, board string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.all, boardRef(ws, board))
}

func (r *rosters) keepLink(invite, link string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.links[invite] = link
}

func (r *rosters) link(invite string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.links[invite]
}

func accessWord(level string) string {
	switch level {
	case boardwire.LevelOwner:
		return "Owner"
	case boardwire.LevelParticipates:
		return "Takes part"
	}
	return "Watches"
}

func joinNeed(join string) string {
	sum := sha256.Sum256([]byte(join))
	return joinNeedPrefix + hex.EncodeToString(sum[:])[:joinNeedChars]
}

func (a *app) joinByNeed(ws, need string) (string, joinAsk, bool) {
	for _, board := range a.store.sharedBoards(ws) {
		if a.stoppedHere(ws, board) {
			continue
		}
		for _, j := range a.people.of(ws, board).Joins {
			if j.Need == need {
				return board, j, true
			}
		}
	}
	return "", joinAsk{}, false
}

func (s boardShare) person(id string) (person, bool) {
	i := slices.IndexFunc(s.People, func(p person) bool { return p.ID == id })
	if i < 0 {
		return person{}, false
	}
	return s.People[i], true
}

func (s *boardShare) putPerson(p person) {
	if i := slices.IndexFunc(s.People, func(q person) bool { return q.ID == p.ID }); i >= 0 {
		s.People[i] = p
		return
	}
	s.People = append(s.People, p)
}

func (s boardShare) freeColour() string {
	for _, c := range personColours {
		if !slices.ContainsFunc(s.People, func(p person) bool { return p.Colour == c && p.State != boardwire.MemberRemoved }) {
			return c
		}
	}
	return personColours[len(s.People)%len(personColours)]
}

func (s boardShare) label(p person) string {
	twin := func(q person) bool {
		return q.ID != p.ID && q.State != boardwire.MemberRemoved && strings.EqualFold(q.Name, p.Name)
	}
	if len(p.Key) == 0 || !slices.ContainsFunc(s.People, twin) {
		return p.Name
	}
	code := boardwire.DeviceCode(p.Key)
	return p.Name + " " + code[len(code)-codeTail:]
}

func (a *app) personName(ws, id string) string {
	if a.watches() {
		return cmp.Or(a.guest.nameOf(id), removedPerson)
	}
	for _, board := range a.store.sharedBoards(ws) {
		sh, _ := a.store.share(ws, board)
		if p, ok := sh.person(id); ok {
			return sh.label(p)
		}
	}
	return removedPerson
}

func (a *app) engineClient(ctx context.Context, ws, board string) (*boardClient, boardShare, error) {
	sh, ok := a.store.share(ws, board)
	if !ok {
		return nil, sh, errNotShared
	}
	if err := a.guard(ctx, ws, board); err != nil {
		return nil, sh, err
	}
	if sh.Phase == phaseReturning {
		return nil, sh, errReturning
	}
	client, err := a.teams.client(ctx, sh.Server, board)
	return client, sh, err
}

func (a *app) invite(ctx context.Context, ws, board string) (invitation, error) {
	client, sh, err := a.engineClient(ctx, ws, board)
	if err != nil {
		return invitation{}, err
	}
	var made boardwire.InviteNewReply
	if err := client.call(ctx, boardwire.MethodInviteNew, board, boardwire.InviteNewArgs{Engine: sh.Engine, Level: boardwire.LevelWatches}, &made); err != nil {
		return invitation{}, a.engineRefused(ctx, ws, board, err)
	}
	out := invitation{ID: made.ID, Level: boardwire.LevelWatches, Until: a.now().Add(boardwire.InviteLife), Link: boardwire.Invite{Server: sh.Server, Code: made.Code}.Web()}
	a.people.keepLink(out.ID, out.Link)
	a.people.edit(ws, board, func(r *roster) {
		r.Invites = append(slices.DeleteFunc(r.Invites, func(i invitation) bool { return i.ID == out.ID }), out)
	})
	a.touch(ws, "", board)
	return out, nil
}

func (a *app) inviteCancel(ctx context.Context, ws, board, invite string) error {
	client, sh, err := a.engineClient(ctx, ws, board)
	if err != nil {
		return err
	}
	err = client.call(ctx, boardwire.MethodInviteCancel, board, boardwire.InviteCancelArgs{Engine: sh.Engine, Invite: invite}, nil)
	if errors.Is(err, &boardwire.Error{Code: boardwire.CodeNotFound}) {
		err = errNoInvite
	}
	if err != nil && !errors.Is(err, errNoInvite) {
		return a.engineRefused(ctx, ws, board, err)
	}
	a.people.edit(ws, board, func(r *roster) {
		r.Invites = slices.DeleteFunc(r.Invites, func(i invitation) bool { return i.ID == invite })
	})
	a.touch(ws, "", board)
	return err
}

func (a *app) readPeople(ctx context.Context, client *boardClient, ws, board string, engine int64) (boardwire.PeopleReply, error) {
	for range maxPeopleReads {
		turn := a.people.turn(ws, board)
		there, next, err := a.askPeople(ctx, client, ws, board, engine)
		if err != nil {
			return there, err
		}
		if a.people.replace(ws, board, turn, next) {
			a.touch(ws, "", "")
			a.poke(ws)
			return there, nil
		}
	}
	return boardwire.PeopleReply{}, errPeopleBusy
}

func (a *app) askPeople(ctx context.Context, client *boardClient, ws, board string, engine int64) (boardwire.PeopleReply, roster, error) {
	var there boardwire.PeopleReply
	if err := client.call(ctx, boardwire.MethodPeople, board, boardwire.EngineArgs{Engine: engine}, &there); err != nil {
		return there, roster{}, a.engineRefused(ctx, ws, board, err)
	}
	ahead := a.now().Sub(there.Now)
	var next roster
	for i, j := range there.Joins {
		there.Joins[i].Name = boardwire.CleanName(j.Name)
		next.Joins = append(next.Joins, joinAsk{
			ID: j.ID, Need: joinNeed(j.ID), Person: j.Person, Name: there.Joins[i].Name, Level: j.Level, Kind: j.Kind,
			Device: boardwire.CleanName(j.Device), Key: j.Key, At: j.Created.Add(ahead).Round(time.Second),
		})
	}
	for _, i := range there.Invites {
		next.Invites = append(next.Invites, invitation{ID: i.ID, Level: i.Level, Until: i.Expires.Add(ahead).Round(time.Second), Link: a.people.link(i.ID)})
	}
	return there, next, nil
}

func (a *app) joinAnswer(ctx context.Context, ws, board, join, code string, let bool) error {
	client, sh, err := a.engineClient(ctx, ws, board)
	if err != nil {
		return err
	}
	there, err := a.readPeople(ctx, client, ws, board, sh.Engine)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(there.Joins, func(j boardwire.Join) bool { return j.ID == join })
	if i < 0 {
		return errJoinClosed
	}
	asks := there.Joins[i]
	if !let {
		err := client.call(ctx, boardwire.MethodJoinRefuse, board, boardwire.JoinAnswerArgs{Engine: sh.Engine, Join: join}, nil)
		if err != nil && !errors.Is(err, &boardwire.Error{Code: boardwire.CodeNotFound}) {
			return a.engineRefused(ctx, ws, board, err)
		}
		a.forgetJoin(ws, board, join)
		return nil
	}
	if !boardwire.SameCode(code, asks.Key) {
		return errWrongCode
	}
	p := person{
		ID: asks.Person, Name: asks.Name, Level: boardwire.LevelWatches, State: boardwire.MemberIn, Device: boardwire.CleanName(asks.Device),
		Key: asks.Key, Since: a.now(), Unsent: true, Join: join,
	}
	if _, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		p.Colour = sh.freeColour()
		if old, ok := sh.person(p.ID); ok && old.Colour != "" {
			p.Colour = old.Colour
		}
		sh.putPerson(p)
		return nil
	}); err != nil {
		return err
	}
	err = a.settlePerson(ctx, client, ws, board, p)
	a.forgetJoin(ws, board, join)
	return err
}

func (a *app) forgetJoin(ws, board, join string) {
	a.people.edit(ws, board, func(r *roster) {
		r.Joins = slices.DeleteFunc(r.Joins, func(j joinAsk) bool { return j.ID == join })
	})
	a.peopleChanged(ws, board)
}

func (a *app) peopleChanged(ws, board string) {
	a.touchFeeds(ws, "", board)
	a.touch(ws, "", "")
	a.poke(ws)
}

func (a *app) personRemove(ctx context.Context, ws, board, id string) error {
	sh, ok := a.store.share(ws, board)
	if !ok {
		return errNotShared
	}
	if err := a.guard(ctx, ws, board); err != nil {
		return err
	}
	switch p, ok := sh.person(id); {
	case !ok || p.State == boardwire.MemberRemoved:
		return errNoPerson
	case p.Level == boardwire.LevelOwner:
		return errOwnerStays
	}
	next, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		p, ok := sh.person(id)
		if !ok {
			return errNoPerson
		}
		p.State, p.Unsent, p.Join, p.Removed = boardwire.MemberRemoved, true, "", a.now()
		sh.putPerson(p)
		return nil
	})
	if err != nil {
		return err
	}
	defer a.peopleChanged(ws, board)
	client, err := a.teams.client(ctx, sh.Server, board)
	if err != nil {
		return err
	}
	p, _ := next.person(id)
	return a.settlePerson(ctx, client, ws, board, p)
}

func (a *app) settlePerson(ctx context.Context, client *boardClient, ws, board string, p person) error {
	sh, ok := a.store.share(ws, board)
	if !ok {
		return errNotShared
	}
	method, args := boardwire.MethodPersonRemove, any(boardwire.PersonRemoveArgs{Engine: sh.Engine, Person: p.ID})
	if p.State == boardwire.MemberIn {
		method, args = boardwire.MethodJoinConfirm, boardwire.JoinAnswerArgs{Engine: sh.Engine, Join: p.Join, Key: p.Key, Colour: p.Colour}
	}
	err := client.call(ctx, method, board, args, nil)
	refusal, refused := errors.AsType[*boardwire.Error](err)
	gone := refused && (refusal.Code == boardwire.CodeNotFound || refusal.Code == boardwire.CodeBadRequest)
	switch {
	case errors.Is(err, errNoServer):
		return errNoAnswerSaved
	case err != nil && !gone:
		return a.engineRefused(ctx, ws, board, err)
	}
	if _, stored := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		now, ok := sh.person(p.ID)
		if !ok || now.State != p.State || now.Join != p.Join || !now.Unsent {
			return errNoChange
		}
		now.Unsent, now.Join = false, ""
		if gone && p.State == boardwire.MemberIn {
			now.State, now.Removed = boardwire.MemberRemoved, a.now()
		}
		sh.putPerson(now)
		return nil
	}); stored != nil && !errors.Is(stored, errNoChange) {
		return stored
	}
	if gone && p.State == boardwire.MemberIn {
		return errJoinClosed
	}
	return nil
}

func (a *app) followServer(ctx context.Context, ws, board string, there boardwire.PeopleReply, restored bool) error {
	_, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		changed := sh.Adopt
		for _, m := range there.People {
			p, ok := sh.person(m.Person)
			switch {
			case m.Person == sh.Owner || restored:
				continue
			case !ok && sh.Adopt:
				p = person{ID: m.Person, Name: boardwire.CleanName(m.Name), Colour: m.Colour, Level: boardwire.LevelWatches, State: m.State, Device: boardwire.CleanName(m.Device), Key: m.Key, Since: m.Since}
			case ok && m.State == boardwire.MemberRemoved && p.State == boardwire.MemberIn && !p.Unsent:
				p.State, p.Removed = boardwire.MemberRemoved, a.now()
			default:
				continue
			}
			sh.putPerson(p)
			changed = true
		}
		sh.Adopt = false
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

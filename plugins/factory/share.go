package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/id"
)

const (
	phaseUploading = "uploading"
	phaseLive      = "live"
	phaseReturning = "returning"

	stopOld   = "old"
	stopMoved = "moved"

	mostUnsure = 10
)

var (
	errShared       = errors.New("this board is on a team server already")
	errNotShared    = errors.New("this board is only on this Mac")
	errNotUploading = errors.New("this board has moved already: take it back instead")
	errRunsHere     = errors.New("this board runs on this Mac already")
	errStillRuns    = errors.New("this board runs on this Mac: take it back before you remove it")
)

type boardShare struct {
	Phase      string               `json:"phase"`
	Server     string               `json:"server"`
	Owner      string               `json:"owner"`
	Mac        string               `json:"mac,omitempty"`
	Identity   string               `json:"identity"`
	Engine     int64                `json:"engine"`
	Rev        boardwire.Revision   `json:"rev"`
	Sending    []boardwire.Revision `json:"sending,omitempty"`
	People     []person             `json:"people,omitempty"`
	Folders    []string             `json:"folders,omitempty"`
	Hidden     []string             `json:"hidden,omitempty"`
	SentAt     time.Time            `json:"sentAt,omitzero"`
	StopReason string               `json:"stopReason,omitempty"`
	StoppedAt  time.Time            `json:"stoppedAt,omitzero"`
	Forgotten  bool                 `json:"forgotten,omitempty"`
	Adopt      bool                 `json:"adopt,omitempty"`
	Replace    bool                 `json:"replace,omitempty"`
}

type person struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Colour  string    `json:"colour,omitempty"`
	Level   string    `json:"level"`
	State   string    `json:"state"`
	Device  string    `json:"device,omitempty"`
	Key     []byte    `json:"key,omitempty"`
	Since   time.Time `json:"since,omitzero"`
	Unsent  bool      `json:"unsent,omitempty"`
	Join    string    `json:"join,omitempty"`
	Removed time.Time `json:"removed,omitzero"`
}

func (s boardShare) clone() boardShare {
	s.People = slices.Clone(s.People)
	s.Folders = slices.Clone(s.Folders)
	s.Hidden = slices.Clone(s.Hidden)
	s.Sending = slices.Clone(s.Sending)
	return s
}

func (s boardShare) behind(server boardwire.Revision) bool {
	return server != s.Rev && !slices.Contains(s.Sending, server) && server.N >= s.Rev.N
}

func (s boardShare) next(follows boardwire.Revision) boardwire.Revision {
	n := max(s.Rev.N, follows.N)
	for _, r := range s.Sending {
		n = max(n, r.N)
	}
	return boardwire.Revision{N: n + 1, ID: id.New("fp")}
}

func shareKey(ws, board string) string {
	return sharePrefix(ws) + board
}

func sharePrefix(ws string) string {
	return "share/" + ws + "/"
}

func (s *store) loadShares(ctx context.Context, ws string, st *workspaceState) error {
	keys, err := s.h.StorageList(ctx, sharePrefix(ws))
	if err != nil {
		return err
	}
	for _, key := range keys {
		var sh boardShare
		if ok, err := s.h.StorageGet(ctx, key, &sh); err != nil || !ok {
			return fmt.Errorf("read %s: %w", key, err)
		}
		st.shares[strings.TrimPrefix(key, sharePrefix(ws))] = sh
	}
	return nil
}

func (s *store) share(ws, board string) (boardShare, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return boardShare{}, false
	}
	sh, ok := st.shares[liveBoard(board)]
	return sh.clone(), ok
}

func (s *store) sharedBoards(ws string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]string, 0, len(st.shares))
	for board := range st.shares {
		out = append(out, board)
	}
	slices.Sort(out)
	return out
}

func (s *store) addShare(ctx context.Context, ws, board string, sh boardShare) error {
	defer s.lock(ws)()
	if _, ok := s.share(ws, board); ok {
		return errShared
	}
	if _, ok := s.board(ws, board); !ok {
		return errBoardNotFound
	}
	return s.putShareLocked(ctx, ws, board, sh)
}

func (s *store) mutateShare(ctx context.Context, ws, board string, fn func(*boardShare) error) (boardShare, error) {
	if err := s.ensure(ctx, ws); err != nil {
		return boardShare{}, err
	}
	defer s.lock(ws)()
	sh, ok := s.share(ws, board)
	if !ok {
		return boardShare{}, errNotShared
	}
	if err := fn(&sh); err != nil {
		return sh, err
	}
	return sh, s.putShareLocked(ctx, ws, board, sh)
}

func (s *store) putShareLocked(ctx context.Context, ws, board string, sh boardShare) error {
	if err := s.h.StorageSet(ctx, shareKey(ws, board), sh); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].shares[board] = sh.clone()
	return nil
}

func (s *store) dropShare(ctx context.Context, ws, board string) error {
	defer s.lock(ws)()
	if err := s.h.StorageDelete(ctx, shareKey(ws, board)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state[ws].shares, board)
	return nil
}

func (a *app) shareStart(ctx context.Context, ws, board string, team teamServer, folders []string) error {
	if _, ok := a.store.board(ws, board); !ok {
		return errBoardNotFound
	}
	if _, ok := a.store.share(ws, board); ok {
		return errShared
	}
	identity, err := a.engines.identity(ctx, board)
	if err != nil {
		return err
	}
	owner := person{ID: team.Person, Name: team.Name, Colour: personColours[0], Level: boardwire.LevelOwner, State: boardwire.MemberIn, Device: a.engines.macName(ctx), Since: a.now()}
	a.engines.answered(ws, board)
	if err := a.store.addShare(ctx, ws, board, boardShare{
		Phase: phaseUploading, Server: team.URL, Owner: team.Person, Mac: a.engines.macName(ctx), Identity: identity,
		People: []person{owner}, Folders: folders,
	}); err != nil {
		return err
	}
	a.startFeed(ws, board)
	a.touch(ws, "", board)
	return nil
}

func (a *app) shareReplace(ctx context.Context, ws, board string) error {
	if err := a.guard(ctx, ws, board); err != nil {
		return err
	}
	if _, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		if sh.Phase != phaseUploading || sh.Engine != 0 {
			return errNotUploading
		}
		sh.Replace = true
		return nil
	}); err != nil {
		return err
	}
	a.pokeFeed(ws, board)
	a.touch(ws, "", board)
	return nil
}

func (a *app) shareCancel(ctx context.Context, ws, board string) error {
	return a.giveBack(ctx, ws, board, func(sh *boardShare) error {
		if sh.Phase != phaseUploading {
			return errNotUploading
		}
		return nil
	})
}

func (a *app) shareReturn(ctx context.Context, ws, board string) error {
	return a.giveBack(ctx, ws, board, func(*boardShare) error { return nil })
}

func (a *app) giveBack(ctx context.Context, ws, board string, check func(*boardShare) error) error {
	if err := a.guard(ctx, ws, board); err != nil {
		return err
	}
	if _, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		if err := check(sh); err != nil {
			return err
		}
		sh.Phase = phaseReturning
		return nil
	}); err != nil {
		return err
	}
	a.pokeFeed(ws, board)
	a.touch(ws, "", board)
	return nil
}

func (a *app) shareReturnAlone(ctx context.Context, ws, board string) error {
	if _, ok := a.store.share(ws, board); !ok {
		return errNotShared
	}
	if err := a.guard(ctx, ws, board); err != nil {
		return err
	}
	return a.endShare(ctx, ws, board)
}

func (a *app) endShare(ctx context.Context, ws, board string) error {
	if err := a.store.dropShare(ctx, ws, board); err != nil {
		return err
	}
	a.people.drop(ws, board)
	a.pokeFeed(ws, board)
	a.touch(ws, "", "")
	a.poke(ws)
	return nil
}

func (a *app) boardForget(ctx context.Context, ws, board string, on bool) error {
	if _, ok := a.store.share(ws, board); !ok {
		return errNotShared
	}
	if on && a.guard(ctx, ws, board) == nil {
		return errStillRuns
	}
	if _, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		sh.Forgotten = on
		return nil
	}); err != nil {
		return err
	}
	a.touch(ws, "", "")
	a.poke(ws)
	return nil
}

func (a *app) engineTake(ctx context.Context, ws, board string) error {
	sh, ok := a.store.share(ws, board)
	if !ok {
		return errNotShared
	}
	if state, _ := a.engineState(ws, board); state == engineRuns {
		return errRunsHere
	}
	identity, err := a.engines.identity(ctx, board)
	if err != nil {
		return err
	}
	client, err := a.teams.client(ctx, sh.Server, board)
	if err != nil {
		return err
	}
	var took boardwire.EngineTakeReply
	if err := client.call(ctx, boardwire.MethodEngineTake, board, struct{}{}, &took); err != nil {
		return err
	}
	if err := a.teams.keepBoardToken(ctx, sh.Server, board, took.Token); err != nil {
		return err
	}
	mac := a.engines.macName(ctx)
	if _, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		sh.Identity, sh.Mac, sh.Engine = identity, mac, took.Engine
		sh.Rev, sh.Sending = took.Revision, nil
		sh.StopReason, sh.StoppedAt, sh.Forgotten, sh.Adopt = "", time.Time{}, false, true
		return nil
	}); err != nil {
		return err
	}
	a.engines.answered(ws, board)
	a.startFeed(ws, board)
	a.touch(ws, "", "")
	a.poke(ws)
	return nil
}

func (a *app) stopEngine(ctx context.Context, ws, board, why string) {
	if _, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		if sh.StopReason != "" {
			return errNoChange
		}
		sh.StopReason, sh.StoppedAt = why, a.now()
		return nil
	}); err != nil && !errors.Is(err, errNoChange) && !errors.Is(err, errNotShared) {
		logUI("stop the engine of board "+board, err)
	}
	a.forget(sentNeeds)
	a.touch(ws, "", "")
	a.poke(ws)
}

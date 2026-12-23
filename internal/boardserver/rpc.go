package boardserver

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/id"
)

const (
	personPrefix = "fp"
	devicePrefix = "fd"
	invitePrefix = "fi"
	joinPrefix   = "fj"
)

var boardForm = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

func (s *Server) call(ctx context.Context, token string, c boardwire.Call, entry *entry) (any, error) {
	m, known := methods[c.Method]
	if !known {
		return nil, noAccess()
	}
	entry.method = c.Method
	err := s.store.read(ctx, func(t *tx) error {
		_, err := allow(t, s.cfg.Now(), token, m, c.Board)
		return err
	})
	if err != nil {
		return nil, err
	}
	if m.right != deviceAny && m.right != confirmed && boardForm.MatchString(c.Board) {
		entry.board = c.Board
	}
	run, err := m.parse(c.Args)
	if err != nil {
		return nil, err
	}
	in := s.store.write
	if m.reads {
		in = s.store.read
	}
	var (
		out any
		v   *visit
	)
	err = in(ctx, func(t *tx) error {
		var err error
		if v, err = allow(t, s.cfg.Now(), token, m, c.Board); err != nil {
			return err
		}
		if out, err = run(v); err == nil && c.Method == boardwire.MethodPublish {
			err = s.fits(t, c.Board, 0)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	s.settle(ctx, v)
	return out, nil
}

func (s *Server) settle(ctx context.Context, v *visit) {
	for _, person := range v.dropped {
		s.hub.drop(person)
	}
	if v.wake {
		s.hub.wake()
	}
	if len(v.gone) == 0 && !v.wiped {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), afterTimeout)
	defer cancel()
	if v.wiped {
		if err := s.store.forget(ctx); err != nil {
			s.cfg.Log.Printf("the log of the database was not emptied: %s %s", v.board.id, cause(err))
		}
	}
	if err := s.unlink(ctx, v.board.id, v.gone); err != nil {
		s.cfg.Log.Printf("a file was not deleted, the sweep takes it: %s %s", v.board.id, cause(err))
	}
}

func (v *visit) me() (any, error) {
	list, err := memberships(v.tx, v.who.person)
	return boardwire.MeReply{Person: v.who.person, Name: v.who.name, Device: v.who.device, Host: v.who.host, Boards: list}, err
}

func (v *visit) boards() (any, error) {
	list, err := visible(v.tx, v.who.person)
	out := boardwire.BoardsReply{Boards: make([]boardwire.BoardInfo, 0, len(list))}
	for _, b := range list {
		out.Boards = append(out.Boards, boardwire.BoardInfo{Board: b.id, State: b.state, Level: b.level, Seq: b.seq, LastSeen: moment(b.seenAt)})
	}
	return out, err
}

func (v *visit) boardCreate() (any, error) {
	if !boardForm.MatchString(v.named) {
		return nil, badRequest("The id of this board is not valid.")
	}
	b, now := v.board, v.now.UnixMilli()
	v.wake = true
	if b == nil {
		if err := v.exec(`INSERT INTO boards(id, state, state_at, owner, engine_no, engine_device, seen_at) VALUES (?, ?, ?, ?, 1, ?, ?)`,
			v.named, boardwire.BoardHidden, now, v.who.person, v.who.device, now); err != nil {
			return nil, err
		}
		return boardwire.CreateReply{Engine: 1}, v.exec(`INSERT INTO members(board, person, level, state, since) VALUES (?, ?, ?, ?, ?)`,
			v.named, v.who.person, boardwire.LevelOwner, boardwire.MemberIn, now)
	}
	if b.owner != v.who.person {
		return nil, noAccess()
	}
	switch b.state {
	case boardwire.BoardHidden:
		if b.engineDevice != v.who.device {
			return nil, engineMoved()
		}
		return boardwire.CreateReply{Engine: b.engineNo}, nil
	case boardwire.BoardRetired:
		if err := v.removeOthers(nil); err != nil {
			return nil, err
		}
		err := v.exec(`UPDATE boards SET state = ?, state_at = ?, restored = 0, engine_no = engine_no + 1, engine_device = ?,
			rev_n = 0, rev_id = '', seq = seq + 1, seq_floor = seq + 1, people_no = people_no + 1, seen_at = ? WHERE id = ?`,
			boardwire.BoardHidden, now, v.who.device, now, b.id)
		return boardwire.CreateReply{Engine: b.engineNo + 1}, err
	}
	return nil, noAccess()
}

func (v *visit) boardOpen(boardwire.EngineArgs) (any, error) {
	return v.toState(boardwire.BoardLive, boardwire.BoardHidden, boardwire.BoardReturning)
}

func (v *visit) boardClose(boardwire.EngineArgs) (any, error) {
	return v.toState(boardwire.BoardReturning, boardwire.BoardLive)
}

func (v *visit) boardRetire(boardwire.EngineArgs) (any, error) {
	if v.board.state == boardwire.BoardRetired {
		return nil, nil
	}
	waiting, err := column[string](v.tx, `SELECT person FROM members WHERE board = ? AND state = ?`, v.board.id, boardwire.MemberWaiting)
	if err != nil {
		return nil, err
	}
	for _, person := range waiting {
		if err := v.putOut(person); err != nil {
			return nil, err
		}
	}
	if v.gone, err = clearBoard(v.tx, v.board.id); err != nil {
		return nil, err
	}
	v.wiped = true
	return v.toState(boardwire.BoardRetired, v.board.state)
}

func (v *visit) engineTake() (any, error) {
	token, device := newToken(), id.New(devicePrefix)
	if err := addDevice(v.tx, device, v.who.person, token, v.who.key, v.who.kind, v.who.title, v.now); err != nil {
		return nil, err
	}
	v.wake = true
	number := v.board.engineNo + 1
	return boardwire.EngineTakeReply{Engine: number, Device: device, Token: token, Revision: v.board.rev, State: v.board.state},
		v.exec(`UPDATE boards SET engine_no = ?, engine_device = ?, seen_at = ? WHERE id = ?`, number, device, v.now.UnixMilli(), v.board.id)
}

func (v *visit) toState(to string, from ...string) (any, error) {
	if v.board.state == to {
		return nil, nil
	}
	if !slices.Contains(from, v.board.state) {
		return nil, badRequest("This board is " + v.board.state + ".")
	}
	v.wake = true
	return nil, v.exec(`UPDATE boards SET state = ?, state_at = ?, seq = seq + 1 WHERE id = ?`, to, v.now.UnixMilli(), v.board.id)
}

func clearBoard(t *tx, name string) ([]string, error) {
	gone, err := column[string](t, `SELECT sha256 FROM blobs WHERE board = ?`, name)
	if err != nil {
		return nil, err
	}
	for _, table := range []string{"records", "record_blobs", "blobs", "invites", "joins"} {
		if err := t.exec(`DELETE FROM `+table+` WHERE board = ?`, name); err != nil {
			return nil, err
		}
	}
	return gone, nil
}

func encodeReply(result any, refused *boardwire.Error) ([]byte, error) {
	reply := boardwire.Reply{Error: refused}
	if refused == nil {
		if result == nil {
			result = struct{}{}
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return nil, err
		}
		reply.Result = raw
	}
	return json.Marshal(reply)
}

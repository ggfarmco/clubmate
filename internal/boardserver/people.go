package boardserver

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"slices"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/id"
)

const (
	tokenPrefix = "cmb_"
	tokenBytes  = 32
	triesAnHour = 10
	joinWaits   = "waiting"
	joinLetIn   = "confirmed"
	joinRefused = "refused"
	joinGone    = "cancelled"
)

type seat struct {
	board
	level string
}

type invite struct {
	id        string
	board     string
	level     string
	expires   int64
	used      bool
	cancelled bool
}

func (s *Server) join(ctx context.Context, address, token string, args boardwire.JoinArgs) (*boardwire.JoinReply, error) {
	args.Name, args.Device = boardwire.CleanName(args.Name), boardwire.CleanName(args.Device)
	switch {
	case args.Name == "":
		return nil, badRequest("A name is needed.")
	case args.Device == "":
		return nil, badRequest("The device needs a name.")
	case len(args.Key) != ed25519.PublicKeySize:
		return nil, badRequest("The key of this device is not valid.")
	case args.Kind != boardwire.DeviceMac && (args.Host || args.Kind != boardwire.DevicePhone):
		return nil, badRequest("This kind of device cannot use this link.")
	}
	var (
		out     *boardwire.JoinReply
		refused error
	)
	if err := s.store.read(ctx, func(t *tx) error { return checkTries(t, address, s.cfg.Now()) }); err != nil {
		return nil, err
	}
	err := s.store.write(ctx, func(t *tx) error {
		now := s.cfg.Now()
		inv, err := findInvite(t, address, args, now)
		if wrong := new(boardwire.Error); errors.As(err, &wrong) {
			refused = wrong
			return nil
		}
		if err != nil {
			return err
		}
		out, err = useInvite(t, inv, token, args, now)
		return err
	})
	if err = errors.Join(err, refused); err != nil {
		return nil, err
	}
	s.hub.wake()
	return out, nil
}

func (v *visit) leave() (any, error) {
	rows, err := each(v.tx, func(r *sql.Rows, m *boardwire.Membership) error { return r.Scan(&m.Board, &m.Level) },
		`SELECT board, level FROM members WHERE person = ? AND (board = ? OR ? = '')`, v.who.person, v.named, v.named)
	if err != nil {
		return nil, err
	}
	if v.named != "" {
		if len(rows) == 0 {
			return nil, noAccess()
		}
		if rows[0].Level == boardwire.LevelOwner {
			return nil, badRequest("The owner cannot leave the board. Take it back.")
		}
	}
	for _, m := range rows {
		if m.Level == boardwire.LevelOwner {
			continue
		}
		if err := closeSeat(v.tx, m.Board, v.who.person, joinGone); err != nil {
			return nil, err
		}
	}
	v.wake = true
	v.dropped = append(v.dropped, v.who.person)
	return nil, nil
}

func (v *visit) people(boardwire.EngineArgs) (any, error) {
	out := boardwire.PeopleReply{Now: v.now.UTC()}
	var err error
	out.People, err = each(v.tx, func(r *sql.Rows, m *boardwire.Member) error {
		var since int64
		err := r.Scan(&m.Person, &m.Name, &m.Colour, &m.Level, &m.State, &since, &m.Kind, &m.Device, &m.Key)
		m.Since = moment(since)
		return err
	}, `SELECT m.person, p.name, m.colour, m.level, m.state, m.since, d.kind, d.name, d.public_key
		FROM members m JOIN people p ON p.id = m.person
		JOIN devices d ON d.id = (SELECT id FROM devices WHERE person = m.person ORDER BY rowid DESC LIMIT 1)
		WHERE m.board = ? AND m.state != ? ORDER BY m.since, m.person`, v.board.id, boardwire.MemberWaiting)
	if err != nil {
		return nil, err
	}
	out.Joins, err = each(v.tx, func(r *sql.Rows, j *boardwire.Join) error {
		var created int64
		err := r.Scan(&j.ID, &j.Person, &j.Name, &j.Level, &j.Kind, &j.Device, &j.Key, &created)
		j.Created = moment(created)
		return err
	}, `SELECT j.id, j.person, p.name, j.level, d.kind, d.name, d.public_key, j.created
		FROM joins j JOIN people p ON p.id = j.person JOIN devices d ON d.id = j.device
		WHERE j.board = ? AND j.state = ? ORDER BY j.created, j.id`, v.board.id, joinWaits)
	if err != nil {
		return nil, err
	}
	out.Invites, err = each(v.tx, func(r *sql.Rows, i *boardwire.InviteInfo) error {
		var created, expires int64
		err := r.Scan(&i.ID, &i.Level, &created, &expires)
		i.Created, i.Expires = moment(created), moment(expires)
		return err
	}, `SELECT id, level, created, expires FROM invites
		WHERE board = ? AND used_at = 0 AND cancelled_at = 0 AND expires > ? ORDER BY created, id`, v.board.id, v.now.UnixMilli())
	return out, err
}

func (v *visit) peopleSync(args boardwire.PeopleSyncArgs) (any, error) {
	for _, m := range args.People {
		if m.State != boardwire.MemberIn && m.State != boardwire.MemberRemoved {
			return nil, badRequest("A person in the list is in or removed.")
		}
		if m.State == boardwire.MemberIn && m.Person != v.board.owner && m.Level != boardwire.LevelWatches {
			return nil, badRequest("This server does not know this level.")
		}
	}
	var (
		out  boardwire.PeopleSyncReply
		stay []string
	)
	for _, m := range args.People {
		if m.Person == v.board.owner {
			continue
		}
		known, err := v.knows(m)
		if err != nil {
			return nil, err
		}
		if !known {
			out.Unknown = append(out.Unknown, m.Person)
			continue
		}
		if m.State == boardwire.MemberIn {
			stay = append(stay, m.Person)
			if err := v.letIn(m.Person, m.Level, m.Colour); err != nil {
				return nil, err
			}
			continue
		}
		if err := v.exec(`INSERT OR IGNORE INTO members(board, person, level, state, since) VALUES (?, ?, ?, ?, ?)`,
			v.board.id, m.Person, boardwire.LevelWatches, boardwire.MemberRemoved, v.now.UnixMilli()); err != nil {
			return nil, err
		}
		if err := v.putOut(m.Person); err != nil {
			return nil, err
		}
	}
	if err := v.removeOthers(stay); err != nil {
		return nil, err
	}
	if err := v.exec(`UPDATE boards SET restored = 0 WHERE id = ?`, v.board.id); err != nil {
		return nil, err
	}
	return out, v.peopleChanged()
}

func (v *visit) knows(m boardwire.Member) (bool, error) {
	if len(m.Key) > 0 {
		return v.has(`SELECT 1 FROM devices WHERE person = ? AND public_key = ?`, m.Person, m.Key)
	}
	return v.has(`SELECT 1 FROM members WHERE board = ? AND person = ?`, v.board.id, m.Person)
}

func (v *visit) removeOthers(stay []string) error {
	others, err := column[string](v.tx, `SELECT person FROM members WHERE board = ? AND state = ? AND person != ?`, v.board.id, boardwire.MemberIn, v.board.owner)
	if err != nil {
		return err
	}
	for _, person := range others {
		if slices.Contains(stay, person) {
			continue
		}
		if err := v.putOut(person); err != nil {
			return err
		}
	}
	return nil
}

func (v *visit) inviteNew(args boardwire.InviteNewArgs) (any, error) {
	if args.Level != boardwire.LevelWatches {
		return nil, badRequest("This server invites people who watch only.")
	}
	if v.board.state != boardwire.BoardHidden && v.board.state != boardwire.BoardLive {
		return nil, badRequest("This board is " + v.board.state + ".")
	}
	name, code := id.New(invitePrefix), boardwire.NewCode()
	if err := addInvite(v.tx, name, v.board.id, code, args.Level, v.now); err != nil {
		return nil, err
	}
	return boardwire.InviteNewReply{ID: name, Code: code, Expires: v.now.Add(boardwire.InviteLife).UTC()}, v.peopleChanged()
}

func (v *visit) inviteCancel(args boardwire.InviteCancelArgs) (any, error) {
	var used bool
	err := v.row(`SELECT used_at != 0 FROM invites WHERE id = ? AND board = ?`, args.Invite, v.board.id).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, refuse(boardwire.CodeNotFound, "There is no such invitation.")
	}
	if err != nil {
		return nil, err
	}
	if used {
		return nil, refuse(boardwire.CodeLinkUsed, "This invitation was already used.")
	}
	if err := v.exec(`UPDATE invites SET cancelled_at = ? WHERE id = ? AND cancelled_at = 0`, v.now.UnixMilli(), args.Invite); err != nil {
		return nil, err
	}
	return nil, v.peopleChanged()
}

func (v *visit) joinConfirm(args boardwire.JoinAnswerArgs) (any, error) {
	var (
		person, level, state string
		key                  []byte
	)
	err := v.row(`SELECT j.person, j.level, j.state, d.public_key FROM joins j JOIN devices d ON d.id = j.device
		WHERE j.id = ? AND j.board = ?`, args.Join, v.board.id).Scan(&person, &level, &state, &key)
	if errors.Is(err, sql.ErrNoRows) || err == nil && state != joinWaits && state != joinLetIn {
		return nil, joinClosed()
	}
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(key, args.Key) {
		return nil, badRequest("This is not the key of the device that waits.")
	}
	if state == joinLetIn {
		return nil, nil
	}
	if err := v.letIn(person, level, args.Colour); err != nil {
		return nil, err
	}
	return nil, v.peopleChanged()
}

func (v *visit) joinRefuse(args boardwire.JoinAnswerArgs) (any, error) {
	var person, state string
	err := v.row(`SELECT person, state FROM joins WHERE id = ? AND board = ?`, args.Join, v.board.id).Scan(&person, &state)
	if errors.Is(err, sql.ErrNoRows) || err == nil && state == joinLetIn {
		return nil, joinClosed()
	}
	if err != nil || state != joinWaits {
		return nil, err
	}
	if err := v.putOut(person); err != nil {
		return nil, err
	}
	return nil, v.peopleChanged()
}

func (v *visit) personSet(args boardwire.PersonSetArgs) (any, error) {
	if args.Level != boardwire.LevelWatches {
		return nil, badRequest("This server does not know this level.")
	}
	state, err := v.member(args.Person)
	if err != nil {
		return nil, err
	}
	if state != boardwire.MemberIn {
		return nil, notAMember()
	}
	if err := v.letIn(args.Person, args.Level, args.Colour); err != nil {
		return nil, err
	}
	return nil, v.peopleChanged()
}

func (v *visit) personRemove(args boardwire.PersonRemoveArgs) (any, error) {
	if _, err := v.member(args.Person); err != nil {
		return nil, err
	}
	if err := v.putOut(args.Person); err != nil {
		return nil, err
	}
	return nil, v.peopleChanged()
}

func (v *visit) member(person string) (string, error) {
	if person == v.board.owner {
		return "", badRequest("The owner of the board stays on it.")
	}
	var state string
	err := v.row(`SELECT state FROM members WHERE board = ? AND person = ?`, v.board.id, person).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", notAMember()
	}
	return state, err
}

func (v *visit) letIn(person, level, colour string) error {
	if err := v.exec(`UPDATE joins SET state = ? WHERE board = ? AND person = ? AND state = ?`, joinLetIn, v.board.id, person, joinWaits); err != nil {
		return err
	}
	return v.exec(`INSERT INTO members(board, person, level, state, colour, since) VALUES (?1, ?2, ?3, ?4, ?5, ?6)
		ON CONFLICT DO UPDATE SET level = ?3, state = ?4, colour = CASE ?5 WHEN '' THEN colour ELSE ?5 END, since = CASE state WHEN ?4 THEN since ELSE ?6 END`,
		v.board.id, person, level, boardwire.MemberIn, tag(colour), v.now.UnixMilli())
}

func (v *visit) putOut(person string) error {
	v.dropped = append(v.dropped, person)
	return closeSeat(v.tx, v.board.id, person, joinRefused)
}

func (v *visit) peopleChanged() error {
	v.wake = true
	return v.exec(`UPDATE boards SET people_no = people_no + 1 WHERE id = ?`, v.board.id)
}

func checkTries(t *tx, address string, now time.Time) error {
	var n int
	err := t.row(`SELECT n FROM tries WHERE address = ? AND hour = ?`, address, hourOf(now)).Scan(&n)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if n >= triesAnHour {
		return refuse(boardwire.CodeTooManyTries, "Too many wrong links from this address. Try again in an hour.")
	}
	return nil
}

func findInvite(t *tx, address string, args boardwire.JoinArgs, now time.Time) (*invite, error) {
	if err := checkTries(t, address, now); err != nil {
		return nil, err
	}
	var i invite
	err := t.row(`SELECT id, board, level, expires, used_at != 0, cancelled_at != 0 FROM invites WHERE code_hash = ? AND (board = '') = ?`, hashText(args.Code), args.Host).
		Scan(&i.id, &i.board, &i.level, &i.expires, &i.used, &i.cancelled)
	if errors.Is(err, sql.ErrNoRows) {
		if err := t.exec(`INSERT INTO tries(address, hour, n) VALUES (?, ?, 1) ON CONFLICT DO UPDATE SET n = n + 1`, address, hourOf(now)); err != nil {
			return nil, err
		}
		return nil, refuse(boardwire.CodeNotFound, "The server does not know this link. Copy the whole link again.")
	}
	if err != nil {
		return nil, err
	}
	switch {
	case i.cancelled:
		return nil, refuse(boardwire.CodeLinkCancelled, "This link was cancelled. Ask for a new one.")
	case i.used:
		return nil, refuse(boardwire.CodeLinkUsed, "This link was already used. Ask for a new one.")
	case i.expires <= now.UnixMilli():
		ended := moment(i.expires)
		return nil, &boardwire.Error{Code: boardwire.CodeLinkExpired, Message: "This link is too old: it works for 24 hours. Ask for a new one.", At: &ended}
	}
	return &i, nil
}

func useInvite(t *tx, inv *invite, token string, args boardwire.JoinArgs, now time.Time) (*boardwire.JoinReply, error) {
	out, err := joinAs(t, token, args, now)
	if err != nil {
		return nil, err
	}
	if err := t.exec(`UPDATE invites SET used_at = ? WHERE id = ?`, now.UnixMilli(), inv.id); err != nil {
		return nil, err
	}
	if args.Host {
		return out, t.exec(`UPDATE people SET host = 1 WHERE id = ?`, out.Person)
	}
	on, err := t.has(`SELECT 1 FROM members WHERE board = ? AND person = ? AND state != ?`, inv.board, out.Person, boardwire.MemberRemoved)
	if err != nil {
		return nil, err
	}
	if on {
		return nil, badRequest("You are already on this board, or you wait for it.")
	}
	out.Board, out.Join, out.Level = inv.board, id.New(joinPrefix), inv.level
	if err := t.exec(`INSERT INTO joins(id, board, person, device, level, created, state) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		out.Join, inv.board, out.Person, out.Device, inv.level, now.UnixMilli(), joinWaits); err != nil {
		return nil, err
	}
	if err := t.exec(`INSERT OR REPLACE INTO members(board, person, level, state, since) VALUES (?, ?, ?, ?, ?)`,
		inv.board, out.Person, inv.level, boardwire.MemberWaiting, now.UnixMilli()); err != nil {
		return nil, err
	}
	return out, t.exec(`UPDATE boards SET people_no = people_no + 1 WHERE id = ?`, inv.board)
}

func joinAs(t *tx, token string, args boardwire.JoinArgs, now time.Time) (*boardwire.JoinReply, error) {
	if token != "" {
		who, err := findCaller(t, token)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(who.key, args.Key) {
			return nil, badRequest("This is not the key of this device.")
		}
		return &boardwire.JoinReply{Token: token, Person: who.person, Device: who.device}, nil
	}
	out := &boardwire.JoinReply{Token: newToken(), Person: id.New(personPrefix), Device: id.New(devicePrefix)}
	if err := t.exec(`INSERT INTO people(id, name) VALUES (?, ?)`, out.Person, args.Name); err != nil {
		return nil, err
	}
	return out, addDevice(t, out.Device, out.Person, out.Token, args.Key, args.Kind, args.Device, now)
}

func addDevice(t *tx, name, person, token string, key []byte, kind, title string, now time.Time) error {
	return t.exec(`INSERT INTO devices(id, person, token_hash, public_key, kind, name, created) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		name, person, hashText(token), key, kind, title, now.UnixMilli())
}

func addInvite(t *tx, name, board, code, level string, now time.Time) error {
	return t.exec(`INSERT INTO invites(id, board, code_hash, level, created, expires) VALUES (?, ?, ?, ?, ?, ?)`,
		name, board, hashText(code), level, now.UnixMilli(), now.Add(boardwire.InviteLife).UnixMilli())
}

func closeSeat(t *tx, board, person, join string) error {
	if err := t.exec(`UPDATE joins SET state = ? WHERE board = ? AND person = ? AND state = ?`, join, board, person, joinWaits); err != nil {
		return err
	}
	if err := t.exec(`UPDATE members SET state = ? WHERE board = ? AND person = ?`, boardwire.MemberRemoved, board, person); err != nil {
		return err
	}
	if join != joinGone {
		return nil
	}
	return t.exec(`UPDATE boards SET people_no = people_no + 1 WHERE id = ?`, board)
}

func memberships(t *tx, person string) ([]boardwire.Membership, error) {
	return each(t, func(r *sql.Rows, m *boardwire.Membership) error {
		var restored bool
		err := r.Scan(&m.Board, &m.Level, &m.State, &restored)
		if restored && m.Level != boardwire.LevelOwner && m.State == boardwire.MemberIn {
			m.State = boardwire.MemberWaiting
		}
		return err
	}, `SELECT m.board, m.level, m.state, b.restored FROM members m JOIN boards b ON b.id = m.board WHERE m.person = ? ORDER BY m.since, m.board`, person)
}

func visible(t *tx, person string) ([]seat, error) {
	return each(t, func(r *sql.Rows, s *seat) error { return r.Scan(append(s.columns(), &s.level)...) },
		`SELECT `+boardColumns+`, m.level FROM members m JOIN boards b ON b.id = m.board
		WHERE m.person = ? AND m.state = ? AND (b.owner = m.person OR b.restored = 0 AND b.state != ?) ORDER BY m.since, b.id`,
		person, boardwire.MemberIn, boardwire.BoardHidden)
}

func joinClosed() error {
	return refuse(boardwire.CodeNotFound, "This request is closed.")
}

func notAMember() error {
	return refuse(boardwire.CodeNotFound, "This person is not on the board.")
}

func newToken() string {
	b := make([]byte, tokenBytes)
	_, _ = rand.Read(b)
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(b)
}

func hourOf(now time.Time) int64 { return now.Unix() / 3600 }

func tag(colour string) string {
	return boardwire.CleanName(colour)
}

func scanBoardSize(r *sql.Rows, b *BoardSize) error {
	var seen int64
	err := r.Scan(&b.ID, &b.State, &b.Restored, &b.Owner, &seen, &b.Records, &b.Bytes)
	b.LastSeen = moment(seen)
	return err
}

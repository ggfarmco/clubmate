package boardserver

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"clubmate/pkg/boardwire"
)

type right int

const (
	deviceAny right = iota + 1
	confirmed
	host
	watches
	engine
	ownerDevice
)

type action func(*visit) (any, error)

type method struct {
	right        right
	reads        bool
	whenRestored bool
	parse        func(json.RawMessage) (action, error)
}

var methods = map[string]method{
	boardwire.MethodMe:     {right: deviceAny, reads: true, parse: plain((*visit).me)},
	boardwire.MethodLeave:  {right: deviceAny, parse: plain((*visit).leave)},
	boardwire.MethodBoards: {right: confirmed, reads: true, parse: plain((*visit).boards)},

	boardwire.MethodChanges: {right: watches, reads: true, parse: with((*visit).changes)},

	boardwire.MethodConnect:      {right: engine, whenRestored: true, parse: onEngine(engineNumber, (*visit).connect)},
	boardwire.MethodPublish:      {right: engine, parse: parsePublish},
	boardwire.MethodManifest:     {right: engine, reads: true, parse: onEngine(engineNumber, (*visit).manifest)},
	boardwire.MethodPeople:       {right: engine, reads: true, parse: onEngine(engineNumber, (*visit).people)},
	boardwire.MethodPeopleSync:   {right: engine, whenRestored: true, parse: onEngine(func(a boardwire.PeopleSyncArgs) int64 { return a.Engine }, (*visit).peopleSync)},
	boardwire.MethodPing:         {right: engine, parse: onEngine(engineNumber, (*visit).ping)},
	boardwire.MethodBlobsHave:    {right: engine, reads: true, parse: onEngine(func(a boardwire.BlobsHaveArgs) int64 { return a.Engine }, (*visit).blobsHave)},
	boardwire.MethodBoardOpen:    {right: engine, parse: onEngine(engineNumber, (*visit).boardOpen)},
	boardwire.MethodBoardClose:   {right: engine, parse: onEngine(engineNumber, (*visit).boardClose)},
	boardwire.MethodBoardRetire:  {right: engine, parse: onEngine(engineNumber, (*visit).boardRetire)},
	boardwire.MethodInviteNew:    {right: engine, parse: onEngine(func(a boardwire.InviteNewArgs) int64 { return a.Engine }, (*visit).inviteNew)},
	boardwire.MethodInviteCancel: {right: engine, parse: onEngine(func(a boardwire.InviteCancelArgs) int64 { return a.Engine }, (*visit).inviteCancel)},
	boardwire.MethodJoinConfirm:  {right: engine, parse: onEngine(func(a boardwire.JoinAnswerArgs) int64 { return a.Engine }, (*visit).joinConfirm)},
	boardwire.MethodJoinRefuse:   {right: engine, parse: onEngine(func(a boardwire.JoinAnswerArgs) int64 { return a.Engine }, (*visit).joinRefuse)},
	boardwire.MethodPersonSet:    {right: engine, parse: onEngine(func(a boardwire.PersonSetArgs) int64 { return a.Engine }, (*visit).personSet)},
	boardwire.MethodPersonRemove: {right: engine, parse: onEngine(func(a boardwire.PersonRemoveArgs) int64 { return a.Engine }, (*visit).personRemove)},

	boardwire.MethodEngineTake:  {right: ownerDevice, whenRestored: true, parse: plain((*visit).engineTake)},
	boardwire.MethodBoardCreate: {right: host, parse: plain((*visit).boardCreate)},
}

type caller struct {
	person string
	name   string
	host   bool
	device string
	kind   string
	title  string
	key    []byte
}

type board struct {
	id           string
	state        string
	stateAt      int64
	restored     bool
	owner        string
	engineNo     int64
	engineDevice string
	rev          boardwire.Revision
	seq          int64
	floor        int64
	peopleNo     int64
	seenAt       int64
}

type visit struct {
	*tx
	now   time.Time
	who   caller
	board *board
	named string
	level string

	wake    bool
	dropped []string
	gone    []string
	wiped   bool
}

func allow(t *tx, now time.Time, token string, m method, name string) (*visit, error) {
	who, err := findCaller(t, token)
	if err != nil {
		return nil, err
	}
	v := &visit{tx: t, now: now, who: who, named: name}
	switch m.right {
	case deviceAny:
		return v, nil
	case confirmed:
		return v, v.needConfirmed()
	}
	if v.board, err = findBoard(t, name); err != nil {
		return nil, err
	}
	if m.right == host {
		if !who.host {
			return nil, noAccess()
		}
		return v, nil
	}
	if v.board == nil {
		return nil, noAccess()
	}
	if v.board.owner == who.person {
		v.level = boardwire.LevelOwner
		return v, v.needEngine(m)
	}
	if m.right != watches || v.board.restored || v.board.state == boardwire.BoardHidden {
		return nil, noAccess()
	}
	err = t.row(`SELECT level FROM members WHERE board = ? AND person = ? AND state = ?`, name, who.person, boardwire.MemberIn).Scan(&v.level)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, noAccess()
	}
	return v, err
}

func (v *visit) needConfirmed() error {
	if v.who.host {
		return nil
	}
	in, err := v.has(`SELECT 1 FROM members m JOIN boards b ON b.id = m.board
		WHERE m.person = ? AND m.state = ? AND (b.restored = 0 OR b.owner = m.person)`, v.who.person, boardwire.MemberIn)
	if err == nil && !in {
		return noAccess()
	}
	return err
}

func (v *visit) needEngine(m method) error {
	if m.right != ownerDevice && v.who.device != v.board.engineDevice {
		return engineMoved()
	}
	if v.board.restored && !m.whenRestored {
		return &boardwire.Error{Code: boardwire.CodeStaleStorage, Message: "The server came back from a backup. Connect again and send the list of people.", Revision: &v.board.rev}
	}
	return nil
}

func plain(run func(*visit) (any, error)) func(json.RawMessage) (action, error) {
	return func(json.RawMessage) (action, error) { return run, nil }
}

func with[A any](run func(*visit, A) (any, error)) func(json.RawMessage) (action, error) {
	return func(raw json.RawMessage) (action, error) {
		args, err := decodeArgs[A](raw)
		if err != nil {
			return nil, err
		}
		return func(v *visit) (any, error) { return run(v, args) }, nil
	}
}

func onEngine[A any](number func(A) int64, run func(*visit, A) (any, error)) func(json.RawMessage) (action, error) {
	return with(func(v *visit, args A) (any, error) {
		if number(args) != v.board.engineNo {
			return nil, engineMoved()
		}
		return run(v, args)
	})
}

func engineNumber(a boardwire.EngineArgs) int64 { return a.Engine }

func decodeArgs[A any](raw json.RawMessage) (A, error) {
	var args A
	if len(raw) == 0 {
		return args, nil
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return args, badRequest("The arguments of this call are not valid.")
	}
	return args, nil
}

func findCaller(t *tx, token string) (caller, error) {
	var c caller
	if token == "" {
		return c, noAccess()
	}
	err := t.row(`SELECT p.id, p.name, p.host, d.id, d.kind, d.name, d.public_key
		FROM devices d JOIN people p ON p.id = d.person WHERE d.token_hash = ?`, hashText(token)).
		Scan(&c.person, &c.name, &c.host, &c.device, &c.kind, &c.title, &c.key)
	if errors.Is(err, sql.ErrNoRows) {
		return c, noAccess()
	}
	return c, err
}

const boardColumns = `b.id, b.state, b.state_at, b.restored, b.owner, b.engine_no, b.engine_device, b.rev_n, b.rev_id, b.seq, b.seq_floor, b.people_no, b.seen_at`

func findBoard(t *tx, name string) (*board, error) {
	var b board
	err := t.row(`SELECT `+boardColumns+` FROM boards b WHERE b.id = ?`, name).Scan(b.columns()...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &b, err
}

func (b *board) columns() []any {
	return []any{&b.id, &b.state, &b.stateAt, &b.restored, &b.owner, &b.engineNo, &b.engineDevice, &b.rev.N, &b.rev.ID, &b.seq, &b.floor, &b.peopleNo, &b.seenAt}
}

func refuse(code, message string) *boardwire.Error {
	return &boardwire.Error{Code: code, Message: message}
}

func noAccess() error {
	return refuse(boardwire.CodeNoAccess, "You have no access here.")
}

func engineMoved() error {
	return refuse(boardwire.CodeEngineMoved, "This board runs on another Mac now.")
}

func badRequest(message string) error {
	return refuse(boardwire.CodeBadRequest, message)
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func moment(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

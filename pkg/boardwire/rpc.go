package boardwire

import (
	"encoding/json"
	"time"
)

const (
	Protocol    = 1
	MinProtocol = 1

	ProtocolHeader = "Clubmate-Protocol"

	MaxRequest = 1 << 20
	MaxPublish = 8 << 20
	MaxBlob    = 10 << 20
	InviteLife = 24 * time.Hour
)

const (
	PathHello  = "/v1/hello"
	PathJoin   = "/v1/join"
	PathRPC    = "/v1/rpc"
	PathEvents = "/v1/events"
	PathBlobs  = "/v1/blobs/"
)

const (
	MethodMe           = "me"
	MethodLeave        = "leave"
	MethodBoards       = "boards"
	MethodChanges      = "changes"
	MethodConnect      = "connect"
	MethodPublish      = "publish"
	MethodManifest     = "manifest"
	MethodPeople       = "people"
	MethodPeopleSync   = "people.sync"
	MethodPing         = "ping"
	MethodBlobsHave    = "blobs.have"
	MethodBoardCreate  = "board.create"
	MethodBoardOpen    = "board.open"
	MethodBoardClose   = "board.close"
	MethodBoardRetire  = "board.retire"
	MethodInviteNew    = "invite.new"
	MethodInviteCancel = "invite.cancel"
	MethodJoinConfirm  = "join.confirm"
	MethodJoinRefuse   = "join.refuse"
	MethodPersonSet    = "person.set"
	MethodPersonRemove = "person.remove"
	MethodEngineTake   = "engine.take"
)

const (
	CodeBadRequest    = "bad_request"
	CodeNoAccess      = "no_access"
	CodeNotFound      = "not_found"
	CodeLinkUsed      = "link_used"
	CodeLinkExpired   = "link_expired"
	CodeLinkCancelled = "link_cancelled"
	CodeTooManyTries  = "too_many_tries"
	CodeStaleStorage  = "stale_storage"
	CodeEngineMoved   = "engine_moved"
	CodeTooOldClient  = "too_old_client"
	CodeTooOldServer  = "too_old_server"
	CodeServerFull    = "server_full"
	CodeServerError   = "server_error"
)

const (
	LevelOwner        = "owner"
	LevelParticipates = "participates"
	LevelWatches      = "watches"

	MemberWaiting = "waiting"
	MemberIn      = "in"
	MemberRemoved = "removed"

	BoardHidden    = "hidden"
	BoardLive      = "live"
	BoardReturning = "returning"
	BoardRetired   = "retired"

	DeviceMac   = "mac"
	DevicePhone = "phone"
)

type Error struct {
	Code     string     `json:"code"`
	Message  string     `json:"message"`
	Missing  []string   `json:"missing,omitempty"`
	Revision *Revision  `json:"revision,omitempty"`
	At       *time.Time `json:"at,omitempty"`
}

func (e *Error) Error() string { return e.Message }

func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

type Call struct {
	Method string          `json:"method"`
	Board  string          `json:"board,omitempty"`
	Args   json.RawMessage `json:"args,omitempty"`
}

type Reply struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

type Hello struct {
	Protocol int    `json:"protocol"`
	Min      int    `json:"min"`
	Version  string `json:"version,omitempty"`
}

type JoinArgs struct {
	Code   string `json:"code"`
	Host   bool   `json:"host,omitempty"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Device string `json:"device"`
	Key    []byte `json:"key"`
}

type JoinReply struct {
	Token  string `json:"token"`
	Person string `json:"person"`
	Device string `json:"device"`
	Board  string `json:"board,omitempty"`
	Join   string `json:"join,omitempty"`
	Level  string `json:"level,omitempty"`
}

type MeReply struct {
	Person string       `json:"person"`
	Name   string       `json:"name"`
	Device string       `json:"device"`
	Host   bool         `json:"host,omitempty"`
	Boards []Membership `json:"boards,omitempty"`
}

type Membership struct {
	Board string `json:"board"`
	Level string `json:"level"`
	State string `json:"state"`
}

type BoardsReply struct {
	Boards []BoardInfo `json:"boards"`
}

type BoardInfo struct {
	Board    string    `json:"board"`
	State    string    `json:"state"`
	Level    string    `json:"level"`
	Seq      int64     `json:"seq"`
	LastSeen time.Time `json:"lastSeen,omitzero"`
}

type ChangesArgs struct {
	Since int64 `json:"since"`
}

type ChangesReply struct {
	Seq      int64     `json:"seq"`
	Reset    bool      `json:"reset,omitempty"`
	More     bool      `json:"more,omitempty"`
	State    string    `json:"state"`
	StateAt  time.Time `json:"stateAt,omitzero"`
	Level    string    `json:"level,omitempty"`
	LastSeen time.Time `json:"lastSeen,omitzero"`
	Now      time.Time `json:"now"`
	Put      []Record  `json:"put,omitempty"`
	Delete   []string  `json:"delete,omitempty"`
}

type EngineArgs struct {
	Engine int64 `json:"engine"`
}

type CreateReply struct {
	Engine int64 `json:"engine"`
}

type ConnectReply struct {
	State    string   `json:"state"`
	Restored bool     `json:"restored,omitempty"`
	Revision Revision `json:"revision"`
}

type PublishArgs struct {
	Engine  int64    `json:"engine"`
	Follows Revision `json:"follows"`
	Batch   Revision `json:"batch"`
	Put     []Record `json:"put,omitempty"`
	Delete  []string `json:"delete,omitempty"`
}

type PublishReply struct {
	Revision Revision `json:"revision"`
	Seq      int64    `json:"seq"`
}

type ManifestReply struct {
	Revision Revision          `json:"revision"`
	Records  map[string]string `json:"records"`
}

type BlobsHaveArgs struct {
	Engine int64    `json:"engine"`
	Hashes []string `json:"hashes"`
}

type BlobsHaveReply struct {
	Missing []string `json:"missing,omitempty"`
}

type PeopleReply struct {
	People  []Member     `json:"people,omitempty"`
	Joins   []Join       `json:"joins,omitempty"`
	Invites []InviteInfo `json:"invites,omitempty"`
	Now     time.Time    `json:"now"`
}

type Member struct {
	Person string    `json:"person"`
	Name   string    `json:"name"`
	Colour string    `json:"colour,omitempty"`
	Level  string    `json:"level"`
	State  string    `json:"state"`
	Kind   string    `json:"kind,omitempty"`
	Device string    `json:"device,omitempty"`
	Key    []byte    `json:"key,omitempty"`
	Since  time.Time `json:"since,omitzero"`
}

type Join struct {
	ID      string    `json:"id"`
	Person  string    `json:"person"`
	Name    string    `json:"name"`
	Level   string    `json:"level"`
	Kind    string    `json:"kind"`
	Device  string    `json:"device"`
	Key     []byte    `json:"key"`
	Created time.Time `json:"created"`
}

type InviteInfo struct {
	ID      string    `json:"id"`
	Level   string    `json:"level"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

type InviteNewArgs struct {
	Engine int64  `json:"engine"`
	Level  string `json:"level"`
}

type InviteNewReply struct {
	ID      string    `json:"id"`
	Code    string    `json:"code"`
	Expires time.Time `json:"expires"`
}

type InviteCancelArgs struct {
	Engine int64  `json:"engine"`
	Invite string `json:"invite"`
}

type JoinAnswerArgs struct {
	Engine int64  `json:"engine"`
	Join   string `json:"join"`
	Key    []byte `json:"key,omitempty"`
	Colour string `json:"colour,omitempty"`
}

type PersonSetArgs struct {
	Engine int64  `json:"engine"`
	Person string `json:"person"`
	Level  string `json:"level"`
	Colour string `json:"colour,omitempty"`
}

type PersonRemoveArgs struct {
	Engine int64  `json:"engine"`
	Person string `json:"person"`
}

type PeopleSyncArgs struct {
	Engine int64    `json:"engine"`
	People []Member `json:"people"`
}

type PeopleSyncReply struct {
	Unknown []string `json:"unknown,omitempty"`
}

type EngineTakeReply struct {
	Engine   int64    `json:"engine"`
	Device   string   `json:"device"`
	Token    string   `json:"token"`
	Revision Revision `json:"revision"`
	State    string   `json:"state"`
}

type Event struct {
	Board  string `json:"board"`
	Seq    int64  `json:"seq"`
	People int64  `json:"people,omitempty"`
}

package contract

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"
)

const (
	TopicPeopleChanged = "people.changed"

	MethodPeopleList    = "people.list"
	MethodPeopleSet     = "people.set"
	MethodPeopleGrant   = "people.grant"
	MethodPeopleRemove  = "people.remove"
	MethodPeopleDevices = "people.devices"
	MethodAccessRecheck = "access.recheck"

	MethodInviteList    = "people.invites"
	MethodInviteMake    = "people.invite"
	MethodInviteRevoke  = "people.invite-revoke"
	MethodInviteLook    = "people.invite-look"
	MethodInviteJoin    = "people.invite-join"
	MethodRequestStatus = "people.request-status"
	MethodRequestAnswer = "people.request-answer"

	PersonActive  = "active"
	PersonRemoved = "removed"

	PresetObserver    = "observer"
	PresetParticipant = "participant"
	PresetDeveloper   = "developer"

	InviteOpen    = "open"
	InviteUsed    = "used"
	InviteRevoked = "revoked"

	RequestWaiting = "waiting"
	RequestAllowed = "allowed"
	RequestRefused = "refused"
)

// Why an invitation is refused. The device that tried it gets the word as the reason of the error.
const (
	RefusedUsed    = "used"
	RefusedExpired = "expired"
	RefusedRevoked = "revoked"
	RefusedCode    = "bad-code"
	// RefusedDevice is for a device that belongs to somebody else here, or came back with other keys.
	RefusedDevice = "device"
)

// Preset names a set of rights: those across the workspace and those on its boards.
type Preset struct {
	Name   string
	Rights []string
	Board  []string
}

var presets = []Preset{
	{Name: PresetObserver, Board: []string{RightBoardWatch}},
	{Name: PresetParticipant, Board: []string{RightBoardWatch, RightBoardAct}},
	{Name: PresetDeveloper, Rights: []string{RightWorkSee, RightAgentPrompt, RightLand}, Board: []string{RightBoardWatch, RightBoardAct, RightBoardBuild}},
}

// Presets are the ready sets of rights, the smallest first.
func Presets() []Preset {
	out := make([]Preset, 0, len(presets))
	for _, p := range presets {
		out = append(out, Preset{Name: p.Name, Rights: slices.Clone(p.Rights), Board: slices.Clone(p.Board)})
	}
	return out
}

// WithRole gives the access with what a role of a board needs there: the rights of a Participant on that board. Nothing else changes.
func (g Grant) WithRole(board string) Grant {
	now := g.Boards.On(board)
	next := slices.Clone(now)
	for _, p := range presets {
		if p.Name != PresetParticipant {
			continue
		}
		for _, right := range p.Board {
			if !slices.Contains(next, right) {
				next = append(next, right)
			}
		}
	}
	if len(next) == len(now) {
		return g
	}
	g.Boards.Of = maps.Clone(g.Boards.Of)
	if g.Boards.Of == nil {
		g.Boards.Of = map[string][]string{}
	}
	g.Boards.Of[board] = next
	return g
}

// Person is a person whom the owner let in. The owner has no such record. Rev grows with each change.
type Person struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle"`
	Colour string `json:"colour,omitempty"`
	About  string `json:"about,omitempty"`
	State  string `json:"state"`
	Rev    int64  `json:"rev,omitempty"`
}

// Boards holds the rights on the boards of a workspace. All counts for each board that Of does not name, also for a board made later.
type Boards struct {
	All []string            `json:"all,omitempty"`
	Of  map[string][]string `json:"of,omitempty"`
}

// On gives the rights on one board. A board with no id has none.
func (b Boards) On(board string) []string {
	if board == "" {
		return nil
	}
	if own, named := b.Of[board]; named {
		return own
	}
	return b.All
}

// Open leaves out each named board without a right: a person who has no access there does not learn that it exists.
func (b Boards) Open() Boards {
	b.Of = maps.Clone(b.Of)
	maps.DeleteFunc(b.Of, func(_ string, rights []string) bool { return len(rights) == 0 })
	return b
}

// Somewhere reports whether the right counts on at least one board.
func (b Boards) Somewhere(right string) bool {
	if slices.Contains(b.All, right) {
		return true
	}
	for _, own := range b.Of {
		if slices.Contains(own, right) {
			return true
		}
	}
	return false
}

// Everywhere reports whether the right counts on every board, also on one made later.
func (b Boards) Everywhere(right string) bool {
	if !slices.Contains(b.All, right) {
		return false
	}
	for _, own := range b.Of {
		if !slices.Contains(own, right) {
			return false
		}
	}
	return true
}

// Grant is the access of one person to one workspace. Rev grows with each change.
type Grant struct {
	Person    string   `json:"person"`
	Workspace string   `json:"workspace"`
	Preset    string   `json:"preset"`
	Rights    []string `json:"rights"`
	Boards    Boards   `json:"boards"`
	Rev       int64    `json:"rev"`
	// Joined is the Rev with which this access began. It stays when the rights change, and a person who comes back gets another one.
	// Only the core sets it. 0 is an access from before the field.
	Joined int64 `json:"joined,omitempty"`
}

// Gives reports whether a person with this access may change the access of another one from now to next. What the other one has
// already is not given again. Only the owner, who has no Grant, makes an admin.
func (g Grant) Gives(now, next Grant) bool {
	rights := added(now.Rights, next.Rights)
	if slices.Contains(rights, RightAdmin) || !within(rights, g.Rights) || !within(added(now.Boards.All, next.Boards.All), g.Boards.All) {
		return false
	}
	// A board that none of the three names has the rights of All, so All is compared too.
	for _, named := range []Boards{g.Boards, now.Boards, next.Boards} {
		for board := range named.Of {
			if !within(added(now.Boards.On(board), next.Boards.On(board)), g.Boards.On(board)) {
				return false
			}
		}
	}
	return true
}

func added(now, next []string) []string {
	return slices.DeleteFunc(slices.Clone(next), func(right string) bool { return slices.Contains(now, right) })
}

func within(rights, own []string) bool {
	return !slices.ContainsFunc(rights, func(right string) bool { return !slices.Contains(own, right) })
}

// Invite lets one device ask for access. For has an id when the person is known here already.
type Invite struct {
	ID        string    `json:"id"`
	For       Person    `json:"for"`
	Access    Grant     `json:"access"`
	CodeHash  string    `json:"codeHash,omitempty"`
	State     string    `json:"state"`
	By        string    `json:"by"`
	At        time.Time `json:"at"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// JoinRequest is a device that used an invitation and waits for the owner. It holds hashes, never the token or the ticket.
type JoinRequest struct {
	ID         string    `json:"id"`
	Invite     string    `json:"invite"`
	Operation  string    `json:"operation"`
	Device     string    `json:"device"`
	DeviceName string    `json:"deviceName"`
	Model      string    `json:"model,omitempty"`
	PublicKey  []byte    `json:"publicKey"`
	TokenHash  string    `json:"tokenHash"`
	TicketHash string    `json:"ticketHash"`
	State      string    `json:"state"`
	At         time.Time `json:"at"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

// WaitingRequest is a request to join as the page of people shows it. Seen comes back with the answer.
type WaitingRequest struct {
	Request JoinRequest `json:"request"`
	Person  Person      `json:"person"`
	Access  Grant       `json:"access"`
	Seen    string      `json:"seen"`
}

// JoinAnswer is what an answer to a request wrote. A refusal has the request alone.
type JoinAnswer struct {
	Request JoinRequest    `json:"request"`
	Person  Person         `json:"person"`
	Access  Grant          `json:"access"`
	Device  *DeviceBinding `json:"device,omitempty"`
}

// JoinState is a request as the plugin remote knows it. Device is the pairing that the request led to, while it lives.
type JoinState struct {
	Request   JoinRequest    `json:"request"`
	Workspace string         `json:"workspace"`
	Device    *DeviceBinding `json:"device,omitempty"`
}

// InviteShown is what an invitation says to the device that holds its code, before anything is asked.
type InviteShown struct {
	From          string    `json:"from"`
	For           Person    `json:"for"`
	Workspace     string    `json:"workspace"`
	WorkspaceName string    `json:"workspaceName"`
	Access        Grant     `json:"access"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

// InviteListParams asks for all that the page of people shows of a workspace. By is the person who looks.
type InviteListParams struct {
	By        *Subject `json:"by"`
	Workspace string   `json:"workspace"`
}

// InviteList is what the page of people shows. Known are the people without access to this workspace whom the one who looks may name
// in an invitation.
type InviteList struct {
	Invites  []Invite         `json:"invites"`
	Requests []WaitingRequest `json:"requests"`
	People   []PersonAccess   `json:"people"`
	Known    []Person         `json:"known,omitempty"`
}

// PersonAccess is a person with access to a workspace. Elsewhere are the other workspaces where they have access, only
// those that the one who looks may see. Fixed is why that one may not change this access.
type PersonAccess struct {
	Person
	Access    Grant    `json:"access"`
	Elsewhere []string `json:"elsewhere,omitempty"`
	Fixed     string   `json:"fixed,omitempty"`
}

type InviteMake struct {
	PeopleAct
	Invite Invite `json:"invite"`
}

type InviteRevoke struct {
	PeopleAct
	ID string `json:"id"`
}

type InviteLook struct {
	CodeHash string `json:"codeHash"`
}

type InviteJoin struct {
	CodeHash string      `json:"codeHash"`
	Request  JoinRequest `json:"request"`
}

type RequestStatus struct {
	ID        string `json:"id"`
	PublicKey []byte `json:"publicKey"`
}

type RequestAnswer struct {
	PeopleAct
	ID    string `json:"id"`
	Allow bool   `json:"allow"`
	Seen  string `json:"seen"`
}

// Member is a person as people.list shows them for one workspace. Gone means that the person had access and lost it; the name stays for the history.
type Member struct {
	Person
	Gone   bool     `json:"gone,omitempty"`
	Rights []string `json:"rights"`
	Boards Boards   `json:"boards"`
	// Joined tells this access from an earlier one of the same person.
	Joined int64 `json:"joined,omitempty"`
}

func (m Member) SeesBoard(board string) bool {
	return !m.Gone && slices.Contains(m.Boards.On(board), RightBoardWatch)
}

func (m Member) SeesSessions() bool {
	return !m.Gone && slices.Contains(m.Rights, RightWorkSee)
}

// Others lists whom this person can ask: everybody who has access now, but not themself.
func Others(people []Member, person string) []Member {
	return slices.DeleteFunc(slices.Clone(people), func(m Member) bool { return m.Gone || m.Handle == "" || m.ID == person })
}

// Here reports whether the person still has access. The list does not name the owner.
func Here(people []Member, person string) bool {
	return person == PersonOwner || slices.ContainsFunc(people, func(m Member) bool { return m.ID == person && !m.Gone })
}

// PeopleList does not name the owner.
type PeopleList struct {
	People []Member `json:"people"`
}

// PersonRemove takes the access of a person to one workspace, or to all of them when none is named.
type PersonRemove struct {
	PeopleAct
	Person    string `json:"person"`
	Workspace string `json:"workspace,omitempty"`
}

// AccessTaken tells where the access ended. Removed means that none is left, and Devices are the bindings that went with it.
type AccessTaken struct {
	Workspaces []string `json:"workspaces"`
	Removed    bool     `json:"removed,omitempty"`
	Devices    []string `json:"devices,omitempty"`
}

// PeopleAct is the person who changes people or access, and the id of the change. A repeat of the id by the same person gets the first result.
type PeopleAct struct {
	By        *Subject `json:"by"`
	Operation string   `json:"operation"`
}

// PersonSet changes what is written about a person. Person.Rev is the one that the page showed.
type PersonSet struct {
	PeopleAct
	Person Person `json:"person"`
}

// GrantSet gives access to a workspace or changes it. Grant.Rev is the one that the page showed, 0 for new access.
// Words changes what is written about the same person in the same transaction, as PersonSet does.
type GrantSet struct {
	PeopleAct
	Grant Grant   `json:"grant"`
	Words *Person `json:"words,omitempty"`
}

// BoardAccess asks for View cards and Post and decide on one board for a person who has access to its workspace.
// The Factory sends it when a role of the board goes to them. The person of the call gives the access.
type BoardAccess struct {
	Person string `json:"person"`
	Board  string `json:"board"`
}

// PeopleChanged goes out after the change is stored. No workspace means that the list of each may differ.
type PeopleChanged struct {
	Workspaces []string `json:"workspaces,omitempty"`
	Person     string   `json:"person,omitempty"`
}

// QuestionFrom is who asked: a person, or the session of an agent.
type QuestionFrom struct {
	Person  string `json:"person,omitempty"`
	Session string `json:"session,omitempty"`
}

// QuestionAbout is the place of a question.
type QuestionAbout struct {
	Card    string `json:"card,omitempty"`
	Session string `json:"session,omitempty"`
	Doc     string `json:"doc,omitempty"`
	// Thread is a conversation about a document. Such a question holds no words: the thread gives them to who may read it.
	Thread string `json:"thread,omitempty"`
	// Message is the one of the thread that asks.
	Message string `json:"message,omitempty"`
}

// Question is a question to one person. The answer is advice and approves nothing.
type Question struct {
	ID        string        `json:"id"`
	Workspace string        `json:"workspace"`
	From      QuestionFrom  `json:"from"`
	To        string        `json:"to"`
	About     QuestionAbout `json:"about"`
	Quote     string        `json:"quote,omitempty"`
	Doc       string        `json:"doc,omitempty"`
	Text      string        `json:"text"`
	State     string        `json:"state"`
	Answer    string        `json:"answer,omitempty"`
	At        time.Time     `json:"at"`
	Notified  bool          `json:"notified,omitempty"`
	Delivered bool          `json:"delivered,omitempty"`
}

// InThread says that the question is a message of a conversation about a document. It is answered and ended there, and only the person whom it
// asks can open it.
func (q Question) InThread() bool { return q.About.Thread != "" }

// What the value of On names, and the two words that name no object.
const (
	OnCard    = "card"
	OnBoard   = "board"
	OnRequest = "request"
	OnDoc     = "doc"

	OnFilter = "filter"
	OnAll    = "all"
)

var (
	onKinds = []string{OnCard, OnBoard, OnRequest, OnDoc}

	errOn = errors.New(`on is "filter", "all" or {"card" | "board" | "request" | "doc": "<param>"}`)
)

// On says how plugin.json ties a call to a board: Param holds the id of a Kind, or Kind is OnFilter or OnAll and Param is empty.
type On struct {
	Kind  string
	Param string
}

func (o On) Named() bool {
	return o.Param != ""
}

func (o On) MarshalJSON() ([]byte, error) {
	if !o.Named() {
		return json.Marshal(o.Kind)
	}
	return json.Marshal(map[string]string{o.Kind: o.Param})
}

func (o *On) UnmarshalJSON(raw []byte) error {
	var word string
	if json.Unmarshal(raw, &word) == nil {
		if word != OnFilter && word != OnAll {
			return errOn
		}
		*o = On{Kind: word}
		return nil
	}
	var named map[string]string
	if err := json.Unmarshal(raw, &named); err != nil || len(named) != 1 {
		return errOn
	}
	for kind, param := range named {
		if !slices.Contains(onKinds, kind) || param == "" {
			return errOn
		}
		*o = On{Kind: kind, Param: param}
	}
	return nil
}

// AccessBoards asks the Factory which boards hold the named objects. An id that it does not know gives no board.
type AccessBoards struct {
	Kind string   `json:"kind"`
	IDs  []string `json:"ids"`
}

type AccessBoardsResult struct {
	Boards []string `json:"boards"`
}

// RecheckParams asks the core to look again at the open screens of the calling plugin.
type RecheckParams struct {
	Workspace string `json:"workspace"`
}

// TeamKeyRefusal is the one text for a person who may not start agents. The action is a gerund: "Sending a message".
func TeamKeyRefusal(action string) string {
	return action + " needs the team key."
}

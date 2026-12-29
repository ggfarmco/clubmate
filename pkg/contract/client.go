package contract

import (
	"encoding/json"
	"slices"

	"clubmate/pkg/sdui"
)

const (
	ClientProtocol    = 1
	ClientProtocolMin = 1

	MethodSignIn     = "client.sign-in"
	MethodGrant      = "client.grant"
	MethodDevicePin  = "client.device.pin"
	MethodDeviceDrop = "client.device.forget"
	MethodWhere      = "client.where"
	MethodClientOpen = "client.open"
	MethodState      = "client.state"
	MethodComputer   = "core.computer"
	NotifyNav        = "nav"

	CapNav       = "nav"
	CapUIConfirm = "ui.confirm"

	TargetLocal = "local"

	PersonOwner = "owner"

	KindApp    = "app"
	KindCLI    = "cli"
	KindAgent  = "agent"
	KindPlugin = "plugin"

	RightNone        = "none"
	RightOwner       = "owner"
	RightBoardWatch  = "board.watch"
	RightBoardAct    = "board.act"
	RightBoardBuild  = "board.build"
	RightWorkSee     = "work.see"
	RightAgentPrompt = "agent.prompt"
	RightLand        = "land"
	RightAdmin       = "admin"
	// RightMember is no right that a person can get: whoever has access to something here holds it.
	RightMember = "member"

	NeedsLocal   = "local"
	NeedsTeamKey = "team-key"

	RepeatSafe  = "safe"
	RepeatKeyed = "keyed"
)

// Subject is who asks. Rights are those in the workspace of the call, Boards those on its boards.
type Subject struct {
	Person  string   `json:"person"`
	Device  string   `json:"device"`
	Local   bool     `json:"local"`
	Kind    string   `json:"kind"`
	Session string   `json:"session,omitempty"`
	Rights  []string `json:"rights"`
	Boards  Boards   `json:"boards,omitzero"`
}

// RemoteApp reports whether an app on another device initiated the call.
func (s Subject) RemoteApp() bool { return s.Kind == KindApp && !s.Local }

// MayStartAgents reports whether work of an agent may begin for this person. Without a team key that is the owner alone.
func (s Subject) MayStartAgents() bool { return s.Person == PersonOwner }

// AuthorMayStart is MayStartAgents for the author that a record keeps. A record with no author is of the owner.
func AuthorMayStart(by string) bool {
	return by == "" || Subject{Person: by}.MayStartAgents()
}

// MayOn reports whether the right counts on this board. The owner has every right on every board.
func (s Subject) MayOn(board, right string) bool {
	return s.Person == PersonOwner || slices.Contains(s.Boards.On(board), right)
}

type ClientApp struct {
	Build    string   `json:"build"`
	Protocol int      `json:"protocol"`
	Caps     []string `json:"caps"`
}

type SignInParams struct {
	App    ClientApp `json:"app"`
	Ticket string    `json:"ticket,omitempty"`
}

type Computer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CoreVersion struct {
	Version     string `json:"version"`
	Protocol    int    `json:"protocol"`
	MinProtocol int    `json:"minProtocol"`
}

type PluginState struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Page      bool   `json:"page"`
	Version   string `json:"version"`
	State     string `json:"state"`
	LastError string `json:"lastError"`
}

type SignInResult struct {
	Admission *LineAdmission `json:"admission,omitempty"`
	Computer  Computer       `json:"computer"`
	Core      CoreVersion    `json:"core"`
	Subject   Subject        `json:"subject"`
	Plugins   []PluginState  `json:"plugins"`
	Caps      []string       `json:"caps"`
}

type PluginChanged struct {
	ID        string `json:"id"`
	Running   bool   `json:"running"`
	Enabled   bool   `json:"enabled"`
	State     string `json:"state"`
	LastError string `json:"lastError"`
}

type ComputerParams struct {
	Name string `json:"name,omitempty"`
}

type GrantParams struct {
	Admission *LineAdmission `json:"admission,omitempty"`
	Device    string         `json:"device"`
	// Line is the name that the plugin gives to the line: client.state comes back to it with this name.
	Line   string `json:"line,omitempty"`
	Person string `json:"person,omitempty"`
}

type GrantResult struct {
	Ticket string `json:"ticket"`
}

type ClientStateParams struct {
	Front bool `json:"front"`
}

type ClientState struct {
	Admission *LineAdmission `json:"admission,omitempty"`
	Device    string         `json:"device"`
	Line      string         `json:"line"`
	Front     bool           `json:"front"`
}

type DeviceParams struct {
	Admission *LineAdmission `json:"admission,omitempty"`
	Device    string         `json:"device"`
}

type DeviceKey struct {
	Admission *LineAdmission `json:"admission,omitempty"`
	Device    string         `json:"device"`
	PublicKey []byte         `json:"publicKey"`
}

const (
	PinCheck       = "check"
	PinLegacyProof = "legacyProof"
)

// DevicePinParams carries hashes of the values presented on this line.
// Mode describes the attempt. Only the stored binding can authorize a pin.
type DevicePinParams struct {
	DeviceKey
	Computer   string `json:"computer"`
	Mode       string `json:"mode"`
	TokenHash  string `json:"tokenHash"`
	TicketHash string `json:"ticketHash,omitempty"`
}

type DevicePinResult struct {
	PublicKey     []byte `json:"publicKey,omitempty"`
	ProofRequired bool   `json:"proofRequired,omitempty"`
}

type WhereParams struct {
	Device string `json:"device,omitempty"`
}

type ClientScreen struct {
	Device    string      `json:"device"`
	Workspace string      `json:"workspace"`
	Route     string      `json:"route"`
	Params    sdui.Params `json:"params"`
}

type Place struct {
	Workspace string      `json:"workspace"`
	Route     string      `json:"route"`
	Params    sdui.Params `json:"params,omitempty"`
	Node      string      `json:"node,omitempty"`
}

type ClientOpenParams struct {
	Place
	Target string `json:"target,omitempty"`
}

type ClientOpenResult struct {
	Delivered bool `json:"delivered"`
	Offered   bool `json:"offered,omitempty"`
}

type (
	HaveRow    = sdui.HaveRow
	HaveList   = sdui.HaveList
	ScreenHave = sdui.ScreenHave
)

type ScreenOpen struct {
	Workspace string      `json:"workspace"`
	Route     string      `json:"route"`
	Params    sdui.Params `json:"params,omitempty"`
	Env       sdui.Env    `json:"env"`
	Caps      *sdui.Caps  `json:"caps,omitempty"`
	Presence  bool        `json:"presence"`
	Have      *ScreenHave `json:"have,omitempty"`
}

type ScreenOpened struct {
	Sub   string          `json:"sub"`
	Epoch string          `json:"epoch"`
	Rev   int64           `json:"rev"`
	Reset json.RawMessage `json:"reset,omitempty"`
	Ops   []sdui.Op       `json:"ops,omitempty"`
	Marks *sdui.Marks     `json:"marks,omitempty"`
}

type ScreenFrame struct {
	Sub   string      `json:"sub"`
	Epoch string      `json:"epoch"`
	Base  int64       `json:"base"`
	Rev   int64       `json:"rev"`
	Ops   []sdui.Op   `json:"ops,omitempty"`
	Reset bool        `json:"reset,omitempty"`
	Marks *sdui.Marks `json:"marks,omitempty"`
}

type RowsParams struct {
	Sub    string            `json:"sub"`
	List   string            `json:"list"`
	Before string            `json:"before,omitempty"`
	After  string            `json:"after,omitempty"`
	IDs    []string          `json:"ids,omitempty"`
	Have   map[string]string `json:"have,omitempty"`
	Count  int               `json:"count,omitempty"`
}

type RowsResult = sdui.RowsPage

type ReadScreen struct {
	Route  string      `json:"route"`
	Params sdui.Params `json:"params,omitempty"`
	Have   *ScreenHave `json:"have,omitempty"`
}

type ReadParams struct {
	Workspace string       `json:"workspace"`
	Env       sdui.Env     `json:"env"`
	Caps      *sdui.Caps   `json:"caps,omitempty"`
	Screens   []ReadScreen `json:"screens"`
	// By is read from the plugin voice only: the person who speaks. Any other caller reads as itself.
	By *Subject `json:"by,omitempty"`
}

type ReadAnswer struct {
	sdui.ViewAnswer
	Gone bool `json:"gone,omitempty"`
}

type ReadResult struct {
	Screens []ReadAnswer `json:"screens"`
	Next    int          `json:"next,omitempty"`
}

type ScreenAct struct {
	Workspace string          `json:"workspace"`
	Route     string          `json:"route"`
	Params    sdui.Params     `json:"params,omitempty"`
	Node      string          `json:"node"`
	Action    string          `json:"action"`
	Item      string          `json:"item,omitempty"`
	Value     json.RawMessage `json:"value,omitempty"`
	State     json.RawMessage `json:"state,omitempty"`
	Seen      string          `json:"seen,omitempty"`
	RequestID string          `json:"requestId"`
}

type ScreenActed struct {
	OK      bool            `json:"ok"`
	Nav     *sdui.Nav       `json:"nav,omitempty"`
	Offered bool            `json:"offered,omitempty"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message,omitempty"`
	Current json.RawMessage `json:"current,omitempty"`
}

type BlobParams struct {
	Sub    string `json:"sub"`
	Ref    string `json:"ref"`
	Offset int64  `json:"offset,omitempty"`
}

type BlobResult struct {
	Data []byte `json:"data"`
	Size int64  `json:"size"`
	Type string `json:"type,omitempty"`
}

type BlobPutParams struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	Offset int64  `json:"offset"`
	Data   []byte `json:"data"`
}

type BlobPutResult struct {
	Next int64  `json:"next"`
	Ref  string `json:"ref,omitempty"`
}

type BlobFindParams struct {
	Ref    string `json:"ref"`
	Person string `json:"person"`
	Device string `json:"device"`
}

type BlobFound struct {
	Path string `json:"path"`
}

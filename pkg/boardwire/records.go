package boardwire

import (
	"fmt"
	"time"
)

const (
	KindBoard   = "board"
	KindCard    = "card"
	KindEntry   = "entry"
	KindRequest = "req"
	KindAgent   = "agent"
	KindDocs    = "docs"
	KindPerson  = "person"
	KindDossier = "dossier"
)

type Body interface {
	envelope() (Envelope, error)
	addresses() []string
}

type Board struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Columns   []Column `json:"columns,omitempty"`
	Steps     []Step   `json:"steps,omitempty"`
	Moves     []Move   `json:"moves,omitempty"`
	Roles     []Role   `json:"roles,omitempty"`
	Live      bool     `json:"live,omitempty"`
	Version   int      `json:"version"`
	Owner     string   `json:"owner,omitempty"`
	Mac       string   `json:"mac,omitempty"`
	MinReader int      `json:"minReader,omitempty"`
	OnlyOwner []string `json:"onlyOwner,omitempty"`
	Ends      string   `json:"ends,omitempty"`
}

type Column struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

type Step struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Role        string `json:"role"`
	Column      string `json:"column"`
	Kind        string `json:"kind,omitempty"`
	Code        bool   `json:"code,omitempty"`
	Gate        *Gate  `json:"gate,omitempty"`
	SameAgentAs string `json:"sameAgentAs,omitempty"`

	Experts []string `json:"experts,omitempty"`
}

type Gate struct {
	Decider  string    `json:"decider"`
	When     []string  `json:"when,omitempty"`
	Fallback *Fallback `json:"fallback,omitempty"`
	Final    bool      `json:"final,omitempty"`

	Committee *Committee `json:"committee,omitempty"`
}

type Committee struct {
	Roles []string `json:"roles,omitempty"`
	Rule  string   `json:"rule"`
}

type Fallback struct {
	After string `json:"after"`
	To    string `json:"to"`
}

type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
	Back bool   `json:"back,omitempty"`
	Cap  int    `json:"cap,omitempty"`
}

type Role struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Filler string    `json:"filler,omitempty"`
	Agents *[]string `json:"agents,omitempty"`
}

type Card struct {
	ID           string         `json:"id"`
	Board        string         `json:"board"`
	Number       int            `json:"number"`
	Title        string         `json:"title"`
	Text         string         `json:"text,omitempty"`
	AcceptWhen   string         `json:"acceptWhen,omitempty"`
	Conditions   []string       `json:"conditions,omitempty"`
	Step         string         `json:"step"`
	State        string         `json:"state"`
	Column       string         `json:"column,omitempty"`
	Draft        bool           `json:"draft,omitempty"`
	Priority     int            `json:"priority,omitempty"`
	Requester    string         `json:"requester"`
	BroughtBy    string         `json:"broughtBy"`
	Loops        map[string]int `json:"loops,omitempty"`
	Since        time.Time      `json:"since"`
	Updated      time.Time      `json:"updated"`
	Opened       time.Time      `json:"opened,omitzero"`
	BoardVersion int            `json:"boardVersion,omitempty"`
	Ask          string         `json:"ask,omitempty"`
	Why          string         `json:"why,omitempty"`
	Waits        string         `json:"waits,omitempty"`
	Agent        string         `json:"agent,omitempty"`
	LimitBack    *time.Time     `json:"limitBack,omitempty"`
	Marks        Marks          `json:"marks,omitzero"`
	Ended        *Ended         `json:"ended,omitempty"`
	Landed       *Landed        `json:"landed,omitempty"`
	Hold         *Hold          `json:"hold,omitempty"`
	Attachments  []Attachment   `json:"attachments,omitempty"`
	Log          []Spell        `json:"log,omitempty"`
	PR           *PullRequest   `json:"pr,omitempty"`
	RevertPR     *PullRequest   `json:"revertPR,omitempty"`

	Held           bool   `json:"held,omitempty"`
	After          []Wait `json:"after,omitempty"`
	WaitsOutside   int    `json:"waitsOutside,omitempty"`
	AwaitedOutside int    `json:"awaitedOutside,omitempty"`
}

type Wait struct {
	Card   string    `json:"card"`
	Number int       `json:"number"`
	Step   string    `json:"step"`
	At     time.Time `json:"at"`
}

type Marks struct {
	DecidedForOwner bool  `json:"decidedForOwner,omitempty"`
	SkippedByHand   *Skip `json:"skippedByHand,omitempty"`
}

type Skip struct {
	By   string    `json:"by"`
	At   time.Time `json:"at"`
	Gate string    `json:"gate"`
}

type Ended struct {
	Why     string    `json:"why"`
	Reason  string    `json:"reason,omitempty"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	Stopped bool      `json:"stopped,omitempty"`
}

type Landed struct {
	Go       bool      `json:"go,omitempty"`
	Waits    string    `json:"waits,omitempty"`
	Gateless bool      `json:"gateless,omitempty"`
	Commit   string    `json:"commit,omitempty"`
	At       time.Time `json:"at,omitzero"`
	Reverted bool      `json:"reverted,omitempty"`
	ByOwner  bool      `json:"byOwner,omitempty"`
	Ends     string    `json:"ends,omitempty"`
}

type PullRequest struct {
	Kind        string    `json:"kind"`
	Host        string    `json:"host"`
	Number      int       `json:"number"`
	URL         string    `json:"url,omitempty"`
	State       string    `json:"state"`
	Title       string    `json:"title,omitempty"`
	Base        string    `json:"base,omitempty"`
	Draft       bool      `json:"draft,omitempty"`
	Ready       bool      `json:"ready,omitempty"`
	Conflict    bool      `json:"conflict,omitempty"`
	Checks      string    `json:"checks,omitempty"`
	Failed      int       `json:"failed,omitempty"`
	Review      string    `json:"review,omitempty"`
	OpenedAt    time.Time `json:"openedAt,omitzero"`
	EndedAt     time.Time `json:"endedAt,omitzero"`
	ReadAt      time.Time `json:"readAt,omitzero"`
	UnreadSince time.Time `json:"unreadSince,omitzero"`
}

type Hold struct {
	Kind  string     `json:"kind"`
	Marks []HoldMark `json:"marks,omitempty"`
	Err   string     `json:"err,omitempty"`
}

type HoldMark struct {
	Label string `json:"label"`
	Path  string `json:"path,omitempty"`
}

type Attachment struct {
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	SHA256 string `json:"sha256,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Ext    string `json:"ext,omitempty"`
}

type Spell struct {
	At    time.Time   `json:"at"`
	Step  string      `json:"step"`
	State string      `json:"state"`
	Held  bool        `json:"held,omitempty"`
	Limit *SpellLimit `json:"limit,omitempty"`
}

type SpellLimit struct {
	Runtime string    `json:"runtime"`
	Name    string    `json:"name,omitempty"`
	Reset   time.Time `json:"reset,omitzero"`
}

type Entry struct {
	ID         string    `json:"id"`
	Board      string    `json:"board"`
	Card       string    `json:"card"`
	Position   int       `json:"position"`
	At         time.Time `json:"at"`
	By         string    `json:"by"`
	Kind       string    `json:"kind"`
	From       string    `json:"from,omitempty"`
	To         string    `json:"to,omitempty"`
	Step       string    `json:"step,omitempty"`
	Why        string    `json:"why,omitempty"`
	Text       string    `json:"text,omitempty"`
	Back       bool      `json:"back,omitempty"`
	ByFallback bool      `json:"byFallback,omitempty"`
	Council    string    `json:"council,omitempty"`
	Role       string    `json:"role,omitempty"`
	Word       string    `json:"word,omitempty"`
}

type Request struct {
	ID            string        `json:"id"`
	Board         string        `json:"board"`
	Card          string        `json:"card"`
	Step          string        `json:"step"`
	Kind          string        `json:"kind"`
	From          string        `json:"from,omitempty"`
	To            string        `json:"to"`
	Decider       string        `json:"decider,omitempty"`
	Created       time.Time     `json:"created"`
	Deadline      *time.Time    `json:"deadline,omitempty"`
	Fallback      *Fallback     `json:"fallback,omitempty"`
	Paused        bool          `json:"paused,omitempty"`
	PausedLeft    time.Duration `json:"pausedLeft,omitempty"`
	WaitsForLimit bool          `json:"waitsForLimit,omitempty"`
	LimitBack     *time.Time    `json:"limitBack,omitempty"`
	GivenBack     bool          `json:"givenBack,omitempty"`
	Ask           string        `json:"ask,omitempty"`
	Question      *Question     `json:"question,omitempty"`
	Verdict       *Verdict      `json:"verdict,omitempty"`
	NoFallback    string        `json:"noFallback,omitempty"`
	Past          *Past         `json:"past,omitempty"`

	Answered   *Answered `json:"answered,omitempty"`
	Docs       *[]string `json:"docs,omitempty"`
	DocsAtOpen *[]string `json:"docsAtOpen,omitempty"`
}

type Answered struct {
	State string    `json:"state"`
	By    string    `json:"by,omitempty"`
	At    time.Time `json:"at,omitzero"`
}

type Past struct {
	By   string    `json:"by"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind,omitempty"`
}

type Verdict struct {
	Kind       string    `json:"kind"`
	To         string    `json:"to,omitempty"`
	Notes      string    `json:"notes,omitempty"`
	By         string    `json:"by"`
	At         time.Time `json:"at"`
	ByFallback bool      `json:"byFallback,omitempty"`
}

type Question struct {
	Text      string          `json:"text"`
	Fields    []QuestionField `json:"fields,omitempty"`
	Elsewhere bool            `json:"elsewhere,omitempty"`
}

type QuestionField struct {
	Key     string           `json:"key"`
	Kind    string           `json:"kind"`
	Title   string           `json:"title,omitempty"`
	Text    string           `json:"text,omitempty"`
	Options []QuestionOption `json:"options,omitempty"`
	Other   string           `json:"other,omitempty"`
}

type QuestionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type Agent struct {
	ID    string   `json:"id"`
	Board string   `json:"board"`
	Name  string   `json:"name"`
	Roles []string `json:"roles,omitempty"`
	Busy  bool     `json:"busy,omitempty"`
}

type StepDocs struct {
	Board string `json:"board"`
	Card  string `json:"card"`
	Step  string `json:"step"`
	Docs  []Doc  `json:"docs"`
}

type Doc struct {
	Title  string     `json:"title"`
	Kind   string     `json:"kind"`
	SHA256 string     `json:"sha256,omitempty"`
	Ext    string     `json:"ext,omitempty"`
	Place  string     `json:"place,omitempty"`
	Size   int64      `json:"size,omitempty"`
	Images []DocImage `json:"images,omitempty"`
	Not    string     `json:"not,omitempty"`
}

type DocImage struct {
	Place  string `json:"place"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type Dossier struct {
	Board     string     `json:"board"`
	Card      string     `json:"card"`
	Documents []Document `json:"documents,omitempty"`
	Decisions []Decision `json:"decisions,omitempty"`
}

type Document struct {
	ID       string       `json:"id"`
	Kind     string       `json:"kind"`
	Name     string       `json:"name"`
	Versions []DocVersion `json:"versions"`
}

type DocVersion struct {
	ID    string    `json:"id"`
	Step  string    `json:"step,omitempty"`
	By    string    `json:"by,omitempty"`
	At    time.Time `json:"at"`
	Named bool      `json:"named,omitempty"`
	File  Doc       `json:"file"`
}

type Decision struct {
	ID       string     `json:"id"`
	Step     string     `json:"step,omitempty"`
	By       string     `json:"by,omitempty"`
	At       time.Time  `json:"at"`
	What     string     `json:"what"`
	Why      string     `json:"why"`
	Rejected []Rejected `json:"rejected,omitempty"`
	Replaces string     `json:"replaces,omitempty"`
}

type Rejected struct {
	What string `json:"what"`
	Why  string `json:"why,omitempty"`
}

type Person struct {
	ID      string `json:"id"`
	Board   string `json:"board"`
	Name    string `json:"name"`
	Colour  string `json:"colour,omitempty"`
	Level   string `json:"level"`
	Removed bool   `json:"removed,omitempty"`
}

func (b Board) envelope() (Envelope, error) {
	return Envelope{Key: KindBoard, Kind: KindBoard, Board: b.ID}, nil
}

func (c Card) envelope() (Envelope, error) {
	e := Envelope{Key: KindCard + "/" + c.ID, Kind: KindCard, Board: c.Board, Card: c.ID}
	for _, a := range c.Attachments {
		e.name(a.SHA256)
	}
	return e, nil
}

func (e Entry) envelope() (Envelope, error) {
	return Envelope{Key: EntryKey(e.Card, e.Position), Kind: KindEntry, Board: e.Board, Card: e.Card}, nil
}

func (r Request) envelope() (Envelope, error) {
	return Envelope{Key: KindRequest + "/" + r.ID, Kind: KindRequest, Board: r.Board, Card: r.Card, To: r.To, Open: r.Verdict == nil}, nil
}

func (a Agent) envelope() (Envelope, error) {
	return Envelope{Key: KindAgent + "/" + a.ID, Kind: KindAgent, Board: a.Board}, nil
}

func (d StepDocs) envelope() (Envelope, error) {
	e := Envelope{Key: KindDocs + "/" + d.Card + "/" + d.Step, Kind: KindDocs, Board: d.Board, Card: d.Card}
	for _, doc := range d.Docs {
		if err := e.nameDoc(doc); err != nil {
			return Envelope{}, err
		}
	}
	return e, nil
}

func (d Dossier) envelope() (Envelope, error) {
	e := Envelope{Key: KindDossier + "/" + d.Card, Kind: KindDossier, Board: d.Board, Card: d.Card}
	for _, doc := range d.Documents {
		for _, v := range doc.Versions {
			if err := e.nameDoc(v.File); err != nil {
				return Envelope{}, err
			}
		}
	}
	return e, nil
}

func (p Person) envelope() (Envelope, error) {
	return Envelope{Key: KindPerson + "/" + p.ID, Kind: KindPerson, Board: p.Board}, nil
}

func (b Board) addresses() []string {
	out := make([]string, 0, len(b.Roles)+len(b.Steps))
	for _, r := range b.Roles {
		out = append(out, r.Filler)
	}
	for _, s := range b.Steps {
		if s.Gate == nil {
			continue
		}
		out = append(out, s.Gate.Decider)
		if s.Gate.Fallback != nil {
			out = append(out, s.Gate.Fallback.To)
		}
	}
	return out
}

func (c Card) addresses() []string {
	out := []string{c.Requester, c.BroughtBy, c.Agent}
	if c.Marks.SkippedByHand != nil {
		out = append(out, c.Marks.SkippedByHand.By)
	}
	if c.Ended != nil {
		out = append(out, c.Ended.By)
	}
	return out
}

func (e Entry) addresses() []string { return []string{e.By} }

func (r Request) addresses() []string {
	out := []string{r.From, r.To, r.Decider}
	if r.Fallback != nil {
		out = append(out, r.Fallback.To)
	}
	if r.Verdict != nil {
		out = append(out, r.Verdict.By)
	}
	if r.Past != nil {
		out = append(out, r.Past.By)
	}
	if r.Answered != nil {
		out = append(out, r.Answered.By)
	}
	return out
}

func (d Dossier) addresses() []string {
	var out []string
	for _, doc := range d.Documents {
		for _, v := range doc.Versions {
			out = append(out, v.By)
		}
	}
	for _, dec := range d.Decisions {
		out = append(out, dec.By)
	}
	return out
}

func (Agent) addresses() []string    { return nil }
func (StepDocs) addresses() []string { return nil }
func (Person) addresses() []string   { return nil }

func EntryKey(card string, position int) string {
	return fmt.Sprintf("%s/%s/%06d", KindEntry, card, position)
}

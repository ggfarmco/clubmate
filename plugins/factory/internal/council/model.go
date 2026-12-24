package council

import (
	"cmp"
	"slices"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	SeatWaiting = "waiting"
	SeatWorking = "working"
	SeatIn      = "in"
	SeatMissing = "missing"
	SeatSkipped = "skipped"
)

type Address string

type Council struct {
	ID       string     `json:"id"`
	Seats    []Seat     `json:"seats"`
	Opened   time.Time  `json:"opened"`
	Deadline *time.Time `json:"deadline,omitempty"`
	Closed   bool       `json:"closed,omitempty"`
	Over     bool       `json:"over,omitempty"`
	Talk     *Talk      `json:"talk,omitempty"`
}

type Seat struct {
	Role  string   `json:"role"`
	Title string   `json:"title"`
	Roles []string `json:"roles,omitempty"`
	Work
	State     string     `json:"state"`
	Word      string     `json:"word,omitempty"`
	Why       string     `json:"why,omitempty"`
	Fault     string     `json:"fault,omitempty"`
	ByUser    bool       `json:"byUser,omitempty"`
	Fresh     bool       `json:"fresh,omitempty"`
	Nudges    int        `json:"nudges,omitempty"`
	Idles     int        `json:"idles,omitempty"`
	Turn      int        `json:"turn,omitempty"`
	Spoke     bool       `json:"spoke,omitempty"`
	Limited   bool       `json:"limited,omitempty"`
	LimitBack *time.Time `json:"limitBack,omitempty"`

	Limit *agentsapi.Limit `json:"limit,omitempty"`

	WaitsFor []Busy `json:"waitsFor,omitempty"`
}

type Work struct {
	Card    string    `json:"card"`
	Step    string    `json:"step"`
	Agent   Address   `json:"agent"`
	Run     string    `json:"run"`
	At      time.Time `json:"at"`
	Tries   int       `json:"tries"`
	Reuse   bool      `json:"reuse,omitempty"`
	Started bool      `json:"started,omitempty"`
	Fails   int       `json:"fails,omitempty"`
	Runtime string    `json:"runtime,omitempty"`
	Model   string    `json:"model,omitempty"`
	Effort  string    `json:"effort,omitempty"`

	BoardTexts bool `json:"boardTexts,omitempty"`
}

type Busy struct {
	Agent Address    `json:"agent"`
	Name  string     `json:"name"`
	Did   string     `json:"did,omitempty"`
	Cards []BusyCard `json:"cards,omitempty"`
}

type BusyCard struct {
	Card  string     `json:"card"`
	No    string     `json:"no"`
	On    string     `json:"on,omitempty"`
	State string     `json:"state"`
	Back  *time.Time `json:"back,omitempty"`
}

func (c Council) Clone() Council {
	c.Seats = slices.Clone(c.Seats)
	for i := range c.Seats {
		c.Seats[i] = c.Seats[i].Clone()
	}
	c.Deadline = CloneOf(c.Deadline)
	c.Talk = c.Talk.Clone()
	return c
}

func (s Seat) Clone() Seat {
	s.Roles = slices.Clone(s.Roles)
	s.LimitBack, s.Limit, s.WaitsFor = CloneOf(s.LimitBack), CloneOf(s.Limit), CloneBusy(s.WaitsFor)
	return s
}

func (s Seat) Name() string { return cmp.Or(s.Title, s.Role) }

func CloneOf[T any](v *T) *T {
	if v == nil {
		return nil
	}
	out := *v
	return &out
}

func CloneBusy(list []Busy) []Busy {
	out := slices.Clone(list)
	for i := range out {
		out[i].Cards = slices.Clone(out[i].Cards)
	}
	return out
}

func SameBusy(x, y []Busy) bool {
	return slices.EqualFunc(x, y, func(p, q Busy) bool {
		return p.Agent == q.Agent && p.Name == q.Name && p.Did == q.Did && slices.EqualFunc(p.Cards, q.Cards, BusyCard.same)
	})
}

func SameTime(x, y *time.Time) bool {
	return x == nil && y == nil || x != nil && y != nil && x.Equal(*y)
}

func SameLimit(x, y *agentsapi.Limit) bool {
	return x == nil && y == nil || x != nil && y != nil && x.Same(*y)
}

func (c BusyCard) same(o BusyCard) bool {
	return SameTime(c.Back, o.Back) && c.Card == o.Card && c.No == o.No && c.On == o.On && c.State == o.State
}

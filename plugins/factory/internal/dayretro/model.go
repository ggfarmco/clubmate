package dayretro

import (
	"maps"
	"slices"
	"time"

	"clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/landgate"
	"clubmate/plugins/internal/memoryapi"
)

const (
	IDPrefix = factoryapi.DayPrefix

	StageAlone = "alone"
	StageList  = "list"
	StageTalk  = "talk"
	StageWrite = "write"
	StageTidy  = "tidy"
	StageDone  = "done"

	JobList = "list"
	JobTidy = "tidy"

	TidyPlanning = "planning"
	TidyApplied  = "applied"
	TidyFailed   = "failed"
	TidySkipped  = "skipped"

	DateLayout = "2006-01-02"
)

type Day struct {
	ID      string                  `json:"id"`
	Date    string                  `json:"date"`
	At      time.Time               `json:"at"`
	ByUser  bool                    `json:"byUser,omitempty"`
	Cards   []string                `json:"cards,omitempty"`
	Stage   string                  `json:"stage"`
	Times   map[string]time.Time    `json:"times,omitempty"`
	Runs    map[string]council.Seat `json:"runs,omitempty"`
	Council *council.Council        `json:"council,omitempty"`
	Topics  []Topic                 `json:"topics,omitempty"`
	Lessons []Lesson                `json:"lessons,omitempty"`
	Ideas   []Idea                  `json:"ideas,omitempty"`
	Tidy    *Tidy                   `json:"tidy,omitempty"`
	Why     string                  `json:"why,omitempty"`
	Dropped bool                    `json:"dropped,omitempty"`
}

type Topic struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Cause   string   `json:"cause,omitempty"`
	Cards   []string `json:"cards,omitempty"`
	Points  []string `json:"points,omitempty"`
	Signals []string `json:"signals,omitempty"`
	Listed  bool     `json:"listed,omitempty"`
}

type Lesson struct {
	Key   string            `json:"key"`
	Topic string            `json:"topic,omitempty"`
	Role  string            `json:"role"`
	Text  string            `json:"text"`
	Notes map[string]string `json:"notes,omitempty"`
	Left  []string          `json:"left,omitempty"`
}

type Idea struct {
	Topic string `json:"topic"`
	Text  string `json:"text"`
	Task  int    `json:"task,omitempty"`
	Why   string `json:"why,omitempty"`
}

type Tidy struct {
	State   string          `json:"state"`
	Parts   int             `json:"parts,omitempty"`
	Items   int             `json:"items,omitempty"`
	Sizes   map[string]Size `json:"sizes,omitempty"`
	Undone  *time.Time      `json:"undone,omitempty"`
	Kept    []string        `json:"kept,omitempty"`
	Left    []string        `json:"left,omitempty"`
	Tries   int             `json:"tries,omitempty"`
	RetryAt *time.Time      `json:"retryAt,omitempty"`

	Own  int                  `json:"own,omitempty"`
	Back map[string]time.Time `json:"back,omitempty"`
}

type Size struct {
	Before int `json:"before"`
	After  int `json:"after"`

	Had  int `json:"had,omitempty"`
	Saw  int `json:"saw,omitempty"`
	Has  int `json:"has,omitempty"`
	Sees int `json:"sees,omitempty"`
}

type TidyItem struct {
	Note  string `json:"note"`
	Do    string `json:"do"`
	Into  string `json:"into,omitempty"`
	To    string `json:"to,omitempty"`
	Text  string `json:"text,omitempty"`
	Why   string `json:"why,omitempty"`
	Proof string `json:"proof,omitempty"`
}

type Image struct {
	Note   string          `json:"note"`
	Row    string          `json:"row,omitempty"`
	Before *memoryapi.Note `json:"before,omitempty"`
	After  *memoryapi.Note `json:"after,omitempty"`
}

type Finding struct {
	Run     string            `json:"run"`
	At      time.Time         `json:"at"`
	Verdict *landgate.Verdict `json:"verdict,omitempty"`
}

func IsDay(id string) bool { return factoryapi.IsDay(id) }

func (d Day) Open() bool {
	return d.Stage != StageDone
}

func (d Day) Round() int {
	if d.Council == nil || d.Council.Talk == nil {
		return 0
	}
	return d.Council.Talk.Round
}

func (d Day) Seats() []council.Seat {
	seats := slices.Collect(maps.Values(d.Runs))
	if d.Council != nil {
		seats = append(seats, d.Council.Seats...)
	}
	return seats
}

func (d Day) Clone() Day {
	d.Cards, d.Times, d.Runs = slices.Clone(d.Cards), maps.Clone(d.Times), maps.Clone(d.Runs)
	for job, s := range d.Runs {
		d.Runs[job] = s.Clone()
	}
	if d.Council != nil {
		c := d.Council.Clone()
		d.Council = &c
	}
	d.Topics = slices.Clone(d.Topics)
	for i, t := range d.Topics {
		t.Cards, t.Points, t.Signals = slices.Clone(t.Cards), slices.Clone(t.Points), slices.Clone(t.Signals)
		d.Topics[i] = t
	}
	d.Lessons = slices.Clone(d.Lessons)
	for i := range d.Lessons {
		d.Lessons[i].Notes, d.Lessons[i].Left = maps.Clone(d.Lessons[i].Notes), slices.Clone(d.Lessons[i].Left)
	}
	d.Ideas = slices.Clone(d.Ideas)
	d.Tidy = d.Tidy.clone()
	return d
}

func (d *Day) enter(stage string, now time.Time) {
	if d.Times == nil {
		d.Times = map[string]time.Time{}
	}
	d.Stage, d.Times[stage] = stage, now
}

func (t *Tidy) clone() *Tidy {
	if t == nil {
		return nil
	}
	out := *t
	out.Sizes, out.Kept, out.Left = maps.Clone(t.Sizes), slices.Clone(t.Kept), slices.Clone(t.Left)
	out.Back = maps.Clone(t.Back)
	out.Undone, out.RetryAt = council.CloneOf(t.Undone), council.CloneOf(t.RetryAt)
	return &out
}

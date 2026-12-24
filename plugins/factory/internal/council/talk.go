package council

import (
	"slices"
	"time"
)

const (
	PhaseAlone    = "alone"
	PhaseTopics   = "topics"
	PhaseTogether = "together"
	PhaseDone     = "done"

	TopicOpen   = "open"
	TopicAgreed = "agreed"
	TopicSplit  = "split"
	TopicListed = "listed"

	StandAgree   = "agree"
	StandObject  = "object"
	StandPropose = "propose"
	StandPass    = "pass"
)

type Talk struct {
	Phase    string   `json:"phase"`
	Round    int      `json:"round"`
	Rounds   int      `json:"rounds"`
	Topics   []Topic  `json:"topics,omitempty"`
	Facts    []string `json:"facts,omitempty"`
	Roles    []string `json:"roles,omitempty"`
	MostText int      `json:"mostText,omitempty"`

	From time.Time `json:"from,omitzero"`
}

type Topic struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Text      string     `json:"text,omitempty"`
	Points    []string   `json:"points,omitempty"`
	Refs      []string   `json:"refs,omitempty"`
	State     string     `json:"state"`
	Proposals []Proposal `json:"proposals,omitempty"`
	Agreed    []string   `json:"agreed,omitempty"`
	Chosen    int        `json:"chosen,omitempty"`
	Against   []string   `json:"against,omitempty"`
	Second    int        `json:"second,omitempty"`
	SecondBy  []string   `json:"secondBy,omitempty"`
}

type Proposal struct {
	N     int    `json:"n"`
	Seat  string `json:"seat"`
	Round int    `json:"round"`
	Text  string `json:"text"`
	Acts  []Act  `json:"acts,omitempty"`
}

type Act struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type Answer struct {
	Points []Point   `json:"points,omitempty"`
	None   string    `json:"none,omitempty"`
	Says   []Say     `json:"says,omitempty"`
	Turn   int       `json:"turn,omitempty"`
	At     time.Time `json:"at"`
}

type Point struct {
	ID       string     `json:"id,omitempty"`
	Title    string     `json:"title"`
	Text     string     `json:"text"`
	Refs     []string   `json:"refs,omitempty"`
	Proposal *Suggested `json:"proposal,omitempty"`
}

type Suggested struct {
	Text string `json:"text"`
	Acts []Act  `json:"acts,omitempty"`
}

type Say struct {
	Round    int       `json:"round,omitempty"`
	Seat     string    `json:"seat,omitempty"`
	Topic    string    `json:"topic"`
	To       string    `json:"to,omitempty"`
	Stand    string    `json:"stand"`
	Proposal int       `json:"proposal,omitempty"`
	Text     string    `json:"text,omitempty"`
	Fact     string    `json:"fact,omitempty"`
	Acts     []Act     `json:"acts,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

func (s Say) Silent() bool { return s.Stand == StandPass && s.Text == "" }

func (t *Talk) Clone() *Talk {
	if t == nil {
		return nil
	}
	out := *t
	out.Facts, out.Roles, out.Topics = slices.Clone(t.Facts), slices.Clone(t.Roles), slices.Clone(t.Topics)
	for i, topic := range out.Topics {
		topic.Points, topic.Refs, topic.Agreed = slices.Clone(topic.Points), slices.Clone(topic.Refs), slices.Clone(topic.Agreed)
		topic.Against, topic.SecondBy = slices.Clone(topic.Against), slices.Clone(topic.SecondBy)
		topic.Proposals = slices.Clone(topic.Proposals)
		for j := range topic.Proposals {
			topic.Proposals[j].Acts = slices.Clone(topic.Proposals[j].Acts)
		}
		out.Topics[i] = topic
	}
	return &out
}

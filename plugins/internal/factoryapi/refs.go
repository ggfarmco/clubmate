package factoryapi

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
)

const (
	PluginID         = "factory"
	pluginSource     = "plugin:" + PluginID
	TopicReady       = "factory.ready"
	TopicRefsChanged = "factory.refs.changed"

	topicPluginChanged = "plugin.changed"
	unknownCommand     = "unknown command"

	PlaceWiki = "wiki"
	PlaceTask = "task"
	PlaceCard = "card"

	MaxWikiCards = 200

	madeFrom = "Made from this task"
)

var RefTopics = []string{TopicReady, TopicRefsChanged, topicPluginChanged}

type CardRef struct {
	ID         string `json:"id"`
	Board      string `json:"board,omitempty"`
	BoardTitle string `json:"boardTitle,omitempty"`
	Number     int    `json:"number"`
	Title      string `json:"title"`
	State      string `json:"state,omitempty"`
	Icon       string `json:"icon"`
	Note       string `json:"note,omitempty"`
	Opens      bool   `json:"opens,omitempty"`
	Own        bool   `json:"own,omitempty"`

	At time.Time `json:"at,omitzero"`
}

type Refs struct {
	Cards []CardRef            `json:"cards"`
	Wiki  map[string][]CardRef `json:"wiki,omitempty"`
	Tasks map[string][]CardRef `json:"tasks,omitempty"`

	byNumber map[int]CardRef
}

type PinPlace struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Title string `json:"title,omitempty"`
}

type Attach struct {
	Cards []string `json:"cards"`
	PinPlace
	Auto bool `json:"auto,omitempty"`
}

type Detach struct {
	Card string `json:"card"`
	PinPlace
	At time.Time `json:"at,omitzero"`
}

type Detached struct {
	Again bool `json:"again,omitempty"`
}

type Attached struct {
	Attached []string  `json:"attached"`
	Skipped  []Skipped `json:"skipped,omitempty"`
}

type Skipped struct {
	Card string `json:"card"`
	Why  string `json:"why"`
}

type RefsChanged struct {
	Workspace string `json:"workspace"`
}

func (c CardRef) Label() string {
	return "#" + strconv.Itoa(c.Number) + " " + c.Title
}

func (r *Refs) Find(ref string) (CardRef, bool) {
	if number, err := strconv.Atoi(strings.TrimPrefix(ref, "#")); err == nil {
		return r.Card(number)
	}
	if r == nil {
		return CardRef{}, false
	}
	i := slices.IndexFunc(r.Cards, func(c CardRef) bool { return c.ID == ref })
	if i < 0 {
		return CardRef{}, false
	}
	return r.Cards[i], true
}

func (r *Refs) OnTask(id int) []CardRef {
	if r == nil {
		return nil
	}
	return r.Tasks[strconv.Itoa(id)]
}

func (r *Refs) OnPage(page string) []CardRef {
	if r == nil {
		return nil
	}
	return r.Wiki[page]
}

func (c CardRef) Detail() string {
	if c.Own {
		return strings.TrimSuffix(madeFrom+" · "+c.State, " · ")
	}
	return c.State
}

func (c CardRef) Under() string {
	return cmp.Or(c.Note, c.Detail())
}

func (c CardRef) Activity() string {
	if !c.Opens {
		return ""
	}
	return contract.ActivityID(PluginID, "page/"+CardPage(c.ID))
}

func (c CardRef) Target() docrender.Target {
	return docrender.Target{Card: c.ID, Title: strings.TrimSuffix(c.Title+"\n"+c.State, "\n")}
}

func (r *Refs) Index() *Refs {
	r.byNumber = make(map[int]CardRef, len(r.Cards))
	for _, c := range r.Cards {
		r.byNumber[c.Number] = c
	}
	return r
}

// Only is the same references without the cards that keep refuses.
func (r *Refs) Only(keep func(CardRef) bool) *Refs {
	return (&Refs{Cards: kept(r.Cards, keep), Wiki: keptPlaces(r.Wiki, keep), Tasks: keptPlaces(r.Tasks, keep)}).Index()
}

func kept(cards []CardRef, keep func(CardRef) bool) []CardRef {
	out := make([]CardRef, 0, len(cards))
	for _, c := range cards {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

func keptPlaces(places map[string][]CardRef, keep func(CardRef) bool) map[string][]CardRef {
	out := make(map[string][]CardRef, len(places))
	for place, cards := range places {
		if left := kept(cards, keep); len(left) > 0 {
			out[place] = left
		}
	}
	return out
}

func (r *Refs) Card(number int) (CardRef, bool) {
	if r == nil {
		return CardRef{}, false
	}
	c, ok := r.byNumber[number]
	return c, ok
}

func (r *Refs) Targets(src string, bare docrender.Bare, task func(id int) (string, bool)) map[int]docrender.Target {
	return docrender.Lookup{
		Bare:       bare,
		Task:       task,
		CardsKnown: r != nil,
		Card: func(number int) (docrender.Target, bool) {
			c, ok := r.Card(number)
			return c.Target(), ok
		},
	}.Targets([]byte(src))
}

func Off(err error) bool {
	return err != nil && strings.Contains(err.Error(), unknownCommand)
}

func RefsEvent(ev pluginsdk.Event) (workspaceID string, ok bool) {
	switch ev.Topic {
	case TopicReady:
		return "", ev.Source == pluginSource
	case TopicRefsChanged:
		var p RefsChanged
		if err := json.Unmarshal(ev.Payload, &p); err != nil || ev.Source != pluginSource {
			return "", false
		}
		return p.Workspace, true
	case topicPluginChanged:
		var p struct {
			ID      string `json:"id"`
			Running bool   `json:"running"`
		}
		return "", json.Unmarshal(ev.Payload, &p) == nil && p.ID == PluginID && !p.Running
	}
	return "", false
}

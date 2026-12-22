package askdoc

import (
	"cmp"
	"maps"
	"slices"
	"strconv"

	"clubmate/pkg/docrender"
)

type Carry struct {
	From     []string          `json:"from"`
	Answers  map[string]Answer `json:"answers,omitempty"`
	Comments []Comment         `json:"comments,omitempty"`
	DocNote  string            `json:"docNote,omitempty"`
}

func (a Answer) Empty() bool {
	return len(a.Picks) == 0 && !a.None && a.Other == "" && a.Text == "" && a.Note == "" && !a.Skipped
}

func CarryOf(olds []*State, doc docrender.AskDoc) *Carry {
	c := &Carry{Answers: map[string]Answer{}}
	taken := map[string]bool{}
	for _, d := range olds {
		c.From = append(c.From, d.Request)
		for _, q := range doc.Questions {
			old, ok := d.Question(q.ID)
			if a := d.Answers[q.ID]; ok && !a.Empty() && sameQuestion(old, q) {
				c.Answers[q.ID] = a
			}
		}
		for _, cm := range d.LiveComments() {
			old, _ := d.Block(cm.Block)
			b, ok := matchBlock(doc, old, taken)
			if !ok {
				c.DocNote = joinText(c.DocNote, "On "+blockName(old)+": "+cm.Text, true)
				continue
			}
			taken[b] = true
			c.Comments = append(c.Comments, Comment{ID: CommentPrefix + strconv.Itoa(len(c.Comments)+1), Block: b, Text: cm.Text})
		}
		c.DocNote = joinText(c.DocNote, d.DocNote, true)
	}
	return c
}

func sameQuestion(old, q docrender.AskQuestion) bool {
	return old.Kind == q.Kind && slices.EqualFunc(old.Options, q.Options, func(a, b docrender.AskOption) bool { return a.Label == b.Label })
}

func matchBlock(doc docrender.AskDoc, old docrender.AskBlock, taken map[string]bool) (string, bool) {
	for _, b := range doc.Blocks {
		if !taken[b.ID] && b.Kind == old.Kind && b.Quote == old.Quote && b.Label == old.Label && !slices.ContainsFunc(doc.Questions, func(q docrender.AskQuestion) bool { return q.Block == b.ID }) {
			return b.ID, true
		}
	}
	return "", false
}

func blockName(b docrender.AskBlock) string {
	return strconv.Quote(cmp.Or(b.Quote, b.Label, b.Kind))
}

func (d *State) Seed(c *Carry) {
	if c == nil {
		return
	}
	d.Answers = maps.Clone(c.Answers)
	if d.Answers == nil {
		d.Answers = map[string]Answer{}
	}
	d.Comments = slices.Clone(c.Comments)
	d.NextNote = len(c.Comments)
	d.DocNote = c.DocNote
}

func (c *Carry) Events(into *State) []Event {
	var out []Event
	for _, q := range into.Doc.Questions {
		a, ok := c.Answers[q.ID]
		if !ok || !into.Answers[q.ID].Empty() {
			continue
		}
		for _, v := range a.Picks {
			out = append(out, Event{Op: OpPick, Q: q.ID, Value: v})
		}
		if a.None {
			out = append(out, Event{Op: OpNone, Q: q.ID})
		}
		if a.Other != "" {
			out = append(out, Event{Op: OpOther, Q: q.ID, Text: a.Other})
		}
		if a.Text != "" {
			out = append(out, Event{Op: OpText, Q: q.ID, Text: a.Text})
		}
		if a.Note != "" {
			out = append(out, Event{Op: OpNote, Q: q.ID, Text: a.Note})
		}
	}
	for _, cm := range c.Comments {
		out = append(out, Event{Op: OpComment, B: cm.Block, Text: cm.Text, Add: true})
	}
	if c.DocNote != "" {
		out = append(out, Event{Op: OpDocNote, Text: c.DocNote, Add: true})
	}
	return out
}

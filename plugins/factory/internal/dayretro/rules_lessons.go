package dayretro

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/texts"
	"clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/memoryapi"
)

const (
	RoleBacklog = "backlog"

	SourceRetro = "retro "

	sourceLayout = "2 Jan"
	notePrefix   = "fn_"
	longHash     = 8
	mostIdea     = 120
)

type Team map[string][]string

func (d Day) Source() string {
	date, err := time.Parse(DateLayout, d.Date)
	if err != nil {
		return SourceRetro + d.Date
	}
	return SourceRetro + date.Format(sourceLayout)
}

func (d Day) decided(team Team) (lessons []Lesson, ideas []Idea) {
	if d.Council == nil || d.Council.Talk == nil {
		return nil, nil
	}
	for _, t := range d.Council.Talk.Topics {
		if t.State != council.TopicAgreed {
			continue
		}
		i := slices.IndexFunc(t.Proposals, func(p council.Proposal) bool { return p.N == t.Chosen })
		if i < 0 {
			continue
		}
		for _, act := range t.Proposals[i].Acts {
			text := texts.Clip(strings.TrimSpace(act.Text), MostNoteChars)
			if act.Role == RoleBacklog {
				ideas = append(ideas, Idea{Topic: t.ID, Text: text})
				continue
			}
			l := Lesson{Key: hashOf(longHash, d.ID, t.ID, act.Role), Topic: t.ID, Role: act.Role, Text: text}
			for _, agent := range team[act.Role] {
				if l.Notes == nil {
					l.Notes = map[string]string{}
				}
				l.Notes[agent] = notePrefix + hashOf(longHash, l.Key, agent)
			}
			lessons = append(lessons, l)
		}
	}
	return lessons, ideas
}

func (d Day) ideaMark(i Idea) string {
	return "(" + d.ID + "/" + i.Topic + ")"
}

func (d Day) ideaTask(i Idea, numbers map[string]string) (title, text string) {
	lines := []string{i.Text}
	if at := slices.IndexFunc(d.Topics, func(t Topic) bool { return t.ID == i.Topic }); at >= 0 {
		t := d.Topics[at]
		lines = append(lines, "Problem: "+t.Title)
		if t.Cause != "" {
			lines = append(lines, "Cause: "+t.Cause)
		}
		var cards []string
		for _, card := range t.Cards {
			if n := numbers[card]; n != "" {
				cards = append(cards, numberPrefix+n)
			}
		}
		if len(cards) > 0 {
			lines = append(lines, "Cards: "+strings.Join(cards, ", "))
		}
	}
	lines = append(lines, fmt.Sprintf("From the daily retro of %s %s", d.Date, d.ideaMark(i)))
	return texts.OneLine(i.Text, mostIdea), strings.Join(lines, "\n\n")
}

func agentsOf(lessons []Lesson) []string {
	in := map[string]bool{}
	for _, l := range lessons {
		for agent := range l.Notes {
			in[agent] = true
		}
	}
	return slices.Sorted(maps.Keys(in))
}

func addLessons(notes map[string][]memoryapi.Note, lessons []Lesson, source string, now time.Time) []Lesson {
	out := slices.Clone(lessons)
	for i := range out {
		l := &out[i]
		l.Notes, l.Left = maps.Clone(l.Notes), nil
		for _, agent := range slices.Sorted(maps.Keys(l.Notes)) {
			room, ok := MakeRoom(notes[agent])
			if !ok {
				delete(l.Notes, agent)
				l.Left = append(l.Left, agent)
				continue
			}
			notes[agent] = append(room, memoryapi.Note{ID: l.Notes[agent], Text: l.Text, Source: source, At: now, New: true})
		}
	}
	return out
}

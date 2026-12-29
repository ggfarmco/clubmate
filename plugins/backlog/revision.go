package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	seenPrefix = "f1:"
	seenDigits = 8

	fieldTitle       = "title"
	fieldDescription = "description"
	fieldStatus      = "status"
	fieldPriority    = "priority"
	fieldTags        = "tags"
	fieldNote        = "note"
	fieldHold        = "hold"
)

var (
	formFields  = []string{fieldTitle, fieldDescription, fieldStatus, fieldPriority, fieldTags, fieldNote, fieldHold}
	stateFields = []string{fieldStatus, fieldHold}
	rowFields   = []string{fieldStatus, fieldHold, fieldPriority}
)

type edit struct {
	seen    string
	request string
	writes  []string
}

func (e edit) finish(list []pluginsdk.Applied, now time.Time) []pluginsdk.Applied {
	return pluginsdk.FinishApplied(pluginsdk.StartApplied(list, e.request, now), e.request)
}

func (t *Task) field(name string) any {
	if t.real != nil {
		t = t.real
	}
	switch name {
	case fieldTitle:
		return t.Title
	case fieldDescription:
		return t.Description
	case fieldStatus:
		return t.Status
	case fieldPriority:
		return t.Priority
	case fieldTags:
		return strings.Join(t.Tags, " ")
	case fieldNote:
		return t.Note
	case fieldHold:
		held := []string{t.ClaimedBy, "", ""}
		if t.Board != nil {
			held[1] = t.Board.Card
		}
		if t.Discussion != nil {
			held[2] = t.Discussion.Session
		}
		return held
	}
	return nil
}

func markOf(value any) string {
	sum, err := pluginsdk.Seen(value)
	if err != nil {
		return ""
	}
	return sum[:seenDigits]
}

func seenOf(t *Task, names ...string) string {
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+"="+markOf(t.field(name)))
	}
	return seenPrefix + strings.Join(parts, ";")
}

func readSeen(seen string) (map[string]string, bool) {
	rest, ok := strings.CutPrefix(seen, seenPrefix)
	if !ok {
		return nil, false
	}
	marks := map[string]string{}
	for part := range strings.SplitSeq(rest, ";") {
		if name, mark, ok := strings.Cut(part, "="); ok {
			marks[name] = mark
		}
	}
	return marks, true
}

func seenAgain(t *Task, seen string) string {
	marks, ok := readSeen(seen)
	if !ok {
		return ""
	}
	found, _ := readSeen(t.found)
	parts := make([]string, 0, len(marks))
	for _, name := range formFields {
		mark := marks[name]
		if mark == "" {
			continue
		}
		if mark == found[name] {
			mark = markOf(t.field(name))
		}
		parts = append(parts, name+"="+mark)
	}
	return seenPrefix + strings.Join(parts, ";")
}

func (t *Task) unseen(marks map[string]string, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool {
		return marks[name] != "" && marks[name] != markOf(t.field(name))
	})
}

func unmarked(marks map[string]string, names ...string) error {
	for _, name := range names {
		if marks[name] == "" {
			return fmt.Errorf("invalid_params: seen has no mark of %s, which this changes", name)
		}
	}
	return nil
}

func staleTask(t Task) error {
	return pluginsdk.Stale(fmt.Errorf("%w: #%d", errTaskChanged, t.ID), map[string]string{
		fieldTitle: t.Title, fieldDescription: t.Description, fieldStatus: t.Status, fieldPriority: t.Priority, tagsField: strings.Join(t.Tags, ", "), fieldNote: t.Note,
		"seen": seenOf(&t, formFields...),
	})
}

func (a *commandArgs) keepEdited(t *Task, see sight) error {
	marks, ok := readSeen(a.Seen)
	if !ok {
		return nil
	}
	edited := func(name string, mine any) (bool, error) {
		if err := unmarked(marks, name); err != nil {
			return false, err
		}
		mark := markOf(mine)
		switch now := markOf(t.field(name)); {
		case mark == marks[name], mark == now:
			return false, nil
		case now != marks[name]:
			return false, staleTask(see.task(*t))
		}
		return true, nil
	}
	for name, value := range map[string]**string{fieldTitle: &a.Title, fieldDescription: &a.Description, fieldStatus: &a.Status, fieldPriority: &a.Priority, fieldNote: &a.Note} {
		if *value == nil {
			continue
		}
		mine := **value
		if name == fieldTitle {
			mine = strings.TrimSpace(mine)
		}
		keep, err := edited(name, mine)
		if err != nil {
			return err
		}
		if !keep {
			*value = nil
		}
	}
	if a.Status != nil {
		if err := unmarked(marks, fieldHold); err != nil {
			return err
		}
		if t.unseen(marks, fieldHold) {
			return staleTask(see.task(*t))
		}
	}
	if a.Tags == nil {
		return nil
	}
	tags, err := cleanTags(*a.Tags)
	if err != nil {
		return err
	}
	keep, err := edited(fieldTags, strings.Join(tags, " "))
	if !keep {
		a.Tags = nil
	}
	return err
}

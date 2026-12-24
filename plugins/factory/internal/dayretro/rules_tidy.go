package dayretro

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/plugins/internal/memoryapi"
)

const (
	DoChange = "change"
	DoMerge  = "merge"
	DoMove   = "move"
	DoRemove = "remove"
	DoLesson = "lesson"
	DoIdea   = "idea"

	NotNeeded = "not needed:"

	SourceTidy = "cleanup "

	MostTidyItems = 100

	mostTidyOps = 2000
	mostWhy     = 300
)

type tidied struct {
	Items   []TidyItem
	Notes   map[string][]memoryapi.Note
	Images  map[string][]Image
	Sizes   map[string]Size
	Lessons []Lesson
	Left    []string
	Own     int
	faults  []string
}

type tidyDraft struct {
	mem     memory
	day     Day
	at      time.Time
	next    map[string][]memoryapi.Note
	rowOf   map[string]string
	added   map[string][]string
	left    map[string]bool
	lessons []Lesson
}

func SizeOf(before, after []memoryapi.Note) Size {
	had, saw := lessonsSeen(before)
	has, sees := lessonsSeen(after)
	return Size{Before: LessonChars(before), After: LessonChars(after), Had: had, Saw: saw, Has: has, Sees: sees}
}

func (mem memory) checkItems(given []TidyItem, read tidyRead, exists func(path string) bool) ([]TidyItem, []string) {
	var out []TidyItem
	var bad []string
	if len(given) > MostTidyItems {
		return nil, []string{fmt.Sprintf("there are %d items, give at most %d in one call", len(given), MostTidyItems)}
	}
	for _, it := range given {
		next, faults := mem.checkItem(it, read, exists)
		if slices.ContainsFunc(out, func(o TidyItem) bool { return o.Note == next.Note }) {
			faults = append(faults, "it stands twice in this call")
		}
		for _, fault := range faults {
			bad = append(bad, fmt.Sprintf("%s %s: %s", cmp.Or(next.Do, "item"), next.Note, fault))
		}
		out = append(out, next)
	}
	return out, bad
}

func (mem memory) checkItem(it TidyItem, read tidyRead, exists func(path string) bool) (TidyItem, []string) {
	for _, s := range []*string{&it.Note, &it.Do, &it.Into, &it.To, &it.Text, &it.Why, &it.Proof} {
		*s = strings.TrimSpace(*s)
	}
	r, ok := mem.row(it.Note)
	switch {
	case !ok:
		return it, []string{mem.unknown(it.Note)}
	case r.fixed:
		return it, []string{"the user brought this lesson back, so it stays as it is"}
	case !mem.unchanged(r, read):
		return it, []string{"it is not in your input or it changed since, so leave it as it is"}
	}
	var bad []string
	size := func(name, text string, most int, needed bool) {
		n := utf8.RuneCountInString(text)
		switch {
		case n > most:
			bad = append(bad, fmt.Sprintf("%s has %d characters, the limit is %d", name, n, most))
		case n == 0 && needed:
			bad = append(bad, name+" is missing")
		}
	}
	none := func(name, value string) {
		if value != "" {
			bad = append(bad, it.Do+" takes no "+name)
		}
	}
	size("why", it.Why, mostWhy, true)
	switch it.Do {
	case DoChange:
		size("text", it.Text, MostNoteChars, true)
	case DoMove, DoIdea:
		size("text", it.Text, MostNoteChars, false)
	case DoLesson:
		size("text", it.Text, MostNoteChars, true)
		if !r.own {
			bad = append(bad, "it is a lesson already")
		}
	case DoMerge, DoRemove:
		none("text", it.Text)
	default:
		return it, append(bad, fmt.Sprintf("do is change, merge, move, remove, lesson or idea, not %q", it.Do))
	}
	if r.own && (it.Do == DoChange || it.Do == DoMove) {
		bad = append(bad, "it is an own note of an agent: make a lesson of it, merge it, remove it or leave it")
	}
	if it.Do == DoMove || it.Do == DoLesson {
		if _, known := mem.team[it.To]; !known {
			bad = append(bad, fmt.Sprintf("there is no role %q", it.To))
		} else if it.Do == DoMove && it.To == r.role {
			bad = append(bad, "it is in the list of "+it.To+" already")
		}
	} else {
		none("to", it.To)
	}
	switch {
	case it.Do != DoMerge && it.Do != DoRemove:
		none("into", it.Into)
	case it.Into == "" && it.Do == DoMerge:
		bad = append(bad, "into is missing")
	case it.Into == it.Note:
		bad = append(bad, "into is the note itself")
	case it.Into != "":
		if _, known := mem.row(it.Into); !known {
			bad = append(bad, "into: "+mem.unknown(it.Into))
		}
	}
	if it.Do != DoRemove {
		none("proof", it.Proof)
		return it, bad
	}
	why, unneeded := cutFold(it.Why, NotNeeded)
	switch {
	case it.Proof != "" && !exists(it.Proof):
		bad = append(bad, fmt.Sprintf("proof: the repository has no file %q", it.Proof))
	case it.Into == "" && it.Proof == "" && (!unneeded || why == ""):
		bad = append(bad, fmt.Sprintf("name the lesson that says the same (into), the file that shows that it is out of date (proof), or start why with %q", NotNeeded))
	case unneeded:
		it.Why = why
	}
	return it, bad
}

func (mem memory) unknown(id string) string {
	for agent, notes := range mem.notes {
		if i := slices.IndexFunc(notes, func(n memoryapi.Note) bool { return n.ID == id }); i >= 0 && notes[i].Source == SourceUser {
			return fmt.Sprintf("%q is a note of the user, it stays as it is", id)
		}
		for _, r := range mem.rows {
			if r.copies[agent] == id && id != "" {
				return fmt.Sprintf("%q is a copy of %s, name that id", id, r.ID)
			}
		}
	}
	return fmt.Sprintf("there is no lesson or own note %q", id)
}

func (mem memory) unchanged(r lessonRow, read tidyRead) bool {
	for agent, id := range r.copies {
		if read.Notes[id] != noteMark(mem.note(agent, id)) {
			return false
		}
	}
	return true
}

func (mem memory) standing(items []TidyItem, read tidyRead) []TidyItem {
	moved := map[string]bool{}
	group := func(it TidyItem) string { return cmp.Or(it.Into, it.Note) }
	for _, it := range items {
		for _, id := range []string{it.Note, it.Into} {
			r, ok := mem.row(id)
			if id != "" && (!ok || !mem.unchanged(r, read)) || ok && id == it.Note && r.fixed {
				moved[group(it)] = true
			}
		}
		if _, known := mem.team[it.To]; it.To != "" && !known {
			moved[group(it)] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(items), func(it TidyItem) bool { return moved[group(it)] })
}

func (mem memory) tidied(d Day, plan []TidyItem, read tidyRead) tidied {
	items := mem.standing(plan, read)
	dr := tidyDraft{mem: mem, day: d, at: d.Times[StageTidy].Truncate(time.Millisecond), next: map[string][]memoryapi.Note{}, rowOf: map[string]string{}, added: map[string][]string{}, left: map[string]bool{}}
	out := tidied{Items: items, Notes: dr.next, Images: map[string][]Image{}, Sizes: map[string]Size{}}
	for agent, notes := range mem.notes {
		dr.next[agent] = slices.Clone(notes)
		if mem.fixedChars(agent) > PromptChars {
			dr.left[agent] = true
			out.Left = append(out.Left, agent)
		}
	}
	slices.Sort(out.Left)
	for _, r := range mem.rows {
		i := slices.IndexFunc(items, func(it TidyItem) bool { return it.Note == r.ID })
		switch {
		case i >= 0:
			dr.do(r, items[i])
		case !r.own && !r.fixed && mem.unchanged(r, read):
			dr.place(r, r.role, r.Text, false)
		}
	}
	for _, it := range items {
		j := slices.IndexFunc(items, func(o TidyItem) bool { return o.Note == it.Into })
		target, _ := mem.row(it.Into)
		switch {
		case it.Into != "" && j >= 0 && items[j].goes():
			out.faults = append(out.faults, fmt.Sprintf("%s %s: into names %s, but the plan takes that one away", it.Do, it.Note, it.Into))
		case target.own && j < 0:
			out.faults = append(out.faults, fmt.Sprintf("%s %s: into names the own note %s, which goes away: make a lesson of it too, or name a lesson", it.Do, it.Note, it.Into))
		case it.To != "" && !slices.ContainsFunc(mem.team[it.To], func(agent string) bool { return !dr.left[agent] }):
			out.faults = append(out.faults, fmt.Sprintf("%s %s: no agent of the role %s has room for a lesson", it.Do, it.Note, it.To))
		}
	}
	ops := 0
	for _, agent := range slices.Sorted(maps.Keys(dr.next)) {
		ops += len(images(mem.notes[agent], dr.next[agent], dr.rowOf))
	}
	if ops > mostTidyOps {
		out.faults = append(out.faults, fmt.Sprintf("the plan changes %d notes, the limit is %d", ops, mostTidyOps))
	}
	for _, agent := range slices.Sorted(maps.Keys(dr.next)) {
		before := mem.notes[agent]
		after := dr.next[agent]
		if read.Own {
			all, kept := len(after), DropReadNotes(after, read.At, mostTidyOps-ops)
			after = slices.DeleteFunc(slices.Clone(after), func(n memoryapi.Note) bool {
				r, _ := mem.row(n.ID)
				return !r.fixed && indexNote(kept, n.ID) < 0
			})
			ops += all - len(after)
		}
		after, fits := dr.fit(agent, after)
		if !fits {
			out.faults = append(out.faults, fmt.Sprintf("%s would have more than %d notes", agent, MostNotes))
		}
		dr.next[agent] = after
		size := SizeOf(before, after)
		if !dr.left[agent] && !SeesAll(after) {
			out.faults = append(out.faults, fmt.Sprintf("%s has %d characters of lessons and notes of the user, the limit is %d: take away %d", agent, size.After, PromptChars, size.After-PromptChars))
		}
		list := images(before, after, dr.rowOf)
		if len(list) > 0 {
			out.Images[agent] = list
		}
		if size.Had > 0 || size.Has > 0 || len(list) > 0 {
			out.Sizes[agent] = size
		}
		for _, img := range list {
			if img.After == nil && img.Before.Source == SourceSelf {
				out.Own++
			}
		}
	}
	out.Lessons = dr.lessons
	return out
}

func (it TidyItem) goes() bool {
	return it.Do == DoMerge || it.Do == DoRemove || it.Do == DoIdea
}

func (dr *tidyDraft) do(r lessonRow, it TidyItem) {
	switch it.Do {
	case DoChange:
		dr.place(r, r.role, it.Text, it.Text != r.Text || len(r.drift) > 0)
		return
	case DoMove, DoLesson:
		moved := r
		moved.key, moved.known = "", nil
		if it.Do == DoLesson {
			moved.copies = nil
		}
		for agent, id := range r.copies {
			if it.Do == DoLesson || !slices.Contains(dr.mem.team[it.To], agent) {
				dr.remove(agent, id, r.ID)
			}
		}
		text := cmp.Or(it.Text, r.Text)
		dr.place(moved, it.To, text, it.Do == DoLesson || text != r.Text)
		return
	}
	for agent, id := range r.copies {
		dr.remove(agent, id, r.ID)
	}
}

func (dr *tidyDraft) place(r lessonRow, role, text string, changed bool) {
	n := memoryapi.Note{Text: text, Source: r.Source, Run: r.Run, At: r.At}
	if changed {
		n.Source, n.Run, n.At = SourceTidy+strings.TrimPrefix(dr.day.Source(), SourceRetro), "", dr.at
	}
	ids, fresh := maps.Clone(r.known), false
	if ids == nil {
		ids = map[string]string{}
	}
	for agent, id := range r.copies {
		if !slices.Contains(dr.mem.team[role], agent) && r.role != role {
			continue
		}
		ids[agent] = id
		if changed {
			n.ID = id
			dr.put(agent, n, r.ID)
		}
	}
	for _, agent := range dr.mem.team[role] {
		if ids[agent] != "" || dr.left[agent] {
			continue
		}
		if _, known := dr.next[agent]; !known {
			continue
		}
		n.ID = notePrefix + hashOf(longHash, dr.day.ID, r.ID, agent)
		ids[agent], fresh = n.ID, true
		dr.put(agent, n, r.ID)
		dr.added[agent] = append(dr.added[agent], n.ID)
	}
	if fresh || r.key == "" && len(ids) > 1 {
		dr.lessons = append(dr.lessons, Lesson{Key: cmp.Or(r.key, hashOf(longHash, dr.day.ID, r.ID, role)), Role: role, Notes: ids})
	}
}

func (dr *tidyDraft) put(agent string, n memoryapi.Note, row string) {
	dr.rowOf[n.ID] = row
	i := slices.IndexFunc(dr.next[agent], func(o memoryapi.Note) bool { return o.ID == n.ID })
	if i < 0 {
		dr.next[agent] = append(dr.next[agent], n)
		return
	}
	dr.next[agent][i] = n
}

func (dr *tidyDraft) remove(agent, id, row string) {
	dr.rowOf[id] = row
	dr.next[agent] = slices.DeleteFunc(dr.next[agent], func(n memoryapi.Note) bool { return n.ID == id })
}

func (dr *tidyDraft) fit(agent string, notes []memoryapi.Note) ([]memoryapi.Note, bool) {
	if len(notes) <= MostNotes {
		return notes, true
	}
	notes, ok := MakeRoom(notes)
	for _, id := range slices.Backward(dr.added[agent]) {
		if len(notes) <= MostNotes {
			break
		}
		notes = slices.DeleteFunc(notes, func(n memoryapi.Note) bool { return n.ID == id })
		for _, l := range dr.lessons {
			if l.Notes[agent] == id {
				delete(l.Notes, agent)
			}
		}
	}
	return notes, ok
}

func (mem memory) fixedChars(agent string) int {
	chars := 0
	for _, n := range mem.notes[agent] {
		if n.Source == SourceUser {
			chars += len([]rune(n.Text))
		}
	}
	for _, r := range mem.rows {
		if id := r.copies[agent]; id != "" && r.fixed && !r.own {
			chars += len([]rune(mem.note(agent, id).Text))
		}
	}
	return chars
}

func images(before, after []memoryapi.Note, rowOf map[string]string) []Image {
	var out []Image
	for _, n := range before {
		i := slices.IndexFunc(after, func(o memoryapi.Note) bool { return o.ID == n.ID })
		switch {
		case i < 0:
			out = append(out, Image{Note: n.ID, Row: rowOf[n.ID], Before: &n})
		case !SameNote(n, after[i]):
			next := after[i]
			out = append(out, Image{Note: n.ID, Row: rowOf[n.ID], Before: &n, After: &next})
		}
	}
	for _, n := range after {
		if !slices.ContainsFunc(before, func(o memoryapi.Note) bool { return o.ID == n.ID }) {
			out = append(out, Image{Note: n.ID, Row: rowOf[n.ID], After: &n})
		}
	}
	return out
}

func lessonsSeen(notes []memoryapi.Note) (had, saw int) {
	for _, n := range notes {
		if isLesson(n) {
			had++
		}
	}
	for _, n := range ShownNotes(notes) {
		if isLesson(n) {
			saw++
		}
	}
	return had, saw
}

func SeesAll(notes []memoryapi.Note) bool {
	own := func(n memoryapi.Note) bool { return n.Source == SourceSelf }
	return len(slices.DeleteFunc(ShownNotes(notes), own)) == len(slices.DeleteFunc(slices.Clone(notes), own))
}

func isLesson(n memoryapi.Note) bool {
	return n.Source != SourceUser && n.Source != SourceSelf
}

func cutFold(text, prefix string) (string, bool) {
	if len(text) < len(prefix) || !strings.EqualFold(text[:len(prefix)], prefix) {
		return text, false
	}
	return strings.TrimSpace(text[len(prefix):]), true
}

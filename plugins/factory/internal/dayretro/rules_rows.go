package dayretro

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"clubmate/plugins/internal/memoryapi"
)

const (
	GroupUnneeded = "unneeded"
	GroupWritten  = "written"
	GroupMerged   = "merged"
	GroupMoved    = "moved"
	GroupIdea     = "idea"
	GroupChanged  = "changed"
	GroupKept     = "kept"
)

var TidyGroups = []string{GroupUnneeded, GroupWritten, GroupMerged, GroupMoved, GroupIdea, GroupChanged, GroupKept}

type TidyRow struct {
	Key   string
	Group string
	Text  string
	Notes map[string]string
	Given []string
	Why   string
	Proof string
	To    string
	Now   string
	Back  time.Time
	Added bool
}

func HasNoRoom(notes []memoryapi.Note, text string, now time.Time) bool {
	return !SeesAll(append(slices.Clone(notes), memoryapi.Note{Text: text, At: now}))
}

func TidyRows(agents []string, t Tidy, plan []TidyItem, images map[string][]Image, notes map[string][]memoryapi.Note, at time.Time) []TidyRow {
	items := map[string]TidyItem{}
	place := map[string]int{}
	for i, item := range plan {
		items[item.Note], place[item.Note] = item, i
	}
	rows, fresh, touched := map[string]TidyRow{}, map[string]TidyRow{}, map[string]bool{}
	given, copied := map[string][]string{}, map[string]bool{}
	for _, agent := range agents {
		for _, img := range images[agent] {
			key := cmp.Or(img.Row, img.Note)
			item, into := items[key], rows
			if img.Before == nil {
				into = fresh
				given[key] = append(given[key], agent)
				copied[agent+"/"+img.Note] = true
			}
			group := groupOf(item, img)
			if group == "" {
				continue
			}
			touched[agent+"/"+img.Note] = true
			r, known := into[key]
			if !known {
				r = TidyRow{Key: key, Group: group, Text: img.text(), Notes: map[string]string{}, Why: item.Why, Proof: item.Proof, To: item.To, Now: nowText(item, img, images, notes), Added: img.Before == nil}
			}
			if !r.Added {
				r.Notes[agent] = img.Note
			}
			if back := t.Back[img.Note]; back.After(r.Back) {
				r.Back = back
			}
			into[key] = r
		}
	}
	for key, r := range fresh {
		if _, known := rows[key]; !known {
			r.Notes = hadBefore(key, images)
			rows[key] = r
		}
	}
	for key, r := range rows {
		r.Given = slices.DeleteFunc(given[key], func(agent string) bool { return r.Notes[agent] != "" })
		rows[key] = r
	}
	out := slices.Collect(maps.Values(rows))
	for _, r := range keptRows(agents, touched, copied, notes, at) {
		place[r.Key] = len(plan) + len(place)
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y TidyRow) int {
		return cmp.Or(cmp.Compare(slices.Index(TidyGroups, x.Group), slices.Index(TidyGroups, y.Group)), cmp.Compare(place[x.Key], place[y.Key]), cmp.Compare(x.Key, y.Key))
	})
	return out
}

func SameLessons(agents []string, notes map[string][]memoryapi.Note, at time.Time) bool {
	var first map[string]bool
	for _, agent := range agents {
		have := map[string]bool{}
		for _, n := range notes[agent] {
			if isLesson(n) && !n.At.After(at) {
				have[n.Text] = true
			}
		}
		if first != nil && !maps.Equal(first, have) {
			return false
		}
		first = have
	}
	return true
}

func groupOf(item TidyItem, img Image) string {
	own := img.Before != nil && img.Before.Source == SourceSelf
	switch {
	case img.Before == nil && (img.After == nil || item.Do == ""):
		return ""
	case img.After != nil && img.Before != nil && img.Before.Text == img.After.Text && !own:
		return ""
	case img.After != nil:
		return GroupChanged
	case item.Do == DoIdea:
		return GroupIdea
	case own:
		return ""
	case item.Do == DoMove:
		return GroupMoved
	case item.Do == DoMerge || item.Into != "":
		return GroupMerged
	case item.Proof != "":
		return GroupWritten
	}
	return GroupUnneeded
}

func hadBefore(row string, images map[string][]Image) map[string]string {
	out := map[string]string{}
	for agent, list := range images {
		for _, img := range list {
			if img.Before != nil && cmp.Or(img.Row, img.Note) == row {
				out[agent] = img.Note
			}
		}
	}
	return out
}

func (img Image) text() string {
	if img.Before != nil {
		return img.Before.Text
	}
	return img.After.Text
}

func nowText(item TidyItem, img Image, images map[string][]Image, notes map[string][]memoryapi.Note) string {
	if img.Before != nil && img.After != nil {
		return img.After.Text
	}
	if item.Do == DoMove || item.Do == DoIdea {
		return item.Text
	}
	if item.Into == "" {
		return ""
	}
	for _, list := range images {
		for _, other := range list {
			if other.After != nil && (other.Note == item.Into || other.Row == item.Into) {
				return other.After.Text
			}
		}
	}
	for _, list := range notes {
		if i := slices.IndexFunc(list, func(n memoryapi.Note) bool { return n.ID == item.Into }); i >= 0 {
			return list[i].Text
		}
	}
	return ""
}

func keptRows(agents []string, touched, copied map[string]bool, notes map[string][]memoryapi.Note, at time.Time) []TidyRow {
	var out []TidyRow
	seen := map[string]int{}
	for _, agent := range agents {
		for _, n := range RankNotes(notes[agent]) {
			if !isLesson(n) || touched[agent+"/"+n.ID] || n.At.After(at) {
				continue
			}
			i, known := seen[n.Text]
			if !known {
				i = len(out)
				seen[n.Text] = i
				out = append(out, TidyRow{Key: n.ID, Group: GroupKept, Text: n.Text, Notes: map[string]string{}})
			}
			if copied[agent+"/"+n.ID] {
				out[i].Given = append(out[i].Given, agent)
				continue
			}
			out[i].Notes[agent] = n.ID
		}
	}
	return out
}

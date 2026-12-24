package dayretro

import (
	"cmp"
	"slices"
	"time"

	"clubmate/plugins/internal/memoryapi"
)

const (
	SourceUser = "you"
	SourceSelf = "own note"

	PromptChars   = 12000
	MostNoteChars = 1000
	MostNotes     = 200
)

func ShownNotes(notes []memoryapi.Note) []memoryapi.Note {
	ranked := RankNotes(notes)
	total := 0
	for i, n := range ranked {
		total += len([]rune(n.Text))
		if total > PromptChars {
			return ranked[:i]
		}
	}
	return ranked
}

func RankNotes(notes []memoryapi.Note) []memoryapi.Note {
	ranked := slices.Clone(notes)
	slices.SortStableFunc(ranked, func(x, y memoryapi.Note) int {
		return cmp.Or(cmp.Compare(noteRank(x), noteRank(y)), y.At.Compare(x.At))
	})
	return ranked
}

func MakeRoom(notes []memoryapi.Note) ([]memoryapi.Note, bool) {
	for len(notes) >= MostNotes {
		oldest := -1
		for i, n := range notes {
			if n.Source == SourceSelf && (oldest < 0 || n.At.Before(notes[oldest].At)) {
				oldest = i
			}
		}
		if oldest < 0 {
			return notes, false
		}
		notes = slices.Delete(notes, oldest, oldest+1)
	}
	return notes, true
}

func DropReadNotes(notes []memoryapi.Note, read time.Time, most int) []memoryapi.Note {
	carried := ShownNotes(notes)
	return slices.DeleteFunc(slices.Clone(notes), func(n memoryapi.Note) bool {
		if most <= 0 || n.Source != SourceSelf || !n.At.Before(read) || slices.ContainsFunc(carried, func(c memoryapi.Note) bool { return c.ID == n.ID }) {
			return false
		}
		most--
		return true
	})
}

func LessonChars(notes []memoryapi.Note) int {
	chars := 0
	for _, n := range notes {
		if n.Source != SourceSelf {
			chars += len([]rune(n.Text))
		}
	}
	return chars
}

func SameNote(x, y memoryapi.Note) bool {
	at := x.At.Equal(y.At)
	x.At, y.At = time.Time{}, time.Time{}
	return at && x == y
}

func noteRank(n memoryapi.Note) int {
	switch n.Source {
	case SourceUser:
		return 0
	case SourceSelf:
		return 2
	}
	return 1
}

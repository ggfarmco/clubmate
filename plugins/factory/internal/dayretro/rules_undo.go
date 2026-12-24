package dayretro

import (
	"slices"
	"time"

	"clubmate/plugins/internal/memoryapi"
)

type undone struct {
	notes []memoryapi.Note
	back  []string
	kept  []string
}

func undoAll(notes []memoryapi.Note, list []Image, back map[string]time.Time) undone {
	out := undone{notes: slices.Clone(notes)}
	var gone []memoryapi.Note
	for _, img := range list {
		i := indexNote(out.notes, img.Note)
		same := i >= 0 && img.After != nil && SameNote(out.notes[i], *img.After)
		switch {
		case img.Before == nil && same:
			out.notes = slices.Delete(out.notes, i, i+1)
			out.back = append(out.back, img.Note)
		case img.Before == nil && i < 0:
		case img.Before != nil && (same || i >= 0 && !back[img.Note].IsZero() && sameWords(out.notes[i], *img.Before)):
			out.notes[i] = *img.Before
			out.back = append(out.back, img.Note)
		case i < 0 && img.After == nil:
			gone = append(gone, *img.Before)
		default:
			out.kept = append(out.kept, img.Note)
		}
	}
	for _, n := range RankNotes(gone) {
		if len(out.notes) >= MostNotes {
			out.kept = append(out.kept, n.ID)
			continue
		}
		out.notes = append(out.notes, n)
		out.back = append(out.back, n.ID)
	}
	return out
}

func undoSome(notes []memoryapi.Note, list []Image, ids []string, now time.Time) undone {
	out := undone{notes: slices.Clone(notes)}
	for _, img := range list {
		if img.Before == nil || !slices.Contains(ids, img.Note) {
			continue
		}
		n := *img.Before
		n.At = now
		i := indexNote(out.notes, img.Note)
		switch {
		case i < 0 && img.After == nil && len(out.notes) < MostNotes:
			out.notes = append(out.notes, n)
		case i >= 0 && sameWords(out.notes[i], n):
		case i >= 0 && img.After != nil && SameNote(out.notes[i], *img.After):
			out.notes[i] = n
		default:
			out.kept = append(out.kept, img.Note)
			continue
		}
		out.back = append(out.back, img.Note)
	}
	return out
}

func indexNote(notes []memoryapi.Note, id string) int {
	return slices.IndexFunc(notes, func(n memoryapi.Note) bool { return n.ID == id })
}

func sameWords(x, y memoryapi.Note) bool {
	return x.Text == y.Text && x.Source == y.Source
}

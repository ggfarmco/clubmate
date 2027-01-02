package docthreads

import (
	"slices"
	"strings"

	"clubmate/pkg/texts"
)

// Seat is the place of a passage in the version of now. Nth says which of the Times passages with these words in its blocks it is, counted from
// zero, or -1 when only the words beside it can tell. The offsets of an older version say nothing here, so it has none.
type Seat struct {
	Place
	Nth   int `json:"nth"`
	Times int `json:"times,omitempty"`
}

// followed leads the passage of one version into a later one. at are its lines there. A passage that is gone has no words, no lines and only the
// block that stands before its old place.
func (s step) followed(place Place) (seat Seat, at span, ok bool) {
	if place.isGone() {
		seat, ok = s.gone(place)
		return seat, span{}, ok
	}
	was, ok := s.from.linesOf(place, true)
	if !ok {
		return Seat{}, span{}, false
	}
	if at, ok = s.keeps(place, was); !ok {
		return Seat{}, span{}, false
	}
	blocks, _ := s.from.blocks()
	which := -1
	for i, p := range passagesAt(passages(blocks, plain(place.Quote)), was, place.Cut) {
		if !p.isBeside(place) {
			continue
		}
		if which >= 0 {
			which = -1
			break
		}
		which = i
	}
	seat, ok = s.to.seat(place, at, which)
	return seat, at, ok
}

// seat describes a passage that stands in these lines. which tells the passages on the same lines apart, and is -1 when nobody knows.
func (s *sheet) seat(place Place, at span, which int) (Seat, bool) {
	seat := Seat{Place: place, Nth: -1}
	seat.Start, seat.End = 0, 0
	blocks, _ := s.blocks()
	first, last, ok := blocksOf(blocks, at)
	if !ok {
		return Seat{}, false
	}
	seat.First, seat.Last = first, last
	all := passages(blocks[seat.First:seat.Last+1], plain(place.Quote))
	seat.Times = len(all)
	here := passagesAt(all, at, place.Cut)
	if len(here) == 1 {
		which = 0
	}
	if which >= 0 && which < len(here) {
		seat.Nth = slices.Index(all, here[which])
	}
	return seat, true
}

// gone leads the place of a text that is not there any more.
func (s step) gone(place Place) (Seat, bool) {
	old, ok1 := s.from.blocks()
	blocks, ok2 := s.to.blocks()
	if !ok1 || !ok2 || place.Last < 0 || place.Last >= len(old) {
		return Seat{}, false
	}
	line, ok := seam(s.changes, old[place.Last].Last+1)
	if !ok {
		return Seat{}, false
	}
	block := blockBefore(blocks, line)
	return Seat{Place: Place{Kind: place.Kind, First: block, Last: block}}, true
}

// seam is where the border before a line stands after the changes. A change on one side of it does not touch it. Nothing writes into the file at
// this line, so it may be less sure than moved.
func seam(changes []texts.Hunk, line int) (int, bool) {
	shift := 0
	for _, h := range changes {
		switch {
		case h.A1 <= line:
			shift += h.B1 - h.B0 - (h.A1 - h.A0)
		case h.A0 < line:
			return h.B0, h.B0 == h.B1
		}
	}
	return line + shift, true
}

// standing marks how the passage stood in its own version. The page marks a new one itself, by the same rule.
func (s *sheet) standing(place Place) Place {
	blocks, ok := s.blocks()
	if !ok || place.Once || place.Many || place.isGone() {
		return place
	}
	found := passages(blocks, plain(place.Quote))
	beside := 0
	for _, p := range found {
		if p.isBeside(place) {
			beside++
		}
	}
	place.Once, place.Many = len(found) == 1, len(found) > 1
	place.Twin = place.Many && beside != 1
	return place
}

// isGone says that a change took the passage out of the document.
func (p Place) isGone() bool { return plain(p.Quote) == "" && p.Figure == "" }

// isBeside says that the words on both sides are those of the place. An empty side says nothing.
func (p passageAt) isBeside(place Place) bool {
	return strings.HasSuffix(bare(p.before), bare(place.Before)) && strings.HasPrefix(bare(p.after), bare(place.After))
}

// passagesAt are the passages on these lines. Of a passage that is cut only the beginning is known.
func passagesAt(all []passageAt, at span, isCut bool) []passageAt {
	return slices.DeleteFunc(slices.Clone(all), func(p passageAt) bool { return p.at.from != at.from || p.at.to != at.to && !isCut })
}

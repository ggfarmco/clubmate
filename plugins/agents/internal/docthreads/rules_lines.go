package docthreads

import (
	"slices"
	"strings"
	"unicode"

	"clubmate/pkg/docrender"
	"clubmate/pkg/texts"
)

// span is the lines [from, to) of one version of a document.
type span struct{ from, to int }

// linesOf finds the lines of a passage in the source: the paragraph, the items of a list, the rows of a table, the lines of code. numbered says
// that the place is from this very text, so the numbers of its blocks tell where to look, and the words beside it tell which one it is. Else the
// passage must stand exactly once in the document: a guess would change the text of somebody else's passage.
func linesOf(src string, place Place, numbered bool) (span, bool) {
	return sheetOf(src).linesOf(place, numbered)
}

func (s *sheet) linesOf(place Place, numbered bool) (span, bool) {
	blocks, ok := s.blocks()
	quote := plain(place.Quote)
	if !ok || quote == "" {
		return span{}, false
	}
	if numbered && place.First >= 0 && place.First <= place.Last && place.Last < len(blocks) {
		own := blocks[place.First : place.Last+1]
		if found := passages(own, quote); len(found) > 0 {
			at, ok := oneOf(found, place)
			if place.Cut {
				at.to = own[len(own)-1].Last + 1
			}
			return at, ok
		}
	}
	found := passages(blocks, quote)
	if len(found) != 1 || place.Cut {
		return span{}, false
	}
	return found[0].at, true
}

// passageAt is one place where the words of a passage stand, with the text of its blocks on each side.
type passageAt struct {
	at            span
	before, after string
}

// oneOf picks the place that has the same words beside it as the passage. An empty side is the edge of the block. Places on the same lines are
// one place. With more than one left nobody can tell.
func oneOf(found []passageAt, place Place) (span, bool) {
	isOne := func() bool {
		return len(found) > 0 && !slices.ContainsFunc(found, func(p passageAt) bool { return p.at != found[0].at })
	}
	if !isOne() {
		isEdge := func(beside, words string) bool { return bare(beside) != "" || bare(words) == "" }
		found = slices.DeleteFunc(found, func(p passageAt) bool {
			return !p.isBeside(place) || !isEdge(place.Before, p.before) || !isEdge(place.After, p.after)
		})
	}
	if !isOne() {
		return span{}, false
	}
	return found[0].at, true
}

// bare leaves the spaces out: the page has none between two cells of a table.
func bare(text string) string { return strings.Join(strings.Fields(text), "") }

// passages are all places of the quote over the smallest pieces of the blocks.
func passages(blocks []docrender.Block, quote string) (found []passageAt) {
	pieces := piecesOf(blocks)
	var words strings.Builder
	starts := make([]int, 0, len(pieces))
	for _, p := range pieces {
		starts = append(starts, words.Len())
		words.WriteString(p.Text + " ")
	}
	piece := func(pos int) docrender.Block {
		i, ok := slices.BinarySearch(starts, pos)
		if !ok {
			i--
		}
		return pieces[i]
	}
	all := words.String()
	for from := 0; ; {
		i := strings.Index(all[from:], quote)
		if i < 0 {
			return found
		}
		i += from
		end := i + len(quote)
		found = append(found, passageAt{at: span{piece(i).First, piece(end-1).Last + 1}, before: all[:i], after: all[end:]})
		from = i + 1
	}
}

// piecesOf has the text of each piece with single spaces, and no piece without words.
func piecesOf(blocks []docrender.Block) []docrender.Block {
	var out []docrender.Block
	for _, b := range blocks {
		if len(b.Parts) == 0 {
			b.Parts = []docrender.Block{b}
		}
		for _, p := range b.Parts {
			if p.Text = plain(p.Text); p.Text != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func plain(text string) string { return strings.Join(strings.Fields(text), " ") }

// step leads from one version of a document to a later one.
type step struct {
	from, to *sheet
	changes  []texts.Hunk
}

func stepOf(from, to *sheet) step {
	return step{from: from, to: to, changes: texts.Diff(from.lines, to.lines)}
}

// placeIn follows lines of one version into another. When a change touched them, they must stand there whole exactly once, and no copy of them
// may have stood in the old version: a copy that was there before is another passage, and not this one at a new place.
func placeIn(base, now string, at span) (span, bool) {
	return stepOf(sheetOf(base), sheetOf(now)).placeIn(at)
}

func (s step) placeIn(at span) (span, bool) {
	a, b := s.from.lines, s.to.lines
	if at.from < 0 || at.from >= at.to || at.to > len(a) {
		return span{}, false
	}
	if to, ok := moved(s.changes, at); ok {
		return to, true
	}
	lines := a[at.from:at.to]
	_, was := runOf(a, lines)
	found, times := runOf(b, lines)
	if was != 1 || times != 1 || blank(lines) {
		return span{}, false
	}
	return found, true
}

// led finds a passage of one version in a later one. Without its version (from is nil) the words have to stand there exactly once, and the page
// must have said that they did so before too: else the one that is left can be another passage.
func led(from, now *sheet, place Place) (span, bool) {
	if from == nil {
		if !place.Once {
			return span{}, false
		}
		return now.linesOf(place, false)
	}
	at, ok := from.linesOf(place, true)
	if !ok {
		return span{}, false
	}
	return stepOf(from, now).keeps(place, at)
}

// keeps follows a passage as placeIn does, and also over a change of the words beside it. Then the passage must have stood once in the document,
// stand once in the later one, and be in the lines that came instead of its own: the same words at another place are another passage.
func (s step) keeps(place Place, at span) (span, bool) {
	if to, ok := s.placeIn(at); ok {
		return to, true
	}
	old, ok1 := s.from.blocks()
	blocks, ok2 := s.to.blocks()
	quote := plain(place.Quote)
	if !ok1 || !ok2 || quote == "" || place.Cut || len(passages(old, quote)) != 1 {
		return span{}, false
	}
	found, in := passages(blocks, quote), across(s.changes, at)
	if len(found) != 1 || found[0].at.from >= in.to || found[0].at.to <= in.from {
		return span{}, false
	}
	return found[0].at, true
}

// across is where lines stand after the changes, with what came instead of them.
func across(changes []texts.Hunk, at span) span {
	out, shift, isHit := at, 0, false
	for _, h := range changes {
		grown := h.B1 - h.B0 - (h.A1 - h.A0)
		if h.A1 <= at.from {
			shift += grown
			continue
		}
		if h.A0 >= at.to {
			break
		}
		if !isHit {
			isHit, out.from = true, at.from+shift
			if h.A0 <= at.from {
				out.from = h.B0
			}
		}
		shift += grown
		out.to = at.to + shift
		if h.A1 >= at.to {
			out.to = h.B1
		}
	}
	if !isHit {
		return span{at.from + shift, at.to + shift}
	}
	return out
}

// runOf finds lines in a text, and says how often they stand there.
func runOf(text, lines []string) (found span, times int) {
	for i := 0; i+len(lines) <= len(text); i++ {
		if slices.Equal(text[i:i+len(lines)], lines) {
			found = span{i, i + len(lines)}
			times++
		}
	}
	return found, times
}

// stands says that lines of one version are in another one as they were. Lines that are gone stand where nobody wrote since.
func stands(base, now string, at span) bool {
	if at.from == at.to {
		_, ok := moved(texts.Diff(texts.Lines(base), texts.Lines(now)), at)
		return ok
	}
	_, ok := placeIn(base, now, at)
	return ok
}

// moved is where untouched lines stand after the changes. An empty span is the place of a text that is gone: a change that only borders on it
// touches it.
func moved(changes []texts.Hunk, at span) (span, bool) {
	shift := 0
	for _, h := range changes {
		if hits(h, at) {
			return span{}, false
		}
		if h.A1 <= at.from {
			shift += h.B1 - h.B0 - (h.A1 - h.A0)
		}
	}
	return span{at.from + shift, at.to + shift}, true
}

// hits says that a change touched these lines of its old text, or the border where a text is gone.
func hits(h texts.Hunk, at span) bool {
	return h.A0 < at.to && h.A1 > at.from || at.from == at.to && h.A0 <= at.from && h.A1 >= at.from
}

// ownChange is what happened to the passage of a request. Without hunks the author did not touch it.
type ownChange struct {
	// hunks are in the order of the document, and an undo takes back all of them. The one that touches the lines of the passage is its change.
	// With moved there is also the place where the passage stands now. Each other one is a place that lost a line to the passage, so there can
	// be two and more without moved.
	hunks []texts.Hunk
	// others counts the changes at other places.
	others int
	moved  bool
}

// ownOf picks the change of a passage out of all changes of a turn: what crosses its lines, and what was added beside it.
func ownOf(before, after string, at span) ownChange {
	a, b := texts.Lines(before), texts.Lines(after)
	changes := texts.Diff(a, b)
	if pair, ok := swapped(a, b, changes, at); ok {
		return ownChange{hunks: pair, others: len(changes) - 2, moved: true}
	}
	first, last := -1, -1
	for i, h := range changes {
		if touches(a, h, at) {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return ownChange{others: len(changes)}
	}
	own := texts.Hunk{A0: changes[first].A0, A1: changes[last].A1, B0: changes[first].B0, B1: changes[last].B1}
	rest := slices.Concat(changes[:first], changes[last+1:])
	all := []texts.Hunk{own}
	to, went := target(a, b, rest, own)
	if went {
		all = append(all, to)
		rest = slices.DeleteFunc(rest, func(h texts.Hunk) bool { return h == to })
	}
	all, rest = withSources(a, b, all, rest)
	return ownChange{hunks: all, others: len(rest), moved: went}
}

// withSources adds the places that lost a line to the own change. An undo of the passage alone would delete such a line from the file, since its
// old place does not have it any more. A line that the undo would lose was always taken out by one of the rest, so the search ends with no loss.
func withSources(a, b []string, own, rest []texts.Hunk) (all, others []texts.Hunk) {
	mine, theirs := map[string]int{}, map[string]int{}
	for _, h := range own {
		count(mine, a, b, h, 1)
	}
	for _, h := range rest {
		count(theirs, a, b, h, 1)
	}
	for {
		best, most := 0, 0
		for i, h := range rest {
			lines, back := map[string]int{}, 0
			count(lines, a, b, h, -1)
			for line, n := range lines {
				back += max(0, min(n, mine[line], -theirs[line]))
			}
			if back > most {
				best, most = i, back
			}
		}
		if most == 0 {
			slices.SortFunc(own, func(x, y texts.Hunk) int { return x.A0 - y.A0 })
			return own, rest
		}
		count(mine, a, b, rest[best], 1)
		count(theirs, a, b, rest[best], -1)
		own = append(own, rest[best])
		rest = slices.Delete(rest, best, best+1)
	}
}

// count adds to lines how many times a change put each line in, less how many times it took it out. A line with no letter and no digit, such as
// a fence or a rule, is the same text at many places and tells nothing.
func count(lines map[string]int, a, b []string, h texts.Hunk, sign int) {
	add := func(part []string, n int) {
		for _, line := range part {
			if strings.ContainsFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
				lines[strings.TrimSpace(line)] += n
			}
		}
	}
	add(b[h.B0:h.B1], sign)
	add(a[h.A0:h.A1], -sign)
}

func touches(a []string, h texts.Hunk, at span) bool {
	switch {
	case h.A0 != h.A1:
		return h.A0 < at.to && h.A1 > at.from
	case h.A0 > at.to:
		return blank(a[at.to:h.A0])
	case h.A0 < at.from:
		return blank(a[h.A0:at.from])
	}
	return true
}

// target is the one place that got exactly the lines that the passage lost, and lost nothing but what stands at the old place now. Two such
// places prove nothing.
func target(a, b []string, rest []texts.Hunk, own texts.Hunk) (texts.Hunk, bool) {
	lost := written(a[own.A0:own.A1])
	here := func(line string) bool { return slices.Contains(b[own.B0:own.B1], line) }
	away := func(line string) bool { return !here(line) }
	if len(lost) == 0 || slices.ContainsFunc(lost, here) {
		return texts.Hunk{}, false
	}
	var found []texts.Hunk
	for _, h := range rest {
		if slices.Equal(written(b[h.B0:h.B1]), lost) && !slices.ContainsFunc(written(a[h.A0:h.A1]), away) {
			found = append(found, h)
		}
	}
	if len(found) != 1 {
		return texts.Hunk{}, false
	}
	return found[0], true
}

// swapped sees a passage that changed places with its neighbour. The shortest change is then often the way of the neighbour, and the passage
// seems untouched. The two ways give the same text, so the pair is turned around: the passage went, and the neighbour stayed.
func swapped(a, b []string, changes []texts.Hunk, at span) ([]texts.Hunk, bool) {
	to, ok := moved(changes, at)
	if !ok {
		return nil, false
	}
	var found []texts.Hunk
	for i := range len(changes) - 1 {
		x, y := changes[i], changes[i+1]
		if x.A1 > at.from || y.A0 < at.to || !blank(a[x.A1:at.from]) || !blank(a[at.to:y.A0]) {
			continue
		}
		out, in := x, y
		if blank(a[x.A0:x.A1]) {
			out, in = y, x
		}
		from, into := core(a, span{out.A0, out.A1}), core(b, span{in.B0, in.B1})
		if from.from == from.to || !blank(a[in.A0:in.A1]) || !blank(b[out.B0:out.B1]) || !slices.Equal(a[from.from:from.to], b[into.from:into.to]) {
			continue
		}
		found = []texts.Hunk{{A0: min(x.A0, at.from), A1: from.from, B0: min(x.B0, to.from), B1: into.from}, {A0: from.to, A1: max(y.A1, at.to), B0: into.to, B1: max(y.B1, to.to)}}
	}
	return found, found != nil
}

// core takes the empty lines off both ends.
func core(lines []string, at span) span {
	for at.from < at.to && blank(lines[at.from:at.from+1]) {
		at.from++
	}
	for at.to > at.from && blank(lines[at.to-1:at.to]) {
		at.to--
	}
	return at
}

func written(lines []string) []string {
	return slices.DeleteFunc(slices.Clone(lines), func(line string) bool { return strings.TrimSpace(line) == "" })
}

func blank(lines []string) bool { return len(written(lines)) == 0 }

// restoreLines takes one change back: the lines of each own hunk become those of before again, and the rest of now stays byte for byte. It is
// false when somebody changed one of these places after the edit.
func restoreLines(before, after, now string, own []texts.Hunk) (string, bool) {
	if len(own) == 0 {
		return "", false
	}
	old, left, lines := texts.Lines(before), texts.Lines(after), texts.Lines(now)
	changes := texts.Diff(left, lines)
	var out []string
	done := 0
	for _, h := range own {
		at, ok := moved(changes, span{h.B0, h.B1})
		if !ok {
			return "", false
		}
		out = append(append(out, lines[done:at.from]...), old[h.A0:h.A1]...)
		done = at.to
		if n := len(out); n > 0 && done < len(lines) && !strings.HasSuffix(out[n-1], "\n") {
			// This was the end of the file, and somebody wrote behind it.
			out[n-1] += ending(lines)
		}
	}
	return strings.Join(append(out, lines[done:]...), ""), true
}

// standsNow is what stands today at the places that an edit changed, for a person who sees why an undo did not go.
func standsNow(after, now string, own []Lines) string {
	left, lines := texts.Lines(after), texts.Lines(now)
	changes := texts.Diff(left, lines)
	text := ""
	for _, h := range own {
		place := span{h.B0, h.B1}
		at, shift, grown := place, 0, 0
		for _, c := range changes {
			added := c.B1 - c.B0 - (c.A1 - c.A0)
			switch {
			case hits(c, place):
				at, grown = span{min(at.from, c.A0), max(at.to, c.A1)}, grown+added
			case c.A1 <= place.from:
				shift += added
			}
		}
		if at = (span{at.from + shift, at.to + shift + grown}); at.from >= 0 && at.from <= at.to && at.to <= len(lines) {
			text = joined(text, lines[at.from:at.to])
		}
	}
	return text
}

func ending(lines []string) string {
	if strings.HasSuffix(lines[0], "\r\n") {
		return "\r\n"
	}
	return "\n"
}

package docthreads

import (
	"slices"
	"strings"

	"clubmate/pkg/docrender"
	"clubmate/pkg/texts"
)

// The states of an edit, and of a batch of notes. A batch ends as answered.
const (
	EditWaiting  = "waiting"
	EditHanded   = "handed"
	EditWorking  = "working"
	EditSaved    = "saved"
	EditAnswered = "answered"
	EditFailed   = "failed"
	EditStopped  = "stopped"
	// EditUnread is work that is over while nobody can read the file.
	EditUnread  = "unread"
	EditNoRight = "noRight"
	EditUnsure  = "unsure"
	// EditOverlap and EditLost stopped before the author: another request changed the passage, or it is not there any more.
	EditOverlap   = "overlap"
	EditLost      = "lost"
	EditClosed    = "closed"
	EditCancelled = "cancelled"
	EditUndone    = "undone"
)

// editEvent is what can happen to a request. The over events come from the end of the turn, the done events from the call of the author.
type editEvent int

const (
	evHand editEvent = iota
	evCancel
	evOverlap
	evLost
	// evRefused is a check that could not read the file, or a session that did not take the request.
	evRefused
	evSent
	evBack
	evUnsent
	evUnsure
	evNoRight
	evClosed
	evRemoved
	evOverSaved
	evOverAnswered
	evOverUnread
	evFailed
	evStopped
	evDoneSaved
	evDoneAnswered
	evDoneUnread
	// evRead is a second look at a file that could not be read.
	evRead
	evReadSame
	// evAgain is a new place or a new session for a request that did not go out.
	evAgain
	evUndone
)

// editTable has each event, where it leads and from which states. What is not here changes nothing.
var editTable = map[editEvent]struct {
	to   string
	from []string
}{
	evHand:         {EditHanded, []string{EditWaiting}},
	evCancel:       {EditCancelled, []string{EditWaiting, EditHanded, EditNoRight, EditUnsure, EditOverlap, EditLost, EditClosed}},
	evOverlap:      {EditOverlap, []string{EditHanded}},
	evLost:         {EditLost, []string{EditHanded}},
	evRefused:      {EditFailed, []string{EditHanded}},
	evSent:         {EditWorking, []string{EditHanded, EditUnsure}},
	evBack:         {EditHanded, []string{EditWorking, EditUnsure}},
	evUnsent:       {EditFailed, []string{EditHanded, EditWorking, EditUnsure}},
	evUnsure:       {EditUnsure, []string{EditHanded, EditWorking}},
	evNoRight:      {EditNoRight, []string{EditHanded}},
	evClosed:       {EditClosed, []string{EditWaiting, EditHanded}},
	evRemoved:      {EditCancelled, []string{EditHanded, EditWorking, EditUnsure}},
	evOverSaved:    {EditSaved, []string{EditHanded, EditWorking, EditUnsure}},
	evOverAnswered: {EditAnswered, []string{EditHanded, EditWorking, EditUnsure}},
	evOverUnread:   {EditUnread, []string{EditHanded, EditWorking, EditUnsure}},
	evFailed:       {EditFailed, []string{EditHanded, EditWorking, EditUnsure}},
	evStopped:      {EditStopped, []string{EditHanded, EditWorking, EditUnsure}},
	evDoneSaved:    {EditSaved, []string{EditWorking, EditAnswered, EditFailed, EditStopped, EditUnsure, EditUnread}},
	evDoneAnswered: {EditAnswered, []string{EditWorking, EditFailed, EditStopped, EditUnsure, EditUnread}},
	evDoneUnread:   {EditUnread, []string{EditWorking, EditFailed, EditStopped, EditUnsure}},
	evRead:         {EditSaved, []string{EditUnread}},
	evReadSame:     {EditAnswered, []string{EditUnread}},
	evAgain:        {EditWaiting, []string{EditOverlap, EditLost, EditClosed}},
	evUndone:       {EditUndone, []string{EditSaved}},
}

// nextEdit is the whole table of the states of an edit and of a batch. ok is false when the event says nothing in this state.
func nextEdit(state string, e editEvent) (to string, ok bool) {
	row := editTable[e]
	if !slices.Contains(row.from, state) {
		return state, false
	}
	return row.to, true
}

// The buttons of an edit. The page draws them in this order, and the first is the main one.
const (
	ActCancel  = "cancel"
	ActOpen    = "openSession"
	ActAccept  = "accept"
	ActShow    = "show"
	ActUndo    = "undo"
	ActReply   = "reply"
	ActRetry   = "retry"
	ActAgain   = "again"
	ActCompare = "compare"
	ActView    = "original"
	ActPlace   = "place"
	ActChoose  = "choose"
)

// actsOf decides which buttons an edit has. waits is why the author does not go on: the way out is then in the session.
func actsOf(state, waits string) []string {
	switch state {
	case EditWaiting, EditHanded:
		if waits != "" {
			return []string{ActCancel, ActOpen}
		}
		return []string{ActCancel}
	case EditWorking:
		return []string{ActOpen}
	case EditSaved:
		return []string{ActAccept, ActShow, ActUndo, ActReply}
	case EditFailed, EditStopped, EditUnread:
		return []string{ActRetry}
	case EditUnsure:
		return []string{ActAgain, ActCancel}
	case EditNoRight:
		return []string{ActCancel}
	case EditOverlap:
		return []string{ActCompare, ActCancel}
	case EditLost:
		return []string{ActCompare, ActView, ActPlace, ActCancel}
	case EditClosed:
		return []string{ActChoose, ActCancel}
	}
	return nil
}

// pressFacts is all that decides which buttons of an edit work now.
type pressFacts struct {
	state, waits string
	// last says that the thread shows this edit, and open that the thread is open.
	last, open, accepted bool
	// fix is what another request to the author would get.
	fix string
	// readable says that the file after the work can still be told, and kept that the version with the passage is here.
	readable, kept bool
}

func factsOfEdit(t *Thread, e *Edit) pressFacts {
	last := t.lastEdit()
	return pressFacts{state: e.State, last: last != nil && last.ID == e.ID, open: t.State == StateOpen, accepted: !e.Accepted.IsZero()}
}

// pressesOf are the buttons of an edit that do something now. The screen draws them, and each handler asks here before it changes anything.
func pressesOf(f pressFacts) []string {
	if !f.last || !f.open || f.accepted {
		return nil
	}
	var out []string
	for _, act := range actsOf(f.state, f.waits) {
		switch {
		case act == ActView && !f.kept, act == ActRetry && f.state == EditUnread && !f.readable:
			continue
		case act != ActRetry && act != ActAgain || f.state == EditUnread || f.fix == "":
		case needsOpenAuthor(f.fix):
			act = ActChoose
		default:
			continue
		}
		out = append(out, act)
	}
	return out
}

// needsOpenAuthor says that a change needs another session: one that is open.
func needsOpenAuthor(code string) bool { return code == RefuseAuthorClosed || needsChoice(code) }

// holdsLine says that the next request of the document waits for this one.
func holdsLine(state string) bool {
	return state == EditWaiting || state == EditHanded || state == EditWorking
}

// watched says that the session still decides what becomes of the request.
func watched(state string) bool {
	return state == EditHanded || state == EditWorking || state == EditUnsure
}

// mayFix is empty when a change may be asked for. Words are checked as those of a question are.
func mayFix(f askFacts, closed, editing bool) string {
	switch code := mayAsk(f); {
	case code == "" && closed:
		return RefuseAuthorClosed
	case code == "" && editing:
		return RefuseEditing
	default:
		return code
	}
}

// eventOf is what the place of a request at its session means. ok is false when the place alone tells nothing: it is still new or over.
func eventOf(w Where) (e editEvent, ok bool) {
	switch w.Place {
	case PlaceQueued, PlaceAfterTool:
		return evBack, true
	case PlaceGoing:
		return evSent, true
	case PlaceUnsure:
		return evUnsure, true
	case PlaceNoRight:
		return evNoRight, true
	case PlaceRemoved:
		if w.Closed {
			return evClosed, true
		}
		return evRemoved, true
	case PlaceOver:
		return evUnsent, w.Unsent
	}
	return 0, false
}

// overEvent is how a request ended. ended is the end of its turn, and read and own say what the file tells.
func overEvent(done, failed, stopped, read, own bool) editEvent {
	switch {
	case failed:
		return evFailed
	case stopped:
		return evStopped
	case done && !read:
		return evDoneUnread
	case done && own:
		return evDoneSaved
	case done:
		return evDoneAnswered
	case !read:
		return evOverUnread
	case own:
		return evOverSaved
	}
	return evOverAnswered
}

// crossed says that an earlier edit changed the lines at: they still stood in its Before and do not in its After. to is what stands there since.
func crossed(base string, at span, before, after string) (to span, ok bool) {
	in, ok := placeIn(base, before, at)
	if !ok {
		return span{}, false
	}
	if _, ok := placeIn(before, after, in); ok {
		return span{}, false
	}
	return placeAfter(before, after, in, ownOf(before, after, in).hunks), true
}

// wentOut says that the author can have seen a request in this state.
func wentOut(state string) bool {
	switch state {
	case EditWaiting, EditHanded, EditOverlap, EditLost, EditNoRight, EditClosed:
		return false
	}
	return true
}

// inQueue says that the session can still have the prompt: in its queue, or among those of which nobody knows if they went out.
func inQueue(state string) bool { return watched(state) || state == EditNoRight }

// retriable says that another try may take the place of a request in this state.
func retriable(state string) bool {
	return state == EditFailed || state == EditStopped || state == EditUnsure
}

func linesFrom(hunks []texts.Hunk) []Lines {
	out := make([]Lines, 0, len(hunks))
	for _, h := range hunks {
		out = append(out, Lines(h))
	}
	return out
}

// sidesOf is the text of an own change before and after it. Places that are apart have an empty line between them.
func sidesOf(before, after string, own []Lines) (was, now string) {
	a, b := texts.Lines(before), texts.Lines(after)
	for _, h := range own {
		if h.A0 < 0 || h.A0 > h.A1 || h.A1 > len(a) || h.B0 < 0 || h.B0 > h.B1 || h.B1 > len(b) {
			return "", ""
		}
		was, now = joined(was, a[h.A0:h.A1]), joined(now, b[h.B0:h.B1])
	}
	return was, now
}

// wholeBlocks says that lines are blocks of the page from the first to the last: then they can be drawn by themselves.
func wholeBlocks(src string, own []Lines, side func(Lines) span) bool {
	blocks, ok := docrender.Blocks([]byte(src))
	lines := texts.Lines(src)
	return ok && !slices.ContainsFunc(own, func(h Lines) bool {
		at := side(h)
		if at.from < 0 || at.from > at.to || at.to > len(lines) {
			return true
		}
		at = core(lines, at)
		return at.from < at.to && (!slices.ContainsFunc(blocks, func(b docrender.Block) bool { return b.First == at.from }) ||
			!slices.ContainsFunc(blocks, func(b docrender.Block) bool { return b.Last == at.to-1 }))
	})
}

// drawnSide is one side of an own change as the page draws it, or nothing when only its source can be shown. part is that side as text.
func drawnSide(src, part string, own []Lines, side func(Lines) span) string {
	if wholeBlocks(src, own, side) {
		return docrender.Render([]byte(part), docrender.Options{Closed: true}).HTML
	}
	lines, out := texts.Lines(src), ""
	for _, h := range own {
		at := side(h)
		if at.from < 0 || at.from > at.to || at.to > len(lines) {
			return ""
		}
		if at = core(lines, at); at.from == at.to {
			// The passage moved, and this is where it did not stand.
			continue
		}
		items, ok := docrender.Items([]byte(src), at.from, at.to-1, docrender.Options{Closed: true})
		if !ok {
			return ""
		}
		out += items
	}
	return out
}

func joined(text string, lines []string) string {
	part := trimBlank(lines)
	if text == "" || part == "" {
		return text + part
	}
	return text + "\n\n" + part
}

func trimBlank(lines []string) string {
	at := core(lines, span{0, len(lines)})
	return strings.TrimRight(strings.Join(lines[at.from:at.to], ""), "\r\n")
}

// placeAfter is where the passage stands after the change: the same lines at another place, or what came instead of them.
func placeAfter(before, after string, at span, own []texts.Hunk) span {
	if to, ok := placeIn(before, after, at); ok {
		return to
	}
	a := texts.Lines(before)
	for _, h := range own {
		if touches(a, h, at) {
			return span{h.B0, h.B1}
		}
	}
	return at
}

const (
	maxPlaceQuote = 1000
	// nearWords is what the page sends from each side of a passage.
	nearWords = 64
)

// placeOf describes lines of a version as the page does: the numbers of their blocks and their words. The place of a text that is gone is the
// block before it, with no words.
func placeOf(src string, at span, kind string) Place {
	p := Place{Kind: kind}
	blocks, ok := docrender.Blocks([]byte(src))
	if !ok {
		p.Quote = plain(strings.Join(texts.Lines(src)[at.from:at.to], ""))
		return p.short()
	}
	if p.First, p.Last, ok = blocksOf(blocks, at); !ok {
		p.First = blockBefore(blocks, at.from)
		p.Last = p.First
		return p
	}
	var before, words, after []string
	for _, piece := range piecesOf(blocks[p.First : p.Last+1]) {
		switch {
		case at.has(piece):
			words = append(words, piece.Text)
		case len(words) == 0:
			before = append(before, piece.Text)
		default:
			after = append(after, piece.Text)
		}
	}
	p.Quote, p.After = strings.Join(words, " "), strings.Join(after, " ")
	p.After, _ = clip(p.After, nearWords)
	near := []rune(strings.Join(before, " "))
	p.Before = string(near[max(0, len(near)-nearWords):])
	return p.short()
}

// has says that the block has one of these lines.
func (at span) has(b docrender.Block) bool { return b.First < at.to && b.Last >= at.from }

// blocksOf are the numbers of the first and the last block on these lines.
func blocksOf(blocks []docrender.Block, at span) (first, last int, ok bool) {
	first = slices.IndexFunc(blocks, at.has)
	if first < 0 {
		return 0, 0, false
	}
	last = first
	for last+1 < len(blocks) && at.has(blocks[last+1]) {
		last++
	}
	return first, last, true
}

// blockBefore is the number of the last block over a line, or the first block when none is.
func blockBefore(blocks []docrender.Block, line int) int {
	found := 0
	for i, b := range blocks {
		if b.Last < line {
			found = i
		}
	}
	return found
}

// short keeps the place small enough to stand in the thread many times.
func (p Place) short() Place {
	quote, cut := clip(p.Quote, maxPlaceQuote)
	p.Quote, p.Cut = quote, p.Cut || cut
	return p
}

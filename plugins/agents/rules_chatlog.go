package main

import (
	"cmp"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	fullLogNode    = "/fullLog"
	fullLogLabel   = "Show full log"
	fullLogIcon    = "scroll"
	fullLogKey     = "cmd+shift+l"
	noReply        = "No reply"
	liveNameRunes  = 60
	liveThinking   = "thinking"
	liveWriting    = "writing"
	liveSearching  = "searching"
	liveDeleting   = "deleting"
	liveMoving     = "moving"
	liveCommand    = "running command"
	liveReadsPage  = "reading a page"
	liveUsesTool   = "using a tool"
	liveReadsFile  = "reading a file"
	liveEditsFile  = "editing a file"
	liveSubagents  = "waiting for %d subagents"
	liveOneAgent   = "waiting for 1 subagent"
	toolNameSep    = "__"
	chatTurnPrefix = "Turn "
)

var commandCdRe = regexp.MustCompile(`^cd\s+\S+\s*&&\s*`)

// chatQuiet is what the chat of a client without the full log shows in place of the rows of the log.
type chatQuiet struct {
	// over are the turns whose plan is only history.
	over func(turn int) bool
	// texts are the words that stay, by the entry whose node has them.
	texts map[*entry]string
	// notes are the words in place of the note of a turn.
	notes map[int]string
}

func quietOf(sc screen, shown []*entry, notes map[int]string, results map[int]resultPart) chatQuiet {
	last := 0
	if len(shown) > 0 {
		last = shown[len(shown)-1].Turn
	}
	working := turnActive(sc.View.Session) || sc.Held != nil
	q := chatQuiet{over: func(turn int) bool { return turn < last || !working }, texts: map[*entry]string{}, notes: map[int]string{}}
	turns := map[int]turnInfo{}
	for _, t := range sc.View.Turns {
		turns[t.Turn] = t
	}
	for from := 0; from < len(shown); {
		turn, to := shown[from].Turn, from
		for to < len(shown) && shown[to].Turn == turn {
			if to > from && shown[to].Kind == entryPlan && foldsIntoPlan(shown, to-1) {
				q.texts[shown[to]] = shown[to-1].Text
			}
			to++
		}
		t := turns[turn]
		part := results[turn]
		if t.Ended && q.over(turn) && !t.failed && stopNote(t.StopReason, t.stoppedBy) == "" && len(part.body)+len(part.last) == 0 {
			if tool := onlyTools(sc, shown[from:to]); tool != nil {
				if note := notes[turn]; note != "" {
					q.notes[turn] = note + " · " + noReply
				} else {
					q.texts[tool] = chatTurnPrefix + strconv.Itoa(turn) + " · " + noReply
				}
			}
		}
		from = to
	}
	return q
}

// onlyTools is the last tool call of a turn in which the agent said nothing to the user.
func onlyTools(sc screen, turn []*entry) *entry {
	var last *entry
	for _, en := range turn {
		switch en.Kind {
		case entryUser, entryPlan, entryPermission:
		case entryAgent:
			if strings.TrimSpace(en.Text) != "" {
				return nil
			}
		case entryThought:
			if en.Open && strings.TrimSpace(en.Text) != "" {
				return nil
			}
		case entryTool:
			switch {
			case en.Hidden:
			case !inLog(sc, en, false) || len(en.HeldCalls) > 0:
				return nil
			default:
				last = en
			}
		default:
			return nil
		}
	}
	return last
}

// inLog says that the node of an entry belongs to the full log and not to the talk. A call that waits for the user, a gate or a slot is not work that runs by itself.
func inLog(sc screen, en *entry, over bool) bool {
	switch en.Kind {
	case entryTool:
		return !blockShown(en) && slotKey(sc.Slot, en.ID, sc.Now) == ""
	case entryThought:
		return !en.Open
	case entryPlan:
		return over
	}
	return false
}

func (q chatQuiet) mark(sc screen, en *entry, n sdui.Node) sdui.Node {
	if inLog(sc, en, q.over(en.Turn)) {
		n = sdui.WithInLog(n)
		if text := q.texts[en]; text != "" {
			n = sdui.WithQuietText(n, text)
		}
	}
	return n
}

func (q chatQuiet) note(n sdui.Node, turn int) sdui.Node {
	if text := q.notes[turn]; text != "" {
		return sdui.WithQuietText(n, text)
	}
	return n
}

// stamp changes when the marks of an entry do, since the entry itself stays as it was.
func (q chatQuiet) stamp(sum uint64, en *entry) uint64 {
	if en.Kind == entryPlan && q.over(en.Turn) {
		sum = sumNumber(sum, 1)
	}
	if text := q.texts[en]; text != "" {
		sum = sumText(sum, text)
	}
	return sum
}

// liveLine says that the agent works and what it does now. A turn that waits for the user has none.
func liveLine(sc screen, shown []*entry) *sdui.LiveLine {
	rec := sc.View.Session
	if rec.Status != statusRunning || sc.Held != nil || needsYouItself(rec) && !askHolding(rec) || slices.ContainsFunc(shown, func(en *entry) bool { return pending(sc, en) }) {
		return nil
	}
	line := sdui.LiveLine{}
	if !sc.Row.Started.IsZero() {
		line.Since = sc.Row.Started.UTC().Format(time.RFC3339)
	}
	line.Text, line.Short = liveWords(sc, shown)
	return &line
}

func liveWords(sc screen, shown []*entry) (text, short string) {
	if len(shown) == 0 {
		return "", ""
	}
	turn, agents := shown[len(shown)-1].Turn, 0
	var last, running *entry
	for _, en := range slices.Backward(shown) {
		if en.Turn != turn {
			break
		}
		if en.Kind == entryTool && en.Hidden {
			continue
		}
		last = cmp.Or(last, en)
		if en.Kind != entryTool {
			continue
		}
		open := slices.Contains(openToolStatuses, rawText(en.Tool["status"]))
		if rawText(en.Tool["kind"]) == subagentKind {
			if open || en.Stoppable {
				agents++
			}
		} else if open {
			running = cmp.Or(running, en)
		}
	}
	switch {
	case running != nil && !inLog(sc, running, false):
		return "", ""
	case running != nil:
		return toolWords(running)
	case agents == 1:
		return liveOneAgent, ""
	case agents > 1:
		return strings.Replace(liveSubagents, "%d", strconv.Itoa(agents), 1), ""
	case last == nil:
		return "", ""
	case last.Kind == entryAgent:
		return liveWriting, ""
	case last.Kind == entryThought:
		return liveThinking, ""
	}
	return "", ""
}

// toolWords says what an open call does, and the same without its name for a place where the name does not fit.
func toolWords(en *entry) (text, short string) {
	f, kind, command := parseTool(en.Tool)
	file, _ := location(f)
	if file != "" {
		file = path.Base(file)
	}
	named := func(verb, name, short string) (string, string) {
		if name == "" || len([]rune(name)) > liveNameRunes {
			return short, ""
		}
		return verb + " " + name, short
	}
	switch kind {
	case "read":
		return named("reading", file, liveReadsFile)
	case "edit":
		return named("editing", file, liveEditsFile)
	case "delete":
		return named(liveDeleting, file, liveDeleting)
	case "move":
		return named(liveMoving, file, liveMoving)
	case "search":
		return liveSearching, ""
	case "fetch":
		return liveReadsPage, ""
	case "think":
		return liveThinking, ""
	case toolExecute:
		return named("running", commandCdRe.ReplaceAllString(texts.FirstLine(strings.TrimSpace(command)), ""), liveCommand)
	}
	name := cmp.Or(en.toolName, texts.FirstLine(f.Title))
	if i := strings.LastIndex(name, toolNameSep); i >= 0 {
		name = name[i+len(toolNameSep):]
	}
	return named("using", strings.Trim(name, "`"), liveUsesTool)
}

func rawText(raw json.RawMessage) string {
	var text string
	_ = json.Unmarshal(raw, &text)
	return text
}

// showsLog says that the page under a header is a chat that has something to leave out.
func showsLog(sc screen) bool {
	return sc.Live != nil && sc.Context == nil && len(sc.View.Entries) > 0
}

// fullLogButton is for a client with a pointer. It keeps the state of the button, and the plugin never gets the press.
func fullLogButton(sc screen) []sdui.Node {
	if !showsLog(sc) {
		return nil
	}
	b := sdui.WithIconOnly(sdui.WithVariant(sdui.Button(sc.View.Session.ID+fullLogNode, fullLogLabel, fullLogIcon), sdui.VariantGhost))
	b = sdui.WithClientAction(sdui.WithHint(b, fullLogKey), sdui.ClientFullLog)
	b.When = &sdui.When{Input: sdui.InputPointer}
	return []sdui.Node{b}
}

// withFullLog puts the entry of the log after the two other views of the session.
func withFullLog(sc screen, entries []sdui.MenuEntry) []sdui.MenuEntry {
	if !showsLog(sc) || len(entries) == 0 {
		return entries
	}
	at := 0
	for i, e := range entries {
		if e.Action == actContext || e.Action == actTimes {
			at = i + 1
		}
	}
	return slices.Insert(entries, at, sdui.MenuEntry{Action: sdui.ClientFullLog, Label: fullLogLabel, Key: fullLogKey, ClientAction: sdui.ClientFullLog, When: &sdui.When{Input: sdui.InputPointer}})
}

// workingSegment is the word of the header that the live line of the chat says too.
func workingSegment(sc screen, segments []string) string {
	word := upperFirst(statusLabels[statusRunning])
	if !showsLog(sc) || !slices.Contains(segments, word) || liveLine(sc, sc.View.Entries) == nil {
		return ""
	}
	return word
}

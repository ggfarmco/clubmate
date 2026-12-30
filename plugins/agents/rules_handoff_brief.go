package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

const (
	handoffOpening = "[Clubmate handoff] You continue agent session"
	handoffHead    = handoffOpening + " %q (%s) in %s; it is closed now. Read its full transcript with agents_transcript session=%s when this summary is not enough."
	handoffDefault = "Pick up where it left off."
	handoffSaid    = "What was said to the session after the task, oldest first. A later line corrects an earlier one, and the task too:"
	briefNext      = "What comes next:\n"
	handoffUnread  = "Before you act, read these turns with agents_transcript (session, fromTurn, slim=true). %s"
	handoffCutWhy  = "This summary leaves out or cuts what was said in them."
	handoffOwnWhy  = "The agent's decisions and promises there may stand in no prompt."

	briefTaskLimit   = 6000
	briefPieceLimit  = 2000
	briefNoticeLimit = 300
	briefSaidLimit   = 12000
	briefPaths       = 40
)

// handoffFacts is what the first prompt of the next session is made from.
type handoffFacts struct {
	View transcriptView
	// Earlier are the sessions of the chain before this one, oldest first.
	Earlier []transcriptView
	Note    string
	Step    string // the prompt of the card's step, which is then the task
	Work    handoffWork
	// Told says that the note has what the agent itself decided.
	Told bool
}

// handoffWork is the state of the folder.
type handoffWork struct {
	Branch  string
	Base    string
	Changed []string // since the base, with the files that are not committed
	Open    []string // not committed
	Failed  bool
}

// saidLine is one thing that somebody told the session.
type saidLine struct {
	Session string
	Turn    int
	Who     string // empty: the user
	Text    string
	// Notice is a message that Clubmate wrote by itself.
	Notice bool
}

// turnRef names one turn of one session of the chain.
type turnRef struct {
	Session string
	Turn    int
}

func handoffBrief(f handoffFacts) string {
	rec, note := f.View.Session, strings.TrimSpace(f.Note)
	var said []saidLine
	for _, v := range slices.Concat(f.Earlier, []transcriptView{f.View}) {
		said = append(said, saidIn(v)...)
	}
	if len(said) == 0 {
		return note
	}
	task := said[0]
	parts := []string{fmt.Sprintf(handoffHead, cmp.Or(rec.Title, "New session"), rec.ID, rec.Worktree, rec.ID)}
	var cut []turnRef
	switch {
	case f.Step != "":
		parts = append(parts, "Your step:\n"+f.Step)
	default:
		text, whole := clipTo(task.Text, briefTaskLimit)
		if !whole {
			cut = append(cut, turnRef{task.Session, task.Turn})
		}
		parts = append(parts, "Task ("+task.place(rec.ID)+"):\n"+text)
	}
	lines, left := keepSaid(said[1:], rec.ID, f.Told)
	cut = append(cut, left...)
	if len(lines) > 0 {
		parts = append(parts, handoffSaid+"\n"+strings.Join(lines, "\n"))
	}
	parts = append(parts, nonEmpty(f.Work.text())...)
	reply, own := repliesOf(f)
	if reply != nil {
		text, whole := clipTo(reply.Text, briefTaskLimit)
		if !whole {
			cut = append(cut, turnRef{rec.ID, reply.Turn})
		}
		parts = append(parts, "Last reply (turn "+strconv.Itoa(reply.Turn)+"):\n"+text)
	}
	parts = append(parts, nonEmpty(unreadText(cut, own))...)
	if n := len(f.View.Turns); n > 0 {
		t := f.View.Turns[n-1]
		state := cmp.Or(t.StopReason, "no stop reason")
		if t.CheckpointSha != "" {
			state += ", checkpoint " + t.CheckpointSha + " taken before it"
		}
		parts = append(parts, "Last turn "+strconv.Itoa(t.Turn)+": "+state+".")
	}
	if f.Step != "" {
		if note != "" {
			parts = append(parts, briefNext+note)
		}
		return strings.Join(append(parts, cardGoOn), "\n\n")
	}
	return strings.Join(append(parts, briefNext+cmp.Or(note, handoffDefault)), "\n\n")
}

// saidIn is what the session heard, in order: the prompts of all who may write to it, and the answers on its question cards.
func saidIn(v transcriptView) []saidLine {
	var out []saidLine
	for _, en := range v.Entries {
		if en.Subagent != "" {
			continue
		}
		line, ok := saidLine{}, false
		switch en.Kind {
		case entryUser:
			line, ok = promptLine(en)
		case entryElicitation:
			line, ok = answerLine(en)
		}
		if ok {
			line.Session, line.Turn = v.Session.ID, en.Turn
			out = append(out, line)
		}
	}
	return out
}

func promptLine(en *entry) (saidLine, bool) {
	text := strings.TrimSpace(en.Text)
	if en.Voice != nil {
		text = strings.TrimSpace(en.Voice.Heard)
	}
	switch {
	case strings.HasPrefix(text, handoffNotesHead):
		return saidLine{}, false
	case strings.HasPrefix(text, handoffOpening):
		// The brief of an earlier handoff repeats what the chain has. Only its note is new.
		_, note, ok := strings.Cut(text, "\n\n"+briefNext)
		if ok && strings.HasPrefix(note, handoffDefault) {
			return saidLine{}, false
		}
		if ok {
			return saidLine{Who: "note of the handoff to this session", Text: note}, true
		}
		return saidLine{Who: "Clubmate", Text: text, Notice: true}, true
	case text == "":
		return saidLine{Text: "(files or pictures with no text)"}, true
	case en.From != "":
		return saidLine{Who: "agent session " + en.From, Text: text}, true
	case en.answers || !strings.HasPrefix(text, clubmatePromptPrefix):
		return saidLine{Text: text}, true
	}
	return saidLine{Who: "Clubmate", Text: text, Notice: true}, true
}

func answerLine(en *entry) (saidLine, bool) {
	if en.Elicitation == nil || en.Response == nil || en.Secret != "" {
		return saidLine{}, false
	}
	line := saidLine{Who: "answer to the question " + strconv.Quote(texts.FirstLine(en.Elicitation.Message))}
	switch en.Response.Action {
	case harness.AnswerDecline:
		line.Text = "(the user did not answer)"
		return line, true
	case harness.AnswerAccept:
		var fields []string
		for _, a := range cardAnswers(*en.Elicitation, en.Response.Content) {
			fields = append(fields, saidField(a))
		}
		line.Text = strings.Join(fields, "; ")
	}
	return line, line.Text != ""
}

func saidField(a agentsapi.AskedField) string {
	said := strings.Join(append(slices.Clone(a.Values), nonEmpty(a.Other)...), ", ")
	if name := cmp.Or(a.Text, a.Title); name != "" {
		return name + ": " + said
	}
	return said
}

// place names the turn, with the session when it is an earlier one.
func (l saidLine) place(current string) string {
	turn := "turn " + strconv.Itoa(l.Turn)
	if l.Session != current {
		turn += " of the earlier session " + l.Session
	}
	return turn
}

// keepSaid picks what fits, from the newest back: first the words of people and agents, then the messages of Clubmate. left has
// the turns that the next agent must read, since a word in them is cut or out. When the note tells what the session knew, a
// message of Clubmate is no reason to read.
func keepSaid(said []saidLine, current string, told bool) (lines []string, left []turnRef) {
	kept := make([]string, len(said))
	room := briefSaidLimit
	for _, notices := range []bool{false, true} {
		full := false
		for i, l := range slices.Backward(said) {
			if l.Notice != notices {
				continue
			}
			limit := briefPieceLimit
			if notices {
				limit = briefNoticeLimit
			}
			text, whole := clipTo(l.Text, limit)
			size := len([]rune(text))
			full = full || size > room
			if !full {
				room -= size
				kept[i] = "- " + strings.Join(nonEmpty(l.place(current), l.Who), ", ") + ": " + text
			}
			if (full || !whole) && (!notices || !told) {
				left = append(left, turnRef{l.Session, l.Turn})
			}
		}
	}
	return nonEmpty(kept...), left
}

// repliesOf gives the last reply, and the turns of the other ones when no note tells what the agent decided in them.
func repliesOf(f handoffFacts) (last *entry, own []turnRef) {
	for _, v := range slices.Concat(f.Earlier, []transcriptView{f.View}) {
		for _, en := range v.Entries {
			if en.Kind != entryAgent || en.Subagent != "" || strings.TrimSpace(en.Text) == "" {
				continue
			}
			own = append(own, turnRef{v.Session.ID, en.Turn})
			if v.Session.ID == f.View.Session.ID {
				last = en
			}
		}
	}
	if f.Told {
		return last, nil
	}
	if last != nil {
		own = own[:len(own)-1]
	}
	return last, own
}

// unreadText tells the next agent which turns to read before it acts. cut are those with words that are not here, own those with
// replies that are not here.
func unreadText(cut, own []turnRef) string {
	var why []string
	if len(cut) > 0 {
		why = append(why, handoffCutWhy+" "+turnList(cut))
	}
	if len(own) > 0 {
		why = append(why, handoffOwnWhy+" "+turnList(own))
	}
	if len(why) == 0 {
		return ""
	}
	return fmt.Sprintf(handoffUnread, strings.Join(why, "\n"))
}

// turnList names the turns of each session, in the order of the chain.
func turnList(refs []turnRef) string {
	turns := map[string][]int{}
	var order []string
	for _, r := range refs {
		if turns[r.Session] == nil {
			order = append(order, r.Session)
		}
		turns[r.Session] = append(turns[r.Session], r.Turn)
	}
	out := make([]string, 0, len(order))
	for _, id := range order {
		out = append(out, "Session "+id+": turns "+spans(turns[id])+".")
	}
	return strings.Join(out, " ")
}

// spans writes 1, 2, 3, 7 as "1-3, 7".
func spans(nums []int) string {
	nums = slices.Compact(slices.Sorted(slices.Values(nums)))
	var out []string
	for i := 0; i < len(nums); {
		end := i
		for end+1 < len(nums) && nums[end+1] == nums[end]+1 {
			end++
		}
		span := strconv.Itoa(nums[i])
		if end > i {
			span += "-" + strconv.Itoa(nums[end])
		}
		out, i = append(out, span), end+1
	}
	return strings.Join(out, ", ")
}

func (w handoffWork) text() string {
	if w.Branch == "" {
		return ""
	}
	lines := []string{"Branch: " + w.Branch}
	switch {
	case w.Failed:
		lines = append(lines, "Clubmate could not read the changed files: look with git status and git diff before you act.")
	case len(w.Changed) == 0:
		lines = append(lines, "No changed files.")
	default:
		if w.Base != "" {
			lines[0] += ", from " + w.Base
			lines = append(lines, "Changed since "+w.Base+": "+pathList(w.Changed))
		}
		if len(w.Open) > 0 {
			lines = append(lines, "Not committed: "+pathList(w.Open))
		}
	}
	return strings.Join(lines, "\n")
}

func pathList(paths []string) string {
	shown := paths[:min(len(paths), briefPaths)]
	text := strings.Join(shown, ", ")
	if more := len(paths) - len(shown); more > 0 {
		text += " and " + strconv.Itoa(more) + " more (git shows them)"
	}
	return text
}

func clipTo(text string, limit int) (string, bool) {
	text = strings.TrimSpace(text)
	out := clipRunes(text, limit)
	return out, out == text
}

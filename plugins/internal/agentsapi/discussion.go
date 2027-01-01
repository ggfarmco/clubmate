package agentsapi

import (
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
)

const (
	TalkWorking = "working"
	TalkAsks    = "asks"
	TalkReady   = "ready"
	TalkIdle    = "idle"
	TalkLimit   = "limit"
	TalkError   = "error"

	WayApprove = "approve"
	WayEndTalk = "end"

	TalkApprove = "approve"

	TalkRowWord  = "Chat"
	TalkIcon     = "text.bubble"
	CloseIcon    = "nosign"
	LabelDiscuss = "Discuss"
	LabelTalk    = "Open discussion"
	LabelAsk     = "Ask in thread"
	DiscussKey   = "c"
	NoteIncluded = "Included with your decision"
	NoteDraft    = "From the discussion. You can change it."

	NoteLines = 4
	noteKept  = "Your draft is unchanged."
)

type CardDiscussion struct {
	Card    Card             `json:"card"`
	Request string           `json:"request"`
	Rev     int              `json:"rev,omitempty"`
	Note    string           `json:"note,omitempty"`
	Next    string           `json:"next,omitempty"`
	Shown   string           `json:"shown,omitempty"`
	Wait    string           `json:"wait,omitempty"`
	After   string           `json:"after,omitempty"`
	Lines   []DecisionLine   `json:"lines,omitempty"`
	Ways    []backlogapi.Way `json:"ways,omitempty"`
	Places  []DecisionStep   `json:"places,omitempty"`
	Earlier []DecisionStep   `json:"earlier,omitempty"`
	Over    string           `json:"over,omitempty"`
}

const talkStepLead = "discuss:"

func TalkStep(gate string) string { return talkStepLead + gate }

func CutTalkStep(step string) (gate string, talk bool) {
	return strings.CutPrefix(step, talkStepLead)
}

func ApproveMark(shown string, rev int) string {
	switch {
	case rev > 0:
		return "." + shown + "." + strconv.Itoa(rev)
	case shown != "":
		return "." + shown
	}
	return ""
}

func CutApproveMark(mark string) (shown string, rev int) {
	shown, tail, _ := strings.Cut(strings.TrimPrefix(mark, "."), ".")
	rev, _ = strconv.Atoi(tail)
	return shown, rev
}

func NoteMoved(agent string) string {
	return AgentName(agent) + " updated the note. " + noteKept
}

func KeepsDraft(reason string) bool {
	return strings.HasSuffix(reason, noteKept)
}

func NoteBlock(number, note string) []sdui.Node {
	head := sdui.HStack(sdui.StrongText("Note for "+number), sdui.MutedText("· "+NoteIncluded))
	return []sdui.Node{head, sdui.Text(note)}
}

func NoteField(field sdui.Node, note string) []sdui.Node {
	if note == "" {
		return []sdui.Node{field}
	}
	field.Props["value"] = note
	return []sdui.Node{sdui.MutedText(NoteDraft), field}
}

type NeedTalk struct {
	Session string    `json:"session"`
	State   string    `json:"state"`
	Since   time.Time `json:"since,omitzero"`
}

func (t *NeedTalk) Words(state string, now time.Time) string {
	if t == nil || t.Since.IsZero() {
		return state
	}
	return state + sdui.RowSeparator + AgeText(t.Since, now)
}

const ageWeek = 7 * 24 * time.Hour

func AgeText(at, now time.Time) string {
	switch d := now.Sub(at); {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h"
	case d < ageWeek:
		return strconv.Itoa(int(d/(24*time.Hour))) + " d"
	}
	return at.Local().Format("Jan 2")
}

func TalkOpen(at, now time.Time) string {
	if now.Sub(at) < time.Minute {
		return "Discussion open"
	}
	return "Discussion open for " + AgeText(at, now)
}

type DecisionDiscuss struct {
	Can     bool      `json:"can,omitempty"`
	Open    bool      `json:"open,omitempty"`
	Session string    `json:"session,omitempty"`
	At      time.Time `json:"at,omitzero"`
	Line    string    `json:"line,omitempty"`
	Note    string    `json:"note,omitempty"`
	Next    string    `json:"next,omitempty"`
	Rev     int       `json:"rev,omitempty"`
}

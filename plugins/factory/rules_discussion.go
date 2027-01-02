package main

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	talkGrace   = 10 * time.Minute
	talkNoteMax = 2000
	nextApprove = agentsapi.TalkApprove
)

var errTalkNoteEmpty = errors.New("invalid_params: note is empty")

type Discussion struct {
	Run    string    `json:"run"`
	Agent  string    `json:"agent,omitempty"`
	Model  string    `json:"model,omitempty"`
	Effort string    `json:"effort,omitempty"`
	About  string    `json:"about,omitempty"`
	At     time.Time `json:"at"`
	Ends   string    `json:"ends,omitempty"`
	Ending bool      `json:"ending,omitempty"`
	Note   string    `json:"note,omitempty"`
	Next   string    `json:"next,omitempty"`
	Rev    int       `json:"rev,omitempty"`
	NoteAt time.Time `json:"noteAt,omitzero"`
	Used   bool      `json:"used,omitempty"`
	Here   bool      `json:"here,omitempty"`
	Over   bool      `json:"over,omitempty"`
}

func (r Request) discussed() bool {
	return r.Discuss != nil && !r.Discuss.Over && r.Verdict == nil
}

func (r Request) undecided() bool {
	return r.Verdict == nil || r.Verdict.Kind == verdictDropped
}

func holdTalk(r *Request, now time.Time) {
	if r.Deadline != nil {
		r.PausedLeft = max(0, r.Deadline.Sub(now))
	}
	r.Deadline, r.Paused = nil, true
	r.WaitsForLimit, r.LimitBack = false, nil
}

func endHold(r *Request) {
	if r.Fallback != nil {
		r.PausedLeft = max(r.PausedLeft, min(r.Fallback.After, talkGrace))
	}
}

func resumeTimer(r *Request, now time.Time) {
	if !r.Paused || r.discussed() || len(r.WaitsOn) > 0 {
		return
	}
	if r.Fallback != nil {
		deadline := now.Add(r.PausedLeft)
		r.Deadline = &deadline
	}
	r.Paused, r.PausedLeft = false, 0
}

func checkNote(note, next string, may func(step string) bool) error {
	switch size := len([]rune(note)); {
	case strings.TrimSpace(note) == "":
		return errTalkNoteEmpty
	case size > talkNoteMax:
		return fmt.Errorf("invalid_params: note has %d characters, at most %d are allowed", size, talkNoteMax)
	case next != nextApprove && !may(next):
		return fmt.Errorf("invalid_params: next must be %q or a step the card can go back to, not %q", nextApprove, next)
	}
	return nil
}

func talkOpenable(c Card, r Request) bool {
	return r.Kind == requestGate && r.Verdict == nil && !r.GivenBack && isHuman(r.To) && r.Step == c.Step
}

func (ev ExecEvent) ofTalk() (ExecEvent, bool) {
	switch ev.Kind {
	case execTalk:
	case execEnded:
		ev.Kind = execTalk
	case execLanded:
		ev.Run = ""
	default:
		return ev, false
	}
	return ev, true
}

func talkState(row agentsapi.Session, now time.Time) string {
	switch {
	case row.LimitWait != nil && row.LimitWait.At.After(now):
		return agentsapi.TalkLimit
	case row.Failure != nil || row.Status == statusError:
		return agentsapi.TalkError
	case row.Asks || row.PendingSummary != nil || row.AskWait != nil || row.Status == statusWaiting:
		return agentsapi.TalkAsks
	case row.Status == statusRunning:
		return agentsapi.TalkWorking
	}
	return agentsapi.TalkIdle
}

func (d Discussion) state(now TalkNow) string {
	if d.Note != "" && (now.State == agentsapi.TalkIdle || now.State == "") {
		return agentsapi.TalkReady
	}
	return cmp.Or(now.State, agentsapi.TalkWorking)
}

// talkAgent is the agent of a new discussion: the picked one, or the default one that can discuss.
func talkAgent(agents agentpick.Catalog, picked string) (string, error) {
	if why := agents.Refusal(picked, agentsapi.ActionDiscuss); why != "" {
		return "", fmt.Errorf("invalid_params: %s", why)
	}
	if picked = cmp.Or(picked, agents.ForTalk().Agent("").Agent); picked == "" {
		return "", errRuntimesUnknown
	}
	return picked, nil
}

func (d Discussion) moved() error {
	return errors.New(agentsapi.NoteMoved(cmp.Or(d.Agent, legacyRuntime)))
}

func talkWords(agent, state string) string {
	name := agentsapi.AgentName(cmp.Or(agent, legacyRuntime))
	switch state {
	case agentsapi.TalkReady:
		return "Note ready"
	case agentsapi.TalkLimit:
		return name + " waits for its usage limit"
	case agentsapi.TalkError:
		return name + " stopped with an error"
	case agentsapi.TalkWorking:
		return name + " is working"
	}
	return name + " asks you"
}

const (
	talkKeep  = "keep"
	talkGone  = "gone"
	talkClose = "close"
	talkEnd   = "end"
	talkStop  = "stop"
)

func talkAct(r Request, now TalkNow, starting, atGate bool) string {
	switch d := r.Discuss; {
	case d == nil || d.Over || starting:
		return ""
	case r.Verdict != nil || !atGate:
		return talkStop
	case !now.Started:
		return talkGone
	case now.Ended:
		return talkEnd
	case d.Ending:
		return talkClose
	}
	return talkKeep
}

func talkWays(approve, next string) []backlogapi.Way {
	end := backlogapi.Way{ID: agentsapi.WayEndTalk, Label: "End discussion"}
	yes := backlogapi.Way{ID: agentsapi.WayApprove, Label: approve}
	back := backlogapi.Way{ID: backlogapi.WayReturn, Label: agentsapi.SendBack}
	if next == nextApprove {
		yes.Primary = true
		return []backlogapi.Way{yes, back, end}
	}
	back.Primary = true
	return []backlogapi.Way{back, yes, end}
}

// pageCopy is an HTML page of the card with the file that holds its text.
type pageCopy struct {
	Page string
	Text string
}

type talkInput struct {
	Card  Card
	Board Board
	Step  Step
	// Cut is the list of cards that waits for the answer.
	Cut    *Cut
	Thread []Entry
	Stat   DiffStat
	Patch  string
	Docs   []shownDoc
	Pages  []pageCopy
	Places returnPlan
	Lands  string
	About  string
}

func discussPrompt(in talkInput) string {
	var p strings.Builder
	line := func(format string, args ...any) {
		fmt.Fprintf(&p, format, args...)
		p.WriteByte('\n')
	}
	c, step := in.Card, titleOf(in.Step)
	line("%s", promptBlock)
	line("You discuss card #%s with the user at the gate at the end of step %q. You did not work on the card and you do not work on it now. The card and its timer stand still while you talk.", cardNo(c), step)
	line("")
	writeCard(line, c, in.Lands)
	if note, ok := stepNoteOf(in.Thread, in.Step.ID); ok {
		line("")
		line("## %s", summaryTitle(in.Board, note))
		line("%s", note.Text)
	}
	if len(in.Docs) > 0 {
		line("")
		line("## Documents")
		for _, d := range in.Docs {
			line("- %s", d.Path)
		}
	}
	if len(in.Pages) > 0 {
		line("")
		line("## Text of the HTML pages")
		line("Clubmate took the text out of each page of the card. Read the text file, not the page, and run no script to get the text: a script stops and asks the user.")
		for _, p := range in.Pages {
			line("- %s: the text is in %s", p.Page, p.Text)
		}
	}
	if in.Cut != nil {
		line("")
		line("## The list of cards that waits for the user")
		p.WriteString(listLines(c, *in.Cut))
	}
	line("")
	writeChanges(line, in.Stat, in.Patch)
	writeThread(line, in.Thread)
	line("")
	line("## What the user can choose")
	line("- approve: %s", in.approves())
	for _, s := range slices.Concat(in.Places.Main, in.Places.Earlier) {
		line("- %s: send the card back to %s", s.ID, s.Label())
	}
	line("")
	line("## How to talk")
	line("- Read what you need. Change no file and make no commit, also not with Bash: Clubmate refuses edits here.")
	line("- Only the user decides, with a button in this chat. Never say that you moved, approved or returned the card.")
	line("- When you and the user agree, write the result with factory_discuss_result {note: \"…\", next: \"approve\" or a step id from the list above}. The user reads the note first and decides by it, and it stays in the card's feed: write it in the language the user writes in. Then the agent that takes the card next gets it, so it stands alone: what was decided, what to do, how to check it. At most %d characters. When the note asks for a change, next is a step to send the card back to, not approve. Write it again when the agreement changes.", talkNoteMax)
	line("- Answer in the language the user writes in; until they write, in the language of the card's text.")
	line("")
	if in.About != "" {
		line("## The user starts with")
		line("%s", in.About)
		return p.String()
	}
	line("Start now: say in a few lines what this step decided and what the user can still change, then ask what bothers them.")
	return p.String()
}

func (in talkInput) approves() string {
	switch {
	case in.Cut.closes():
		return "Clubmate adds the cards of the list to the epic."
	case in.Cut != nil && in.Cut.End:
		return "the epic ends as done."
	case in.Cut != nil:
		return "the card becomes an epic and Clubmate makes the cards of the list."
	}
	if isFinal(in.Step) {
		return approveText(in.Board, in.Card, true)
	}
	return "the card goes on to " + nextName(in.Board, in.Step) + "."
}

func takeNote(r *Request, rev int) error {
	switch {
	case rev == 0:
		return nil
	case !r.discussed():
		return errTalkClosed
	case r.Discuss.Rev != rev:
		return r.Discuss.moved()
	}
	r.Discuss.Used = true
	return nil
}

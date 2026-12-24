package main

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/texts"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	dayWorking   = "working"
	dayNoAnswer  = "no answer"
	keepTextDays = "60 days"

	textFirstNight = "The first night: only the memory cleanup ran. The cards finished before had a retro of their own."
	textOnlyTidy   = "Only the memory cleanup ran: no card was finished since the last retro."
	textTidyByUser = "Only the memory cleanup ran: you started it."
	textNoProblem  = "Nobody named a problem."
	textTalkLater  = "What they agree on shows here when the discussion ends."
	textNoProposal = "Nobody proposed what to do."
	textTalkGone   = "The talk and the old lessons are kept for " + keepTextDays + "."
	textTidyGone   = "The talk and the old lessons are kept for " + keepTextDays + ", so this cleanup can no longer be undone."
	textTidyFailed = "The agent ended without a full plan, so no lesson changed."
	textTidyLimit  = "The agent reached its usage limit before it had a full plan, so no lesson changed."
	textTidyLost   = "The plan was ready, but the memory could not be written, so no lesson changed."
	textTidyAgain  = " It tries again next night."
	textLessonGone = "No agent has this as a lesson any more."
	textTidyRuns   = "A cleanup runs now. You can undo this one when it ends."
	textTidyIdle   = "No lesson changed since the last cleanup, and each agent sees all its lessons."
)

var dayStages = []string{dayretro.StageAlone, dayretro.StageList, dayretro.StageTalk, dayretro.StageTidy}

var stageNames = map[string]string{
	dayretro.StageAlone: "Each on its own",
	dayretro.StageList:  "One list",
	dayretro.StageTalk:  "Discussion",
	dayretro.StageTidy:  "Memory cleanup",
}

var signalWords = map[string]string{
	dayretro.SignalBack:    "sent back",
	dayretro.SignalWords:   "your words",
	dayretro.SignalFinding: "review before the landing",
	dayretro.SignalWait:    "a long wait",
}

var tidyTitles = map[string]string{
	dayretro.GroupUnneeded: "Not needed any more",
	dayretro.GroupWritten:  "Already in the code or a document",
	dayretro.GroupMerged:   "Merged into another lesson",
	dayretro.GroupMoved:    "Moved to another role",
	dayretro.GroupIdea:     "Made a backlog idea",
	dayretro.GroupChanged:  "Changed",
	dayretro.GroupKept:     "Kept as it was",
}

var tidyIcons = map[string]string{
	dayretro.GroupUnneeded: "xmark",
	dayretro.GroupWritten:  "xmark",
	dayretro.GroupMerged:   "arrow.triangle.merge",
	dayretro.GroupMoved:    "arrow.right",
	dayretro.GroupIdea:     "list.bullet",
	dayretro.GroupChanged:  "note.text",
	dayretro.GroupKept:     "note.text",
}

var tidyDone = map[string]string{
	dayretro.GroupUnneeded: "removed",
	dayretro.GroupWritten:  "removed",
	dayretro.GroupMerged:   "merged",
	dayretro.GroupMoved:    "moved",
	dayretro.GroupIdea:     "to the backlog",
	dayretro.GroupChanged:  "changed",
}

var ordinals = []string{"first", "second", "third", "fourth", "fifth"}

type stageLine struct {
	Name string
	Tail string
	Wait bool
}

type dayStep struct {
	Stage string
	Here  bool
	Done  bool
	Time  time.Duration
}

type splitSide struct {
	Who  []string
	Text string
}

type tidyWords struct {
	Note  string
	Lines []string
	Table bool
	Quiet bool
	Undo  bool
	Run   bool
}

func dayName(d dayretro.Day) string {
	return d.At.In(time.Local).Format(dayLayout)
}

func dayNews(newestFirst []dayretro.Day) string {
	switch {
	case len(newestFirst) == 0:
		return ""
	case newestFirst[0].Open():
		return dayWorking
	}
	return dayName(newestFirst[0])
}

func shownStage(d dayretro.Day) string {
	if d.Stage == dayretro.StageWrite {
		return dayretro.StageTalk
	}
	return d.Stage
}

func dayEnd(d dayretro.Day) time.Time {
	return d.Times[dayretro.StageDone]
}

func dayClock(d dayretro.Day) string {
	if d.Open() {
		return "since " + d.At.In(time.Local).Format(clockLayout)
	}
	return clockSpan(d.At, later(dayEnd(d), d.At), dayEnd(d).Sub(d.At) > maxDatelessDay)
}

func daySteps(d dayretro.Day, now time.Time) []dayStep {
	var out []dayStep
	at := slices.Index(dayStages, shownStage(d))
	for i, stage := range dayStages {
		from, ran := d.Times[stage]
		if !ran && (len(d.Cards) == 0 || !d.Open() || i < at) {
			continue
		}
		s := dayStep{Stage: stage, Here: i == at, Done: ran && i != at}
		if ran {
			to := now
			if !d.Open() {
				to = dayEnd(d)
			}
			for _, next := range dayStages[i+1:] {
				if t, ok := d.Times[next]; ok {
					to = t
					break
				}
			}
			s.Time = max(to.Sub(from), 0)
		}
		out = append(out, s)
	}
	return out
}

func daySeats(d dayretro.Day) []councils.Seat {
	if d.Council == nil {
		return nil
	}
	return d.Council.Seats
}

func seatName(d dayretro.Day, role string) string {
	seats := daySeats(d)
	if i := slices.IndexFunc(seats, func(s councils.Seat) bool { return s.Role == role }); i >= 0 {
		return seats[i].Name()
	}
	return role
}

func seatNames(d dayretro.Day, roles []string) []string {
	out := make([]string, 0, len(roles))
	for _, role := range roles {
		out = append(out, seatName(d, role))
	}
	return out
}

func whyNoAnswer(s councils.Seat, now time.Time) string {
	switch {
	case s.LimitBack != nil:
		return "usage limit until " + whenText(*s.LimitBack, now)
	case s.Why == councils.WhyLimit:
		return "usage limit"
	case s.Why == councils.WhyCrashed && s.Fault != "":
		return "it crashed twice (" + oneNote(s.Fault) + ")"
	case s.Why == councils.WhyCrashed:
		return "it crashed twice"
	}
	return cmp.Or(s.Why, "it ended its turn without an answer")
}

func silentWords(s councils.Seat, now time.Time) string {
	word := "Did not answer: "
	if s.Spoke {
		word = "Did not finish: "
	}
	return word + whyNoAnswer(s, now) + "."
}

func missingLines(d dayretro.Day, now time.Time) []string {
	var out []string
	for _, s := range daySeats(d) {
		if s.State == councils.SeatMissing {
			out = append(out, s.Name()+" "+lowerFirst(silentWords(s, now)))
		}
	}
	return out
}

func stageNow(d dayretro.Day, points int, now time.Time) stageLine {
	stage := shownStage(d)
	line := stageLine{Name: stageNames[stage]}
	var tail []string
	var open []councils.Seat
	switch d.Stage {
	case dayretro.StageAlone, dayretro.StageTalk:
		asked := slices.DeleteFunc(slices.Clone(daySeats(d)), func(s councils.Seat) bool { return s.State == councils.SeatSkipped })
		open = slices.DeleteFunc(slices.Clone(asked), func(s councils.Seat) bool { return !s.Open() })
		if d.Stage == dayretro.StageTalk && d.Council != nil && d.Council.Talk != nil {
			tail = append(tail, fmt.Sprintf("round %d of %d", max(d.Round(), 1), d.Council.Talk.Rounds))
		}
		tail = append(tail, fmt.Sprintf("%d of %d done", len(asked)-len(open), len(asked)))
	case dayretro.StageWrite:
		tail = append(tail, "writes the lessons")
	case dayretro.StageList, dayretro.StageTidy:
		if d.Stage == dayretro.StageList && points > 0 {
			tail = append(tail, countNoun(points, "problem")+" named")
		}
		if s, ok := d.Runs[d.Stage]; ok && s.Open() {
			open = append(open, s)
		}
		if d.Tidy != nil && d.Tidy.RetryAt != nil && d.Tidy.RetryAt.After(now) {
			tail = append(tail, "tries again at "+whenText(*d.Tidy.RetryAt, now))
		}
	}
	if len(open) > 0 && !slices.ContainsFunc(open, func(s councils.Seat) bool { return !s.LimitedAt(now) }) {
		line.Name, line.Wait = "Waits for the usage limit", true
		first := slices.MinFunc(open, func(x, y councils.Seat) int { return cmp.Compare(backAt(x), backAt(y)) })
		if first.LimitBack != nil {
			tail = append([]string{titleCase(cmp.Or(first.Runtime, defaultRuntime)) + " back " + whenText(*first.LimitBack, now)}, tail[max(len(tail)-1, 0):]...)
		}
	}
	line.Tail = strings.Join(tail, keySeparator)
	return line
}

func backAt(s councils.Seat) int64 {
	if s.LimitBack == nil {
		return math.MaxInt64
	}
	return s.LimitBack.Unix()
}

func talkTopic(d dayretro.Day, id string) councils.Topic {
	if d.Council == nil || d.Council.Talk == nil {
		return councils.Topic{}
	}
	topics := d.Council.Talk.Topics
	if i := slices.IndexFunc(topics, func(t councils.Topic) bool { return t.ID == id }); i >= 0 {
		return topics[i]
	}
	return councils.Topic{}
}

func topicGroups(d dayretro.Day) (agreed, split, listed []dayretro.Topic) {
	for _, t := range d.Topics {
		switch {
		case t.Listed:
			listed = append(listed, t)
		case talkTopic(d, t.ID).State == councils.TopicAgreed:
			agreed = append(agreed, t)
		default:
			split = append(split, t)
		}
	}
	return agreed, split, listed
}

func proposalOf(t councils.Topic, n int) (councils.Proposal, bool) {
	i := slices.IndexFunc(t.Proposals, func(p councils.Proposal) bool { return n > 0 && p.N == n })
	if i < 0 {
		return councils.Proposal{}, false
	}
	return t.Proposals[i], true
}

func talkOver(d dayretro.Day) bool {
	return d.Stage == dayretro.StageTidy || !d.Open()
}

func resultLine(d dayretro.Day, first bool) string {
	agreed, split, _ := topicGroups(d)
	total := len(agreed) + len(split)
	switch {
	case len(d.Cards) == 0 && first && !d.ByUser:
		return textFirstNight
	case len(d.Cards) == 0 && d.ByUser:
		return textTidyByUser
	case len(d.Cards) == 0:
		return textOnlyTidy
	case total == 0:
		return textNoProblem
	case len(agreed) == total:
		return countNoun(total, "problem") + " got a decision."
	case len(agreed) == 0:
		return "None of " + countNoun(total, "problem") + " got a decision."
	}
	return fmt.Sprintf("%d of %d problems got a decision.", len(agreed), total)
}

func seenLine(t *dayretro.Tidy) string {
	if !t.Stands() {
		return ""
	}
	before, now := 0, 0
	for _, s := range t.Sizes {
		if s.Saw < s.Had {
			before++
		}
		if s.Sees < s.Has {
			now++
		}
	}
	switch {
	case before == 0:
		return ""
	case now == 0:
		return fmt.Sprintf("Each agent now sees all its lessons. Before, %d of %d saw only a part.", before, len(t.Sizes))
	}
	return fmt.Sprintf("%d of %d agents see only a part of their lessons. Before, %d did.", now, len(t.Sizes), before)
}

func splitSides(t councils.Topic, says []councils.Say) []splitSide {
	first, ok := proposalOf(t, t.Chosen)
	if !ok {
		return nil
	}
	who := t.Agreed
	if len(who) == 0 {
		who = []string{first.Seat}
	}
	sides := []splitSide{{Who: who, Text: first.Text}}
	if second, ok := proposalOf(t, t.Second); ok {
		return append(sides, splitSide{Who: t.SecondBy, Text: second.Text})
	}
	against := splitSide{Who: slices.DeleteFunc(slices.Clone(t.Against), func(seat string) bool { return slices.Contains(who, seat) })}
	for _, say := range says {
		if say.Stand == councils.StandObject && say.Proposal == first.N && slices.Contains(against.Who, say.Seat) {
			against.Text = say.Text
		}
	}
	if against.Text != "" {
		sides = append(sides, against)
	}
	return sides
}

func stanceWords(d dayretro.Day, t councils.Topic, say councils.Say) string {
	author := ""
	p, known := proposalOf(t, say.Proposal)
	if known && p.Seat != say.Seat {
		author = seatName(d, p.Seat)
	}
	switch {
	case say.Stand == councils.StandPropose:
		return "new proposal"
	case say.Stand == councils.StandAgree && author != "":
		return "agrees with " + author
	case say.Stand == councils.StandAgree:
		return "keeps its proposal"
	case say.Stand == councils.StandObject && author != "":
		return "against " + author + "’s proposal"
	case say.Stand == councils.StandObject && known:
		return "takes its proposal back"
	case say.Stand == councils.StandObject:
		return "objects to the problem"
	case say.To != "":
		return "answers " + seatName(d, say.To)
	}
	return ""
}

func roundTitle(d dayretro.Day, t councils.Topic, round, last int) string {
	title := "Round " + strconv.Itoa(round)
	if round != last {
		return title
	}
	switch t.State {
	case councils.TopicAgreed:
		return title + keySeparator + "agreed on " + proposalName(d, t)
	case councils.TopicSplit:
		return title + keySeparator + "not agreed"
	}
	return title
}

func proposalName(d dayretro.Day, t councils.Topic) string {
	chosen, ok := proposalOf(t, t.Chosen)
	if !ok {
		return "a proposal"
	}
	var own []int
	for _, p := range t.Proposals {
		if p.Seat == chosen.Seat {
			own = append(own, p.N)
		}
	}
	word := "proposal"
	if i := slices.Index(own, chosen.N); len(own) > 1 && i < len(ordinals) {
		word = ordinals[i] + " proposal"
	}
	return seatName(d, chosen.Seat) + "’s " + word
}

func decidedWithout(d dayretro.Day, acts []councils.Act) []string {
	var out []string
	for _, act := range acts {
		here := slices.ContainsFunc(daySeats(d), func(s councils.Seat) bool {
			return s.Spoke && (s.Role == act.Role || slices.Contains(s.Roles, act.Role))
		})
		if !here && act.Role != dayretro.RoleBacklog && !slices.Contains(out, act.Role) {
			out = append(out, act.Role)
		}
	}
	return out
}

func seenText(saw, had int) string {
	if saw < had {
		return fmt.Sprintf("%d of %d", saw, had)
	}
	return "all " + strconv.Itoa(had)
}

func seePartLine(part, all int) string {
	if part == 0 {
		return ""
	}
	return fmt.Sprintf("%d of %d agents see only a part of their lessons.", part, all)
}

func dayTime(at, now time.Time) string {
	if at.In(time.Local).Format(time.DateOnly) == now.In(time.Local).Format(time.DateOnly) {
		return "today at " + at.In(time.Local).Format(clockLayout)
	}
	return at.In(time.Local).Format("on " + dayLayout + " at " + clockLayout)
}

func tidyCounts(rows []dayretro.TidyRow) string {
	counts := map[string]int{}
	for _, r := range rows {
		counts[tidyDone[r.Group]]++
	}
	var out []string
	for _, word := range []string{"merged", "removed", "moved", "changed", "to the backlog"} {
		n := counts[word]
		switch {
		case n == 0:
		case len(out) == 0:
			out = append(out, countNoun(n, "lesson")+" "+word)
		default:
			out = append(out, strconv.Itoa(n)+" "+word)
		}
	}
	return strings.Join(out, ", ")
}

type tidyFacts struct {
	Days  []dayretro.Day
	Now   time.Time
	Rows  []dayretro.TidyRow
	Part  int
	All   int
	Agent func(id string) string
	Owner func(note string) string
}

func tidyLines(d dayretro.Day, f tidyFacts) (tidyWords, bool) {
	t := d.Tidy
	since, off := dayretro.TidyOff(f.Days)
	newest := len(f.Days) > 0 && f.Days[0].ID == d.ID
	runs := slices.ContainsFunc(f.Days, dayretro.Day.Open)
	offNote := "off since " + since.In(time.Local).Format(dayLayout)
	switch {
	case d.Open():
		return tidyWords{}, false
	case t != nil && t.Undone != nil:
		w := tidyWords{Note: "undone"}
		line := "You undid it " + dayTime(*t.Undone, f.Now) + "."
		if kept := keptLine(t.Kept, f.Owner); kept != "" {
			line += " " + kept
		}
		if off {
			w.Note, w.Run = offNote, !runs
			line = joinWith(" ", line, seePartLine(f.Part, f.All))
		}
		w.Lines = []string{line}
		return w, true
	case t == nil || t.State == dayretro.TidySkipped && offAt(f.Days, d):
		if !offAt(f.Days, d) {
			return tidyWords{}, false
		}
		w := tidyWords{Note: "off that night"}
		if off {
			w.Note, w.Run = offNote, newest && !runs
		}
		if line := seePartLine(f.Part, f.All); off && newest && line != "" {
			w.Lines = []string{line}
		}
		return w, true
	case t.State == dayretro.TidyFailed:
		w := tidyWords{Note: "did not finish", Lines: []string{tidyFailure(d.Runs[dayretro.JobTidy])}}
		if newest && !off {
			w.Lines[0] += textTidyAgain
		}
		return w, true
	case t.State == dayretro.TidySkipped:
		return tidyWords{Note: "not needed", Lines: []string{textTidyIdle}}, true
	case t.State != dayretro.TidyApplied:
		return tidyWords{}, false
	}
	w := tidyWords{Table: len(t.Sizes) > 0, Quiet: seenLine(t) == ""}
	had, has := 0, 0
	for _, s := range t.Sizes {
		had, has = had+s.Had, has+s.Has
	}
	w.Note = fmt.Sprintf("%d → %d lessons", had, has)
	if counts := tidyCounts(f.Rows); w.Quiet && counts != "" {
		w.Note = counts
	}
	if t.Own > 0 {
		w.Lines = append(w.Lines, fmt.Sprintf("It also took the %s the agents had written for themselves: the useful ones are lessons now, the rest was removed.", countNoun(t.Own, "note")))
	}
	for _, agent := range t.Left {
		name := f.Agent(agent)
		if t.Sizes[agent].Sees > 0 {
			w.Lines = append(w.Lines, "The notes you wrote for "+name+" and the lessons you brought back are longer than what an agent sees at once. The cleanup does not change them, so "+name+" does not see all its lessons. Shorten them on its page.")
			continue
		}
		w.Lines = append(w.Lines, "The notes you wrote for "+name+" are longer than what an agent sees at once. The cleanup does not change your notes, so "+name+" sees no lessons. Shorten them on its page.")
	}
	first, blocked := dayretro.UndoFirst(f.Days, d.ID)
	switch {
	case d.Dropped:
		w.Lines = append(w.Lines, textTidyGone)
	case blocked:
		w.Lines = append(w.Lines, "To undo this one, undo the cleanup of "+dayName(first)+" first.")
	case dayretro.TidyRuns(f.Days):
		w.Lines = append(w.Lines, textTidyRuns)
	default:
		w.Undo = true
	}
	return w, true
}

func offAt(days []dayretro.Day, d dayretro.Day) bool {
	at := d.At
	known := slices.Clone(days)
	for i, day := range known {
		if day.Tidy != nil && day.Tidy.Undone != nil && day.Tidy.Undone.After(at) {
			tidy := *day.Tidy
			tidy.Undone = nil
			known[i].Tidy = &tidy
		}
	}
	_, off := dayretro.TidyOff(slices.DeleteFunc(known, func(day dayretro.Day) bool { return day.At.After(at) }))
	return off
}

func keptLine(kept []string, owner func(note string) string) string {
	if len(kept) == 0 {
		return ""
	}
	counts := map[string]int{}
	var order []string
	for _, note := range kept {
		name := owner(note)
		if counts[name] == 0 {
			order = append(order, name)
		}
		counts[name]++
	}
	words := make([]string, 0, len(order))
	for _, name := range order {
		n := strconv.Itoa(counts[name])
		if counts[name] == 1 {
			n = "one"
		}
		words = append(words, n+" of "+name)
	}
	return countNoun(len(kept), "note") + " had changed since the cleanup and stayed: " + strings.Join(words, ", ") + "."
}

func undoQuestion(d dayretro.Day) (title, message string) {
	had, part := 0, 0
	for _, s := range d.Tidy.Sizes {
		had += s.Had
		if s.Saw < s.Had {
			part++
		}
	}
	message = "All " + countNoun(had, "lesson") + " come back"
	if d.Tidy.Own > 0 {
		message = "All " + countNoun(had, "lesson") + " and the agents’ own notes come back"
	}
	if part > 0 {
		message += fmt.Sprintf(", and %d of %d agents again see only a part", part, len(d.Tidy.Sizes))
	}
	return "Undo the cleanup of " + dayName(d) + "?", message + ". A note changed after the cleanup stays as it is now. The nightly cleanup stays off until you run it."
}

func lessonFor(titles []string, idea bool) string {
	var parts []string
	if len(titles) > 0 {
		parts = append(parts, "lesson for "+texts.And(titles))
	}
	if idea {
		parts = append(parts, "backlog idea")
	}
	return strings.Join(parts, keySeparator)
}

func forAll(verb, one string, n int) string {
	switch n {
	case 0, 1:
		return verb + one
	case 2:
		return verb + " for both"
	}
	return verb + " for all " + strconv.Itoa(n)
}

func hadLine(names []string, sizes []dayretro.Size, shared bool) string {
	had, same, all := 0, true, true
	for _, s := range sizes {
		had += s.Had
		same = same && s.Has == sizes[0].Has
		all = all && s.Sees == s.Has
	}
	sees := "sees all of them"
	if !all {
		sees = "sees only a part of them"
	}
	the := ""
	if shared {
		the = "the same "
	}
	switch {
	case len(sizes) == 0:
		return ""
	case len(sizes) == 1:
		return fmt.Sprintf("%s had %s. Now it has %d and %s.", names[0], countNoun(had, "lesson"), sizes[0].Has, sees)
	case same:
		return fmt.Sprintf("The %s had %s. Now each has %s%d and %s.", countWord(len(sizes)), countNoun(had, "lesson"), the, sizes[0].Has, sees)
	}
	parts := make([]string, 0, len(sizes))
	for i, s := range sizes {
		parts = append(parts, names[i]+" "+strconv.Itoa(s.Has))
	}
	return fmt.Sprintf("The %s had %s. Now %s, and each %s.", countWord(len(sizes)), countNoun(had, "lesson"), texts.And(parts), sees)
}

func joinWith(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), sep)
}

func noRoomLine(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0] + " has no room: with this one back, it does not see its oldest lesson until the next cleanup."
	}
	return texts.And(names) + " have no room: with this one back, they do not see their oldest lesson until the next cleanup."
}

func givenWords(names []string, added bool) string {
	switch {
	case len(names) == 0:
		return ""
	case added:
		return "given to " + texts.And(names)
	}
	return "also given to " + texts.And(names)
}

func tidyFailure(job councils.Seat) string {
	switch {
	case job.State == councils.SeatIn:
		return textTidyLost
	case job.LimitBack != nil || job.Why == councils.WhyLimit || job.Why == councils.WhyLate:
		return textTidyLimit
	}
	return textTidyFailed
}

func stillGone(kept []keptNote) error {
	if len(kept) == 0 {
		return nil
	}
	names := make([]string, 0, len(kept))
	for _, k := range kept {
		names = append(names, k.Agent)
	}
	return errors.New("Not brought back to " + texts.And(names) + ": the lesson changed after the cleanup, or the memory is full.")
}

func roundAmount(usd float64) amount {
	return amount{USD: usd, Tenths: int(math.Round(usd * 10))}
}

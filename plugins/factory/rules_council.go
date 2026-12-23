package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
)

const (
	lateAfter = time.Hour

	outcomeOn   = "on"
	outcomeBack = "back"
	outcomeUser = "user"

	whyNoOpinion  = "no expert gave an opinion"
	whyLate       = "still limited after 60 minutes"
	whyNobody     = "nobody fills this role"
	whySilentSeat = "it ended its turn without an opinion"
	whyCrashed    = "crashed twice"
	whyWentOn     = "the user went on without it"
	noReason      = "no reason given"

	headFinished  = "Experts finished"
	headVoted     = "Experts voted"
	headVote      = "The vote "
	markVoteToYou = "The card went to you."

	barFinal = "final"
	barCode  = "code"
)

type seatFault struct {
	Role, Other Role
	Agent       Address
}

func expertsBar(s Step) string {
	switch {
	case isFinal(s):
		return barFinal
	case s.Code && s.Kind != kindReview:
		return barCode
	}
	return ""
}

func seatFaults(b Board, ids []string, workers func(Role) []Address) []seatFault {
	var out []seatFault
	only := map[Address]Role{}
	for _, id := range ids {
		r, ok := roleOf(b, id)
		if !ok {
			continue
		}
		who := workers(r)
		switch len(who) {
		case 0:
			out = append(out, seatFault{Role: r})
		case 1:
			if other, twice := only[who[0]]; twice {
				out = append(out, seatFault{Role: r, Other: other, Agent: who[0]})
				continue
			}
			only[who[0]] = r
		}
	}
	return out
}

func (f seatFault) nobody() bool { return f.Agent == "" }

func (c Card) opinionsUnposted() bool {
	return c.council != nil && c.council.Closed && !c.council.Posted
}

func (s seat) open() bool {
	return s.State == seatWaiting || s.State == seatWorking
}

func (s seat) limitedAt(now time.Time) bool {
	return s.open() && s.Limited && (s.LimitBack == nil || s.LimitBack.After(now))
}

func tally(rule string, n, yes, no int) string {
	if n > 0 && rule == ruleMajority {
		switch {
		case 2*yes > n:
			return outcomeOn
		case 2*no > n:
			return outcomeBack
		}
		return outcomeUser
	}
	switch {
	case no > 0:
		return outcomeBack
	case n > 0 && yes == n:
		return outcomeOn
	}
	return outcomeUser
}

func (k *council) votes() (n, yes, no int) {
	for _, s := range k.Seats {
		switch {
		case s.State != seatIn:
		case s.Word == wordAgainst:
			no++
		default:
			yes++
		}
	}
	return len(k.Seats), yes, no
}

func lateAt(k *council, now time.Time) *time.Time {
	if k.Kind == councilOpinions && k.count(seatIn) == 0 {
		return nil
	}
	open := false
	for _, s := range k.Seats {
		if !s.open() {
			continue
		}
		if !s.limitedAt(now) {
			return nil
		}
		open = true
	}
	switch {
	case !open:
		return nil
	case k.Deadline != nil:
		return k.Deadline
	}
	at := now.Add(lateAfter)
	return &at
}

func (c *Card) settleSeats(k *council) bool {
	if slices.ContainsFunc(k.Seats, seat.open) {
		return false
	}
	k.Deadline = nil
	switch {
	case k.Kind == councilVotes:
		k.Closed, k.Outcome = true, k.result()
	case k.count(seatIn) > 0 || k.count(seatSkipped) == len(k.Seats):
		k.Closed, c.State = true, stateQueued
	default:
		k.Over, c.State, c.Why = true, stateBlocked, whyNoOpinion
	}
	return true
}

func (k *council) result() string {
	n, yes, no := k.votes()
	return tally(k.Rule, n, yes, no)
}

func (c *Card) tickSeats(now time.Time) bool {
	changed := false
	for _, k := range c.councils() {
		if k.Closed || k.Over {
			continue
		}
		if !c.live(k) {
			k.Over, changed = true, true
			continue
		}
		late := lateAt(k, now)
		if !timesEqual(late, k.Deadline) {
			k.Deadline, changed = late, true
		}
		if late == nil || now.Before(*late) {
			continue
		}
		for i := range k.Seats {
			if k.Seats[i].open() {
				k.Seats[i].State, k.Seats[i].Why, k.Seats[i].Fresh = seatMissing, whyLate, true
			}
		}
		c.settleSeats(k)
		changed = true
	}
	return changed
}

func (k *council) inOrder() []seat {
	seats := slices.Clone(k.Seats)
	if !k.Closed && !k.Over {
		return seats
	}
	rank := func(s seat) int {
		switch {
		case s.State == seatIn:
			return slices.Index([]string{wordAgainst, wordRemarks, "", wordAgree}, s.Word)
		case s.State == seatSkipped:
			return 4
		}
		return 2
	}
	slices.SortStableFunc(seats, func(x, y seat) int { return cmp.Compare(rank(x), rank(y)) })
	return seats
}

func (k *council) summary() string {
	groups := map[string][]string{}
	add := func(group, name string) { groups[group] = append(groups[group], name) }
	for _, s := range k.Seats {
		name := cmp.Or(s.Title, s.Role)
		switch {
		case s.State == seatIn:
			add(s.Word, name)
		case s.State == seatSkipped && !s.ByUser:
			add(seatSkipped, name+" ("+cmp.Or(s.Why, noReason)+")")
		case s.open():
			add(seatMissing, name)
		default:
			add(seatMissing, name+" ("+cmp.Or(s.Why, noReason)+")")
		}
	}
	var out []string
	for _, g := range [][2]string{{wordAgainst, "against"}, {wordRemarks, "remarks"}, {seatMissing, "no opinion"}, {wordAgree, "agrees"}, {seatSkipped, "left out by the Analyst"}} {
		if names := groups[g[0]]; len(names) > 0 {
			out = append(out, g[1]+": "+strings.Join(names, ", "))
		}
	}
	return strings.Join(out, "; ")
}

func (k *council) markText(endedEarly bool) string {
	in, of := k.count(seatIn), len(k.Seats)-k.leftOut()
	count := strconv.Itoa(in) + " of " + strconv.Itoa(of)
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	votes := k.Kind == councilVotes
	switch {
	case votes && k.Closed:
		add(headVoted + ".")
	case votes && endedEarly:
		add("The vote ended early. %s had voted.", count)
	case votes:
		add("The vote stopped. %s had voted.", count)
	case k.Closed:
		add(headFinished + ".")
	case in == 0 && !slices.ContainsFunc(k.Seats, seat.open):
		add("No expert gave an opinion.")
	default:
		add("Experts stopped. %s were done.", count)
	}
	word := func(w string) []seat {
		return slices.DeleteFunc(slices.Clone(k.Seats), func(s seat) bool { return s.State != seatIn || s.Word != w })
	}
	one := func(seats []seat, single, many string) {
		switch len(seats) {
		case 0:
		case 1:
			add("%s %s.", namesOf(seats), single)
		default:
			add("%s %s.", namesOf(seats), many)
		}
	}
	one(word(wordAgainst), "is against", "are against")
	if votes {
		one(slices.Concat(word(wordAgree), word(wordRemarks)), "is for", "are for")
	} else {
		one(word(wordRemarks), "has remarks", "have remarks")
		one(word(wordAgree), "agrees", "agree")
	}
	for _, s := range k.Seats {
		switch {
		case s.State == seatIn:
		case s.open():
			add("%s had not finished.", s.name())
		case s.State == seatSkipped && s.ByUser && votes:
			add("The vote went on without %s.", s.name())
		case s.State == seatSkipped && s.ByUser:
			add("The card went on without %s.", s.name())
		case s.State == seatSkipped:
			add("The Analyst left %s out: %s.", s.name(), strings.TrimSuffix(cmp.Or(s.Why, noReason), "."))
		case votes:
			add("%s did not vote: %s.", s.name(), strings.TrimSuffix(cmp.Or(s.Why, noReason), "."))
		default:
			add("%s gave no opinion: %s.", s.name(), strings.TrimSuffix(cmp.Or(s.Why, noReason), "."))
		}
	}
	if votes && k.Closed {
		out = append(out, map[string]string{outcomeOn: "The card goes on.", outcomeBack: "It goes back with the reasons.", outcomeUser: markVoteToYou}[k.Outcome])
	}
	if votes && !k.Closed && !endedEarly && k.Outcome == outcomeUser {
		out = append(out, markVoteToYou)
	}
	return strings.Join(out, " ")
}

func (k *council) panelTitle() string {
	if k.Kind == councilVotes {
		return "Votes"
	}
	return "Opinions"
}

func (k *council) panelLine(reqs []Request) string {
	of := len(k.Seats) - k.leftOut()
	if !k.Closed && !k.Over {
		others := 0
		asks := false
		for _, s := range k.Seats {
			switch {
			case !s.open():
			case s.asks(reqs):
				asks = true
			default:
				others++
			}
		}
		count, missing := k.progress()
		switch {
		case k.Kind == councilVotes:
			return joinRow(count+" voted", missing, ruleNeeds(k.Rule, len(k.Seats)))
		case asks && others > 0:
			return joinRow(count+" done", missing, "the others go on")
		}
		return joinRow(count+" done", missing)
	}
	var out []string
	add := func(n int, one, many string) {
		switch n {
		case 0:
		case 1:
			out = append(out, "1 "+one)
		default:
			out = append(out, strconv.Itoa(n)+" "+many)
		}
	}
	said := map[string]int{}
	for _, s := range k.Seats {
		if s.State == seatIn {
			said[s.Word]++
		}
	}
	if k.Kind == councilVotes {
		add(said[wordAgree]+said[wordRemarks], "for", "for")
		add(said[wordAgainst], "against", "against")
	} else {
		add(said[wordAgainst], "against", "against")
		add(said[wordRemarks], "with remarks", "with remarks")
		add(said[wordAgree], "agrees", "agree")
	}
	add(of-k.count(seatIn), "missing", "missing")
	add(k.leftOut(), "left out", "left out")
	return strings.Join(out, keySeparator)
}

func (k *council) progress() (count, missing string) {
	of, in, gone := len(k.Seats)-k.leftOut(), k.count(seatIn), 0
	for _, s := range k.Seats {
		if s.State == seatMissing || s.State == seatSkipped && s.ByUser {
			gone++
		}
	}
	if gone > 0 {
		missing = strconv.Itoa(gone) + " missing"
	}
	return strconv.Itoa(in) + " of " + strconv.Itoa(of), missing
}

func ruleNeeds(rule string, n int) string {
	if rule == ruleMajority {
		return "the card goes on with " + strconv.Itoa(n/2+1) + " for"
	}
	return "all " + strconv.Itoa(n) + " must be for"
}

func (k *council) verdictLine(returns int) string {
	n, yes, no := k.votes()
	var against, missing []seat
	for _, s := range k.Seats {
		switch {
		case s.State == seatIn && s.Word == wordAgainst:
			against = append(against, s)
		case s.State != seatIn:
			missing = append(missing, s)
		}
	}
	if k.result() == outcomeBack && returns > 0 {
		verb := " is"
		if len(against) > 1 {
			verb = " are"
		}
		return namesOf(against) + verb + " still against after " + countNoun(returns, "return") + "."
	}
	line := fmt.Sprintf("The experts did not decide: %d for, %d against", yes, no)
	if len(missing) > 0 {
		line += ", no vote from " + namesOf(missing)
	}
	return line + ". " + capital(strings.Replace(ruleNeeds(k.Rule, n), "the card", "a card", 1)) + "."
}

func (s seat) asks(reqs []Request) bool {
	if s.State != seatWorking {
		return false
	}
	q, ok := openQuestion(reqs, s.Run)
	return ok && isUserAddress(q.To)
}

func (s seat) limitWords() string {
	if s.LimitBack == nil {
		return ""
	}
	return s.LimitBack.In(time.Local).Format(clockLayout)
}

func wordText(word string, vote bool) string {
	if vote {
		return map[string]string{wordAgree: "For", wordRemarks: "For, with a remark", wordAgainst: "Against"}[word]
	}
	return map[string]string{wordAgree: "Agrees", wordRemarks: "Has remarks", wordAgainst: "Against"}[word]
}

func wordTone(word string) string {
	return map[string]string{wordAgree: sdui.PartAgrees, wordRemarks: sdui.PartRemarks, wordAgainst: sdui.PartAgainst}[word]
}

func (s seat) words(k *council, lead string, on seatNow) (state, tone, detail string) {
	votes := k.Kind == councilVotes
	none := "No opinion"
	if votes {
		none = "No vote"
	}
	if s.Tries > 1 && s.Fault != "" && s.open() {
		detail = "The first try failed: " + s.Fault
	}
	switch {
	case s.asks(on.Reqs):
		return "Asks you", sdui.PartAsks, ""
	case s.limitedAt(on.Now):
		if k.Deadline != nil {
			at := k.Deadline.In(time.Local).Format(clockLayout)
			detail = lead + " starts without it at " + at + ", an hour after the others."
			if votes {
				detail = "The vote ends without it at " + at + ", an hour after the others."
			}
		}
		back := s.limitWords()
		switch {
		case back != "" && votes:
			return "At its usage limit, back " + back, sdui.PartQueued, detail
		case back != "":
			return "Usage limit, back " + back, sdui.PartQueued, detail
		}
		return "Waits", sdui.PartQueued, cmp.Or(detail, capital(s.Why))
	case s.State == seatWaiting && on.Busy != "":
		return "Waits, busy with " + on.Busy, sdui.PartQueued, detail
	case s.State == seatWaiting:
		return "Waits", sdui.PartQueued, detail
	case s.State == seatWorking:
		state = "Working"
		switch {
		case s.Tries > 1:
			state = "Second try"
		case votes:
			state = "Reading the result"
		}
		if d := on.Now.Sub(s.At); d >= time.Minute && (!votes || s.Tries > 1) {
			state += keySeparator + awayDuration(d)
		}
		return state, sdui.PartWork, detail
	case s.State == seatSkipped && s.ByUser:
		return "Left out by you", sdui.PartMissing, ""
	case s.State == seatSkipped:
		return "Left out by the Analyst", sdui.PartMissing, s.Why
	}
	switch s.Why {
	case whyCrashed:
		detail = "Its session failed twice."
		if k.Over {
			none = "Failed twice"
			detail = cmp.Or(s.Fault, detail)
		}
	case whyLate:
		if back := s.limitWords(); votes && back != "" {
			return none + keySeparator + "usage limit until " + back, sdui.PartMissing, ""
		}
		detail = "It was at its usage limit an hour after the others."
	case whyNobody:
		detail = "Nobody has this role."
	case whySilentSeat:
		detail = "It ended its turn without an answer."
	default:
		detail = capital(s.Why)
	}
	return none, sdui.PartMissing, detail
}

func withoutWords(b Board, k *council, s seat) (title, message string) {
	title = "Continue without " + s.name() + "?"
	if k.Kind == councilVotes {
		n := len(k.Seats)
		if k.Rule == ruleMajority {
			return title, fmt.Sprintf("The vote goes on without %s. %d of the %d votes must be for.", s.name(), n/2+1, n)
		}
		return title, fmt.Sprintf("All %d must be for, so this vote cannot pass. If nobody is against, you decide.", n)
	}
	in := k.count(seatIn)
	left := slices.ContainsFunc(k.Seats, func(o seat) bool { return o.Role != s.Role && o.open() })
	lead := stepLead(b, k.Step)
	switch {
	case left:
		message = lead + " starts when the others are done."
	case in == 0 && k.count(seatMissing) > 0:
		message = "No expert gave an opinion, so the card stops and waits for you."
	case in == 0:
		message = lead + " starts now with no opinion."
	default:
		message = lead + " starts now with " + countNoun(in, "opinion") + "."
	}
	return title, message + " The card will say that you left " + s.name() + " out."
}

func (k *council) headline(b Board, c Card, busy map[string]string, now time.Time) lineWords {
	since := "since " + clockOrDate(k.Opened, now)
	if k.Over && c.State == stateBlocked {
		return lineWords{Icon: "exclamationmark.triangle", Tone: toneDanger, Text: wordStuck + keySeparator + whyNoOpinion, Detail: "since " + clockOrDate(c.Updated, now), Stacked: true}
	}
	if k.Kind == councilVotes {
		return lineWords{Icon: "play.circle", Text: "Experts vote", Detail: since, Stacked: true}
	}
	if s, why := k.waitsFor(busy, now); s != nil {
		return lineWords{Icon: "clock", Text: "Waits for " + s.name(), Detail: joinRow(why, since), Stacked: true}
	}
	n := len(k.Seats) - k.leftOut()
	return lineWords{Icon: "play.circle", Text: "Experts at work", Detail: joinRow(stepLead(b, k.Step)+" starts when all "+strconv.Itoa(n)+" are done", since), Stacked: true}
}

func (k *council) waitsFor(busy map[string]string, now time.Time) (*seat, string) {
	var waits *seat
	for i, s := range k.Seats {
		switch {
		case !s.open():
		case s.State == seatWorking && !s.limitedAt(now):
			return nil, ""
		case waits == nil:
			waits = &k.Seats[i]
		}
	}
	switch {
	case waits == nil:
		return nil, ""
	case waits.limitedAt(now) && waits.LimitBack != nil:
		return waits, "at its usage limit, back " + waits.limitWords()
	case waits.limitedAt(now):
		return waits, cmp.Or(waits.Why, "at its usage limit")
	case busy[waits.Role] != "":
		return waits, "busy with " + busy[waits.Role]
	}
	return waits, ""
}

func (k *council) entryKind() string {
	if k.Kind == councilVotes {
		return entryVote
	}
	return entryOpinion
}

func councilEntryID(council, part string) string {
	sum := sha256.Sum256([]byte(council + "/" + part))
	return "fe_" + hex.EncodeToString(sum[:8])
}

var ruleWords = map[string]string{
	ruleAll:      "all must be for it",
	ruleMajority: "more than half must be for it",
}

func (c Card) lastVote() *council {
	if k := c.ballot; k != nil && k.Closed && !k.Over && k.Step == c.Step {
		return k
	}
	return nil
}

func (c Card) voteCount() string {
	k := c.lastVote()
	if k == nil {
		return ""
	}
	_, yes, no := k.votes()
	return fmt.Sprintf("%d for, %d against", yes, no)
}

func (c Card) voteLine() string {
	if count := c.voteCount(); count != "" {
		return "Vote: " + count
	}
	return ""
}

func (c Card) voteReturn() string {
	n := c.Loops[c.Step+reviseKey]
	if k := c.lastVote(); k == nil || k.Outcome != outcomeBack || n == 0 {
		return ""
	}
	return fmt.Sprintf("return %d of %d from the vote", n, reviseCap)
}

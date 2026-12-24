package council

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MostRounds = 3

	mostPoints   = 5
	mostSays     = 20
	mostTitle    = 60
	mostText     = 1000
	mostSay      = 600
	mostFaults   = 20
	leastAgree   = 2
	pointPrefix  = "p"
	numberPrefix = "#"
)

type faults []string

type position struct {
	n       int
	agree   []string
	against []string
}

func NewTalk(facts, roles []string, longestAct int) *Talk {
	return &Talk{Phase: PhaseAlone, Rounds: MostRounds, Facts: slices.Clone(facts), Roles: slices.Clone(roles), MostText: longestAct}
}

func (t *Talk) lastRound() bool { return t.Round >= min(t.Rounds, MostRounds) }

func (t *Talk) lastClosed() int {
	switch t.Phase {
	case PhaseAlone:
		return -1
	case PhaseTogether:
		return t.Round - 1
	}
	return t.Round
}

func (c Council) roundOver() bool {
	return c.Talk != nil && c.Talk.Phase == PhaseTogether && c.Open() && !c.seatsOpen()
}

func (c *Council) closeAlone() bool {
	if c.Talk == nil || c.Talk.Phase != PhaseAlone || c.seatsOpen() {
		return false
	}
	c.Talk.Phase = PhaseTopics
	return true
}

func (c *Council) hears(run string, round int) error {
	switch {
	case c.Talk == nil || !c.Open():
		return ErrOver
	case c.ByRun(run) == nil:
		return ErrNotSeated
	case c.Talk.Phase != PhaseAlone && c.Talk.Phase != PhaseTogether:
		return fmt.Errorf("%w: no round is open now, wait for your next prompt", ErrNotOpen)
	case round != c.Talk.Round:
		return fmt.Errorf("%w: you gave round %d, round %d is open", ErrNotOpen, round, c.Talk.Round)
	}
	return nil
}

func (c *Council) checkAnswer(run string, a *Answer) error {
	var out faults
	at := slices.IndexFunc(c.Seats, func(s Seat) bool { return s.Run == run })
	if c.Talk.Phase == PhaseAlone {
		c.checkAlone(&out, at, a)
	} else {
		c.checkSays(&out, a)
	}
	return out.err()
}

func (c *Council) checkAlone(out *faults, at int, a *Answer) {
	a.None = strings.TrimSpace(a.None)
	switch {
	case len(a.Says) > 0:
		out.add("says: you answer alone now, so give points or none")
	case (len(a.Points) > 0) == (a.None != ""):
		out.add("give points, or none with the reason: one of the two")
	case len(a.Points) > mostPoints:
		out.add("points: there are %d, the limit is %d", len(a.Points), mostPoints)
	}
	out.text("none", &a.None, mostText, false)
	a.Points = slices.Clone(a.Points)
	for i := range a.Points {
		p, where := &a.Points[i], "point "+strconv.Itoa(i+1)
		p.ID = pointPrefix + strconv.Itoa(at+1) + "." + strconv.Itoa(i+1)
		out.text(where+": title", &p.Title, mostTitle, true)
		out.text(where+": text", &p.Text, mostText, true)
		p.Refs = slices.Clone(p.Refs)
		for j := range p.Refs {
			c.Talk.checkFact(out, where+": refs", &p.Refs[j])
		}
		if p.Proposal != nil {
			next := *p.Proposal
			p.Proposal = &next
			out.text(where+": proposal", &next.Text, mostText, true)
			next.Acts = c.Talk.checkActs(out, where, next.Acts)
		}
	}
}

func (c *Council) checkSays(out *faults, a *Answer) {
	if len(a.Points) > 0 || a.None != "" {
		out.add("points and none belong to the answer alone, give says")
	}
	switch n := len(a.Says); {
	case n == 0:
		out.add("says: give at least one, with stand pass when you have nothing to add")
	case n > mostSays:
		out.add("says: there are %d, the limit is %d", n, mostSays)
	}
	a.Says = slices.Clone(a.Says)
	seen := map[string]bool{}
	for i := range a.Says {
		say, where := &a.Says[i], "say "+strconv.Itoa(i+1)
		say.Round, say.Seat, say.At = 0, "", time.Time{}
		c.checkSay(out, where, say)
		key := say.Topic + "/" + strconv.Itoa(say.Proposal)
		if seen[key] {
			out.add("%s: you spoke on this proposal of topic %s already in this call", where, say.Topic)
		}
		seen[key] = true
	}
}

func (c *Council) checkSay(out *faults, where string, say *Say) {
	i := slices.IndexFunc(c.Talk.Topics, func(t Topic) bool { return t.ID == say.Topic })
	if i < 0 || c.Talk.Topics[i].State != TopicOpen {
		out.add("%s: there is no open topic %q", where, say.Topic)
		return
	}
	topic := c.Talk.Topics[i]
	if say.To = strings.TrimSpace(say.To); say.To != "" && !slices.ContainsFunc(c.Seats, func(s Seat) bool { return s.isNamed(say.To) }) {
		out.add("%s: to: nobody here is %q", where, say.To)
	}
	proves, known := false, topic.has(say.Proposal)
	switch say.Stand {
	case StandAgree:
		proves = true
		if !known {
			out.add("%s: agree names a proposal of topic %s, and %d is none", where, topic.ID, say.Proposal)
		}
	case StandObject:
		proves = true
		if !known && (say.Proposal != 0 || len(topic.Proposals) > 0) {
			out.add("%s: object names a proposal of topic %s, and %d is none", where, topic.ID, say.Proposal)
		}
	case StandPropose:
		switch {
		case c.Talk.lastRound():
			out.add("%s: this is the last round, it takes no new proposal", where)
		case say.Proposal != 0:
			out.add("%s: a new proposal gets its number later, leave proposal out", where)
		}
	case StandPass:
		if say.Proposal != 0 {
			out.add("%s: pass goes by a whole topic, leave proposal out", where)
		}
	default:
		out.add("%s: stand must be one of %s", where, strings.Join([]string{StandAgree, StandObject, StandPropose, StandPass}, ", "))
	}
	longest := mostSay
	if say.Stand == StandPropose {
		longest = mostText
		say.Acts = c.Talk.checkActs(out, where, say.Acts)
	} else if len(say.Acts) > 0 {
		out.add("%s: only a new proposal has acts", where)
	}
	out.text(where+": text", &say.Text, longest, say.Stand != StandPass)
	if proves || strings.TrimSpace(say.Fact) != "" {
		c.Talk.checkFact(out, where+": fact", &say.Fact)
	}
}

func (t *Talk) checkFact(out *faults, where string, fact *string) {
	*fact = bareFact(*fact)
	is := func(known string) bool { return *fact != "" && bareFact(known) == *fact }
	if !slices.ContainsFunc(t.Facts, is) && !slices.ContainsFunc(t.Topics, func(topic Topic) bool { return slices.ContainsFunc(topic.Points, is) }) {
		out.add("%s: %q is no fact of this discussion: give the number of a card, or the id of a signal or a point, from your prompt", where, *fact)
	}
}

func (t *Talk) checkActs(out *faults, where string, acts []Act) []Act {
	if len(acts) == 0 && len(t.Roles) > 0 {
		out.add("%s: a proposal needs acts: who does what differently", where)
	}
	acts = slices.Clone(acts)
	seen := map[string]bool{}
	for i := range acts {
		act := &acts[i]
		act.Role = strings.TrimSpace(act.Role)
		switch {
		case !slices.Contains(t.Roles, act.Role):
			out.add("%s: acts: the role %q is not one of %s", where, act.Role, strings.Join(t.Roles, ", "))
		case seen[act.Role]:
			out.add("%s: acts: the role %s stands twice", where, act.Role)
		}
		seen[act.Role] = true
		out.text(where+": act of "+act.Role, &act.Text, cmp.Or(t.MostText, mostText), true)
	}
	return acts
}

func (c Council) withProposals(topics []Topic, said map[string]Answer) []Topic {
	out := (&Talk{Topics: topics}).Clone().Topics
	for i := range out {
		t := &out[i]
		t.State, t.Proposals = cmp.Or(t.State, TopicOpen), nil
		for _, s := range c.Seats {
			for _, p := range said[s.Role].Points {
				if p.Proposal != nil && slices.Contains(t.Points, p.ID) {
					t.propose(Proposal{Seat: s.Role, Text: p.Proposal.Text, Acts: p.Proposal.Acts})
				}
			}
		}
	}
	return out
}

func (c Council) SaysOf(said map[string]Answer, round int) []Say {
	var out []Say
	for _, s := range c.Seats {
		a := said[s.Role]
		for _, say := range a.Says {
			say.Round, say.Seat, say.At = round, s.Role, a.At
			out = append(out, say)
		}
	}
	return out
}

func (c *Council) addProposals(says []Say) {
	for _, say := range says {
		if say.Round != c.Talk.Round || say.Stand != StandPropose {
			continue
		}
		for i := range c.Talk.Topics {
			if t := &c.Talk.Topics[i]; t.ID == say.Topic {
				t.propose(Proposal{Seat: say.Seat, Round: say.Round, Text: say.Text, Acts: say.Acts})
			}
		}
	}
}

func (c *Council) nextPhase(says []Say, now time.Time) {
	t := c.Talk
	for i := range t.Topics {
		t.Topics[i] = c.settleTopic(t.Topics[i], says)
	}
	asked := c.asked(says)
	c.Deadline = nil
	if t.lastRound() || len(asked) == 0 {
		for i := range t.Topics {
			t.Topics[i] = splitTopic(t.Topics[i], says)
		}
		t.Phase, c.Closed = PhaseDone, true
		return
	}
	t.Phase, t.Round, t.From = PhaseTogether, t.Round+1, now
	for _, i := range asked {
		c.Seats[i].recall()
	}
}

func (c Council) asked(says []Say) []int {
	var out []int
	for i, s := range c.Seats {
		if s.State == SeatIn && slices.ContainsFunc(c.Talk.Topics, func(t Topic) bool { return t.State == TopicOpen && (c.Talk.Round == 0 || c.hasNews(s, t, says)) }) {
			out = append(out, i)
		}
	}
	return out
}

func (c Council) hasNews(s Seat, t Topic, says []Say) bool {
	return slices.ContainsFunc(t.Proposals, func(p Proposal) bool { return !stood(s.Role, t.ID, p, says) }) ||
		slices.ContainsFunc(says, func(say Say) bool {
			return say.Topic == t.ID && say.Round == c.Talk.Round && say.Seat != s.Role &&
				(s.isNamed(say.To) || say.Stand == StandObject && t.author(say.Proposal) == s.Role)
		})
}

func (c Council) settleTopic(t Topic, says []Say) Topic {
	if t.State != TopicOpen {
		return t
	}
	for _, p := range t.positions(says) {
		if c.agreed(t.proposal(p.n), p) {
			t.State, t.Chosen, t.Agreed = TopicAgreed, p.n, p.agree
			return t
		}
	}
	return t
}

func splitTopic(t Topic, says []Say) Topic {
	if t.State != TopicOpen {
		return t
	}
	t.State = TopicSplit
	at := t.positions(says)
	if len(at) > 0 {
		t.Chosen, t.Agreed, t.Against = at[0].n, at[0].agree, at[0].against
	}
	if len(at) > 1 && len(at[1].agree) > 0 {
		t.Second, t.SecondBy = at[1].n, at[1].agree
	}
	return t
}

func (c Council) agreed(p Proposal, at position) bool {
	if len(at.against) > 0 || len(at.agree) < c.quorum() {
		return false
	}
	return !slices.ContainsFunc(p.Acts, func(act Act) bool {
		here := false
		for _, s := range c.Seats {
			if s.State != SeatIn || !s.plays(act.Role) {
				continue
			}
			if slices.Contains(at.agree, s.Role) {
				return false
			}
			here = true
		}
		return here
	})
}

func (c Council) quorum() int {
	spoke := len(slices.DeleteFunc(slices.Clone(c.Seats), func(s Seat) bool { return !s.Spoke }))
	return max(1, min(leastAgree, spoke))
}

func (t Topic) positions(says []Say) []position {
	out := make([]position, 0, len(t.Proposals))
	for _, p := range t.Proposals {
		seats, last := []string{p.Seat}, map[string]string{p.Seat: StandAgree}
		for _, say := range says {
			if say.Topic != t.ID || say.Proposal != p.N || say.Stand != StandAgree && say.Stand != StandObject {
				continue
			}
			if last[say.Seat] == "" {
				seats = append(seats, say.Seat)
			}
			last[say.Seat] = say.Stand
		}
		at := position{n: p.N}
		for _, seat := range seats {
			if last[seat] == StandAgree {
				at.agree = append(at.agree, seat)
			} else {
				at.against = append(at.against, seat)
			}
		}
		out = append(out, at)
	}
	slices.SortFunc(out, func(x, y position) int {
		return cmp.Or(cmp.Compare(len(y.agree), len(x.agree)), cmp.Compare(y.n, x.n))
	})
	return out
}

func stood(seat, topic string, p Proposal, says []Say) bool {
	return p.Seat == seat || slices.ContainsFunc(says, func(say Say) bool {
		return say.Seat == seat && say.Topic == topic &&
			(say.Stand == StandPass && say.Round > p.Round || say.Stand != StandPropose && say.Proposal == p.N)
	})
}

func (t *Topic) propose(p Proposal) {
	p.N = len(t.Proposals) + 1
	t.Proposals = append(t.Proposals, p)
}

func (t Topic) proposal(n int) Proposal {
	if !t.has(n) {
		return Proposal{}
	}
	return t.Proposals[n-1]
}

func (t Topic) has(n int) bool { return n >= 1 && n <= len(t.Proposals) }

func (t Topic) author(n int) string { return t.proposal(n).Seat }

func (s Seat) plays(role string) bool { return s.Role == role || slices.Contains(s.Roles, role) }

func (s Seat) isNamed(name string) bool {
	name = strings.TrimPrefix(name, "@")
	return name != "" && (strings.EqualFold(name, s.Title) || name == string(s.Agent) || s.plays(name))
}

func bareFact(fact string) string {
	return strings.TrimPrefix(strings.TrimSpace(fact), numberPrefix)
}

func (f *faults) add(format string, args ...any) {
	*f = append(*f, fmt.Sprintf(format, args...))
}

func (f *faults) text(where string, text *string, most int, needed bool) {
	*text = strings.TrimSpace(*text)
	switch n := utf8.RuneCountInString(*text); {
	case n > most:
		f.add("%s has %d characters, the limit is %d", where, n, most)
	case n == 0 && needed:
		f.add("%s is empty", where)
	}
}

func (f faults) err() error {
	if len(f) == 0 {
		return nil
	}
	return Refusal(f)
}

func Refusal(bad []string) error {
	more := ""
	if n := len(bad) - mostFaults; n > 0 {
		more = fmt.Sprintf("; and %d more", n)
	}
	return errors.New("invalid_params: " + strings.Join(bad[:min(len(bad), mostFaults)], "; ") + more)
}

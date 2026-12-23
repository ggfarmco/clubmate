package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/texts"
)

const (
	textPickExperts = "Pick at least 2 experts, or none."
	textPickVoters  = "Pick at least 2 voters."
	textMostSeats   = "Pick at most 6 roles."
	textExpertsVote = "The experts vote after this step, so it needs them. Change who decides there first."
	textNoExperts   = "Not on a step that writes code. A review step can have them."
	textNoFinalVote = "Not at the final gate."
	textNoGate      = "This step has no gate: the card goes on by itself."
	textNotYours    = "decides here. To change that, use Change… on Workflow."
	textSameSeats   = "The experts vote in the sessions they have. A lost session is opened again."
)

type councilDraft struct {
	Base, Now councilSettings
	Others    bool
	Changed   bool
}

func newCouncilDraft(s Step) councilDraft {
	base := councilOf(s)
	return councilDraft{Base: base, Now: base.clean(), Others: base.Committee != nil && len(base.Committee.Roles) > 0}
}

func councilBlocked(s Step, kind string) string {
	if kind == formExperts {
		return map[string]string{barFinal: textNoFinalVote, barCode: textNoExperts}[expertsBar(s)]
	}
	switch {
	case s.Gate == nil || s.Gate.Decider == "":
		return textNoGate
	case s.Gate.Final:
		return textNoFinalVote
	case s.Gate.Decider != userLocal:
		return textNotYours
	}
	return ""
}

func (d councilDraft) voters() []string {
	switch {
	case d.Now.Committee == nil:
		return nil
	case d.Others:
		return d.Now.Committee.Roles
	}
	return d.Now.Experts
}

func (d councilDraft) next() councilSettings {
	next := d.Now.clean()
	if next.Committee != nil && !d.Others {
		next.Committee.Roles = nil
	}
	return next
}

func (d councilDraft) problem(kind string) string {
	picked, few := d.Now.Experts, textPickExperts
	if kind == formDecides {
		picked, few = d.voters(), textPickVoters
	}
	switch n := len(picked); {
	case n > mostSeats:
		return textMostSeats
	case kind == formDecides && d.Now.Committee == nil:
		return ""
	case kind == formExperts && n == 0 && d.Now.Committee != nil && !d.Others:
		return textExpertsVote
	case kind == formExperts && n == 0:
		return ""
	case n < leastSeats:
		return few
	}
	return ""
}

func (d councilDraft) ready(kind string) bool {
	return !d.Changed && d.problem(kind) == "" && !d.next().equal(d.Base)
}

func (d councilDraft) toggled(kind, role string) councilDraft {
	flip := func(roles []string) []string {
		if slices.Contains(roles, role) {
			return slices.DeleteFunc(slices.Clone(roles), func(r string) bool { return r == role })
		}
		return append(slices.Clone(roles), role)
	}
	if kind == formExperts {
		d.Now.Experts = flip(d.Now.Experts)
		return d
	}
	if d.Now.Committee != nil {
		d.Now.Committee = &Committee{Roles: flip(d.Now.Committee.Roles), Rule: d.Now.Committee.Rule}
	}
	return d
}

type voteCase struct{ When, Then string }

func voteLines(rule string, n int, on, lead string) []voteCase {
	need := func(k int) string {
		if k == n {
			return "All " + strconv.Itoa(n)
		}
		return strconv.Itoa(k) + " or more"
	}
	yes, no, rest := n, 1, "Nobody against, a vote is missing"
	if rule == ruleMajority {
		yes, no, rest = n/2+1, n/2+1, "Anything else"
	}
	return []voteCase{
		{need(yes) + " for", "on to " + on},
		{need(no) + " against", fmt.Sprintf("back to %s with the reasons. After %d returns you decide", lead, reviseCap)},
		{rest, "you decide"},
	}
}

func sessionsText(n, was int, each string) string {
	text := countNoun(n, "session") + " for each " + each
	if n != was {
		text += ", now " + strconv.Itoa(was)
	}
	return text
}

type seatCost struct{ Name, Runtime string }

func limitText(costs []seatCost) string {
	names := map[string][]string{}
	var order []string
	for _, c := range costs {
		if _, seen := names[c.Runtime]; !seen {
			order = append(order, c.Runtime)
		}
		names[c.Runtime] = append(names[c.Runtime], c.Name)
	}
	if len(order) == 0 {
		return ""
	}
	most := slices.MaxFunc(order, func(x, y string) int { return cmp.Compare(len(names[x]), len(names[y])) })
	if len(order) == 1 {
		return "All use your " + most + " limit."
	}
	var out []string
	for _, r := range order {
		if r != most {
			out = append(out, texts.And(names[r])+oneOrMany(len(names[r]), " uses", " use")+" your "+r+" limit")
		}
	}
	last := "the others your " + most + " limit"
	if len(names[most]) == 1 {
		last = names[most][0] + " your " + most + " limit"
	}
	return strings.Join(append(out, last), ", ") + "."
}

func voteSessions(fresh, kept []string) string {
	if len(fresh) == 0 {
		return textSameSeats
	}
	out := countNoun(len(fresh), "new session") + " for each vote: " + texts.And(fresh) + "."
	if len(kept) > 0 {
		out += " " + texts.And(kept) + oneOrMany(len(kept), " votes in the session it has.", " vote in the sessions they have.")
	}
	return out
}

func rolesOf(b Board, ids []string) string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		r, _ := roleOf(b, id)
		names = append(names, cmp.Or(r.Title, id))
	}
	return cmp.Or(strings.Join(names, ", "), "Nobody")
}

func committeeWords(b Board, s Step) string {
	m, n := s.Gate.Committee, len(votersOf(s))
	who := "The experts vote"
	if len(m.Roles) > 0 {
		who = rolesOf(b, m.Roles) + " vote"
	}
	if m.Rule == ruleMajority {
		return who + ", more than half must be for"
	}
	return who + ", all " + strconv.Itoa(n) + " must be for"
}

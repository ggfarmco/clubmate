package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	mostSeats  = 6
	leastSeats = 2

	ruleAll      = "all"
	ruleMajority = "majority"

	councilOpinions = "opinions"
	councilVotes    = "votes"

	seatWaiting = "waiting"
	seatWorking = "working"
	seatIn      = "in"
	seatMissing = "missing"
	seatSkipped = "skipped"

	wordAgree   = "agree"
	wordRemarks = "remarks"
	wordAgainst = "against"

	changeHead = "Change: "
	maxSkipWhy = 300
)

var errSkipAnalyst = errors.New("only the Analyst's step leaves experts out with skipExperts")

var (
	councilWords = []string{wordAgree, wordRemarks, wordAgainst}
	councilRules = []string{ruleAll, ruleMajority}
)

type council struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Step     string     `json:"step"`
	Request  string     `json:"request,omitempty"`
	Rule     string     `json:"rule,omitempty"`
	Seats    []seat     `json:"seats"`
	Opened   time.Time  `json:"opened"`
	Deadline *time.Time `json:"deadline,omitempty"`
	Closed   bool       `json:"closed,omitempty"`
	Over     bool       `json:"over,omitempty"`
	Posted   bool       `json:"posted,omitempty"`
	Outcome  string     `json:"outcome,omitempty"`
}

type seat struct {
	Role  string `json:"role"`
	Title string `json:"title"`
	claim
	State     string     `json:"state"`
	Word      string     `json:"word,omitempty"`
	Why       string     `json:"why,omitempty"`
	Fault     string     `json:"fault,omitempty"`
	ByUser    bool       `json:"byUser,omitempty"`
	Fresh     bool       `json:"fresh,omitempty"`
	Nudges    int        `json:"nudges,omitempty"`
	Idles     int        `json:"idles,omitempty"`
	Limited   bool       `json:"limited,omitempty"`
	LimitBack *time.Time `json:"limitBack,omitempty"`

	Limit *agentsapi.Limit `json:"limit,omitempty"`

	WaitsFor []busyAgent `json:"waitsFor,omitempty"`
}

type opinion struct {
	Reason string    `json:"reason"`
	Change string    `json:"change,omitempty"`
	At     time.Time `json:"at"`
}

func (k *council) clone() *council {
	if k == nil {
		return nil
	}
	out := *k
	out.Seats = slices.Clone(k.Seats)
	for i := range out.Seats {
		out.Seats[i].LimitBack = cloneOf(k.Seats[i].LimitBack)
		out.Seats[i].Limit = cloneOf(k.Seats[i].Limit)
		out.Seats[i].WaitsFor = cloneBusy(k.Seats[i].WaitsFor)
	}
	out.Deadline = cloneOf(k.Deadline)
	return &out
}

func cloneOf[T any](v *T) *T {
	if v == nil {
		return nil
	}
	out := *v
	return &out
}

func (k *council) stop() {
	if k != nil && !k.Closed {
		k.Over = true
	}
}

func (k *council) leave() {
	if k != nil {
		k.Over = true
	}
}

func (k *council) seat(role string) *seat {
	if k == nil {
		return nil
	}
	if i := slices.IndexFunc(k.Seats, func(s seat) bool { return s.Role == role }); i >= 0 {
		return &k.Seats[i]
	}
	return nil
}

func (k *council) seatOf(run string) *seat {
	if k == nil || run == "" {
		return nil
	}
	if i := slices.IndexFunc(k.Seats, func(s seat) bool { return s.Run == run }); i >= 0 {
		return &k.Seats[i]
	}
	return nil
}

func (k *council) count(state string) int {
	n := 0
	for _, s := range k.Seats {
		if s.State == state {
			n++
		}
	}
	return n
}

func (c Card) live(k *council) bool {
	if k == nil || k.Closed || k.Over || k.Step != c.Step {
		return false
	}
	if k.Kind == councilVotes {
		return c.State == stateWorking
	}
	return c.State == stateCouncil
}

func (c Card) councils() []*council {
	return slices.DeleteFunc([]*council{c.ballot, c.council}, func(k *council) bool { return k == nil })
}

func (c Card) atWork() *council {
	for _, k := range c.councils() {
		if c.live(k) {
			return k
		}
	}
	return nil
}

func (c Card) liveSeat(run string) (*council, *seat) {
	if k := c.atWork(); k != nil {
		return k, k.seatOf(run)
	}
	return nil, nil
}

func (c Card) expertOf(run string) string {
	for _, k := range c.councils() {
		if s := k.seatOf(run); s != nil {
			return s.name()
		}
	}
	return ""
}

func (c Card) councilOf(id string) *council {
	for _, k := range c.councils() {
		if k.ID == id {
			return k
		}
	}
	return nil
}

func opinionPrefix(ws, card, council string) string {
	return "opinion/" + ws + "/" + card + "/" + council + "/"
}

func opinionKey(ws, card, council, role string) string {
	return opinionPrefix(ws, card, council) + role
}

func (s *store) loadOpinions(ctx context.Context, ws string, st *workspaceState) error {
	keys, err := s.h.StorageList(ctx, "opinion/"+ws+"/")
	if err != nil {
		return err
	}
	for _, key := range keys {
		var o opinion
		if ok, err := s.h.StorageGet(ctx, key, &o); err != nil || !ok {
			return fmt.Errorf("read %s: %w", key, err)
		}
		st.opinions[key] = o
	}
	return nil
}

func (s *store) opinion(ws, card, council, role string) (opinion, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return opinion{}, false
	}
	o, ok := st.opinions[opinionKey(ws, card, council, role)]
	return o, ok
}

func (s *store) setOpinionLocked(ctx context.Context, ws, card, council, role string, o opinion) error {
	key := opinionKey(ws, card, council, role)
	if err := s.h.StorageSet(ctx, key, o); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].opinions[key] = o
	return nil
}

func (s *store) dropOpinions(ctx context.Context, ws, card, council string) error {
	prefix := opinionPrefix(ws, card, council)
	if err := s.h.StorageDeletePrefix(ctx, prefix); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.state[ws].opinions, func(key string, _ opinion) bool { return strings.HasPrefix(key, prefix) })
	return nil
}

func (s *store) stepRuns(ws, card string) []pastRun {
	return slices.DeleteFunc(s.pastRuns(ws, card), func(p pastRun) bool { return p.Seat != "" })
}

func (o opinion) text() string {
	if o.Change == "" {
		return o.Reason
	}
	return o.Reason + "\n\n" + changeHead + o.Change
}

func checkExperts(b Board, s Step) error {
	if len(s.Experts) == 0 {
		return nil
	}
	switch expertsBar(s) {
	case barFinal:
		return fmt.Errorf("invalid_params: step %s: the final gate has no experts", s.ID)
	case barCode:
		return fmt.Errorf("invalid_params: step %s: experts only read, so a step that writes code has none: give them to a step without code, or to one of kind review", s.ID)
	}
	return checkSeatRoles(b, s, "experts", s.Experts)
}

func checkCommittee(b Board, s Step) error {
	m := s.Gate.Committee
	switch {
	case m == nil:
		return nil
	case s.Gate.Final:
		return fmt.Errorf("invalid_params: step %s: a committee does not decide the final gate", s.ID)
	case s.Gate.Decider != userLocal:
		return fmt.Errorf("invalid_params: step %s: a gate with a committee has the decider %s: the user decides when the vote does not", s.ID, userLocal)
	case !slices.Contains(councilRules, m.Rule):
		return fmt.Errorf("invalid_params: step %s: gateRule must be one of %s", s.ID, strings.Join(councilRules, ", "))
	case len(m.Roles) == 0 && len(s.Experts) == 0:
		return fmt.Errorf("invalid_params: step %s: the committee has nobody: give gateCommittee, or experts who vote", s.ID)
	case len(m.Roles) == 0:
		return nil
	}
	return checkSeatRoles(b, s, "gateCommittee", m.Roles)
}

func checkSeatRoles(b Board, s Step, field string, roles []string) error {
	if len(roles) < leastSeats || len(roles) > mostSeats {
		return fmt.Errorf("invalid_params: step %s: %s must be %d to %d roles", s.ID, field, leastSeats, mostSeats)
	}
	seen := map[string]bool{}
	for _, name := range roles {
		r, ok := roleOf(b, name)
		switch {
		case !ok:
			return fmt.Errorf("invalid_params: step %s: %s: the board has no role %q", s.ID, field, name)
		case seen[name]:
			return fmt.Errorf("invalid_params: step %s: %s names the role %s twice", s.ID, field, name)
		case name == s.Role:
			return fmt.Errorf("invalid_params: step %s: %s names the step's own role %s", s.ID, field, name)
		case isUserAddress(r.Filler):
			return fmt.Errorf("invalid_params: step %s: %s names the role %s, which the user fills: the user decides at a gate", s.ID, field, name)
		}
		seen[name] = true
	}
	return nil
}

func votersOf(s Step) []string {
	if s.Gate == nil || s.Gate.Committee == nil {
		return nil
	}
	if len(s.Gate.Committee.Roles) > 0 {
		return s.Gate.Committee.Roles
	}
	return s.Experts
}

func councilTrial(b Board, workers func(Role) []Address, name func(Address) string) []TrialItem {
	var items []TrialItem
	for _, s := range b.Steps {
		seats := slices.Clone(s.Experts)
		if s.Gate != nil && s.Gate.Committee != nil {
			for _, id := range s.Gate.Committee.Roles {
				if !slices.Contains(seats, id) {
					seats = append(seats, id)
				}
			}
		}
		for _, f := range seatFaults(b, seats, workers) {
			problem := fmt.Sprintf("no one fills the role %s, so its opinion is always missing", f.Role.Title)
			if !f.nobody() {
				problem = fmt.Sprintf("%s has both roles %s and %s: they work one after the other, and their opinions are not independent", name(f.Agent), f.Other.Title, f.Role.Title)
			}
			items = append(items, TrialItem{Step: s.ID, Problem: problem})
		}
	}
	return items
}

func byAnalyst(s Step) bool { return s.Role == roleAnalyst || s.ID == roleAnalyst }

func laterExperts(b Board, at Step) []string {
	if !byAnalyst(at) {
		return nil
	}
	named := func(ids []string) string {
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			r, _ := roleOf(b, id)
			out = append(out, fmt.Sprintf("%s (%s)", cmp.Or(r.Title, id), id))
		}
		return strings.Join(out, ", ")
	}
	var out []string
	for _, s := range b.Steps {
		voters := votersOf(s)
		if byAnalyst(s) || len(s.Experts) == 0 && len(voters) == 0 {
			continue
		}
		var parts []string
		if len(s.Experts) > 0 {
			parts = append(parts, "before it "+named(s.Experts))
		}
		if len(voters) > 0 && !slices.Equal(voters, s.Experts) {
			parts = append(parts, "at its gate vote "+named(voters))
		} else if len(voters) > 0 {
			parts = append(parts, "they also vote at its gate")
		}
		out = append(out, cmp.Or(s.Title, s.ID)+": "+strings.Join(parts, "; "))
	}
	return out
}

func skipOf(c Card, s Step, role string) (ExpertSkip, bool) {
	i := slices.IndexFunc(c.SkipExperts, func(e ExpertSkip) bool { return e.Role == role })
	if i < 0 || byAnalyst(s) {
		return ExpertSkip{}, false
	}
	return c.SkipExperts[i], true
}

func checkSkips(b Board, c Card, skips *[]ExpertSkip) ([]ExpertSkip, error) {
	if skips == nil {
		return nil, nil
	}
	if s, ok := stepOf(b, c.Step); !ok || !byAnalyst(s) {
		return nil, errSkipAnalyst
	}
	seats := map[string]bool{}
	for _, s := range b.Steps {
		if byAnalyst(s) {
			continue
		}
		for _, role := range slices.Concat(s.Experts, votersOf(s)) {
			seats[role] = true
		}
	}
	out := make([]ExpertSkip, 0, len(*skips))
	for _, e := range *skips {
		e.Why = strings.TrimSpace(e.Why)
		switch {
		case !seats[e.Role]:
			return nil, fmt.Errorf("invalid_params: skipExperts: no step other than yours has the expert %q", e.Role)
		case e.Why == "" || len([]rune(e.Why)) > maxSkipWhy:
			return nil, fmt.Errorf("invalid_params: skipExperts: %s: why must have 1 to %d characters", e.Role, maxSkipWhy)
		case slices.ContainsFunc(out, func(x ExpertSkip) bool { return x.Role == e.Role }):
			return nil, fmt.Errorf("invalid_params: skipExperts names %s twice", e.Role)
		}
		out = append(out, e)
	}
	return out, nil
}

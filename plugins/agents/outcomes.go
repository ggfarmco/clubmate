package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/provenance"
	"clubmate/plugins/agents/internal/repairs"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/landgate"
)

const (
	outcomesDirName = "outcomes"
	outcomesKeep    = 90 * 24 * time.Hour
	outcomeVerdict  = "verdict"
	outcomeLanding  = "landing"
	outcomeSession  = "session"
	outcomesMonth   = "2006-01"
)

var (
	expLine                 = regexp.MustCompile(`^[ \t]*\[exp((?:[ \t]+[a-z]+=[^\s\]]*)+)[ \t]*\][ \t]*$`)
	errOutcomeTime          = errors.New("since is an RFC 3339 time or a YYYY-MM-DD date")
	errOutcomesWorkspaceArg = errors.New("agents.outcomes takes onlyWorkspace, not workspace")
)

type expTag struct {
	Kind   string `json:"kind,omitempty"`
	KindBy string `json:"kindBy,omitempty"`
	Size   string `json:"size,omitempty"`
	Arm    string `json:"arm,omitempty"`
	ArmBy  string `json:"armBy,omitempty"`
}

type outcomeEntry struct {
	Type      string          `json:"type"`
	At        time.Time       `json:"at"`
	Workspace string          `json:"workspace,omitempty"`
	Verdict   *gateVerdict    `json:"verdict,omitempty"`
	Landing   *landingOutcome `json:"landing,omitempty"`
	Session   *sessionOutcome `json:"session,omitempty"`
}

type landingOutcome struct {
	Lander    string             `json:"lander"`
	Builder   string             `json:"builder,omitempty"`
	Fixers    []string           `json:"fixers,omitempty"`
	Into      string             `json:"into"`
	Source    string             `json:"source,omitempty"`
	Worktree  string             `json:"worktree,omitempty"`
	Repo      string             `json:"repo,omitempty"`
	Squash    string             `json:"squash"`
	Costs     map[string]float64 `json:"costs,omitempty"`
	QueueWait float64            `json:"queueWait,omitempty"`

	GateSeconds float64 `json:"gateSeconds,omitempty"`
}

type sessionOutcome struct {
	Session     string         `json:"session"`
	Workspace   string         `json:"workspace"`
	Title       string         `json:"title"`
	Parent      string         `json:"parent,omitempty"`
	Root        string         `json:"root,omitempty"`
	HandoffFrom string         `json:"handoffFrom,omitempty"`
	Worktree    string         `json:"worktree,omitempty"`
	Kind        string         `json:"kind,omitempty"`
	KindBy      string         `json:"kindBy,omitempty"`
	Size        string         `json:"size,omitempty"`
	Arm         string         `json:"arm,omitempty"`
	ArmBy       string         `json:"armBy,omitempty"`
	Model       string         `json:"model,omitempty"`
	Effort      string         `json:"effort,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	LastTurnEnd time.Time      `json:"lastTurnEnd,omitzero"`
	Turns       int            `json:"turns"`
	ToolCalls   int            `json:"toolCalls"`
	Cost        float64        `json:"cost"`
	SlotSeconds float64        `json:"slotSeconds,omitempty"`
	GateFor     *gateFor       `json:"gateFor,omitempty"`
	Prompts     *promptVersion `json:"prompts,omitempty"`
	PromptArms  promptArms     `json:"promptArms,omitempty"`
	Night       bool           `json:"night,omitempty"`
	Closed      bool           `json:"closed,omitempty"`
}

type landingVerdict struct {
	Round    int       `json:"round,omitempty"`
	Outcome  string    `json:"outcome"`
	By       string    `json:"by"`
	Reviewer string    `json:"reviewer,omitempty"`
	At       time.Time `json:"at"`
}

type landingRow struct {
	landingOutcome
	At        time.Time        `json:"at"`
	Gate      string           `json:"gate,omitempty"`
	Rounds    int              `json:"rounds"`
	Changes   int              `json:"changes"`
	Verdicts  []landingVerdict `json:"verdicts"`
	Reviewers []string         `json:"reviewers"`
	Deferred  int              `json:"deferred"`
	Repairs   []string         `json:"repairs"`

	RepairWeight float64 `json:"repairWeight"`
}

type outcomeRow struct {
	sessionOutcome
	WallSeconds   int64       `json:"wallSeconds"`
	Landing       *landingRow `json:"landing,omitempty"`
	ReviewersCost float64     `json:"reviewersCost"`
	FixersCost    float64     `json:"fixersCost"`
	CostToLanding float64     `json:"costToLanding,omitempty"`
}

type outcomesArgs struct {
	Since         string  `json:"since"`
	OnlyWorkspace string  `json:"onlyWorkspace"`
	OldWorkspace  *string `json:"workspace"`
}

type outcomesResult struct {
	Outcomes       []outcomeRow    `json:"outcomes"`
	Trees          []treeRow       `json:"trees"`
	Arms           []armSummary    `json:"arms"`
	PromptArms     []promptSum     `json:"promptArms"`
	PromptTrees    []promptTreeSum `json:"promptTrees"`
	RepairsPending bool            `json:"repairsPending,omitempty"`
}

type armSummary struct {
	Kind                string  `json:"kind"`
	Size                string  `json:"size"`
	Arm                 string  `json:"arm"`
	N                   int     `json:"n"`
	Landed              int     `json:"landed"`
	MedianCostToLanding float64 `json:"medianCostToLanding"`
	MeanCostToLanding   float64 `json:"meanCostToLanding"`
	ChangesShare        float64 `json:"changesShare"`
	MedianWallSeconds   int64   `json:"medianWallSeconds"`
	Matured             int     `json:"matured"`
	RepairedShare       float64 `json:"repairedShare"`
	MeanRepairWeight    float64 `json:"meanRepairWeight"`
	MeanDeferred        float64 `json:"meanDeferred"`
}

type outcomeJournal struct {
	sessions map[string]sessionOutcome
	landings []outcomeEntry
	verdicts []gateVerdict
	costs    map[string]float64
}

func parseExp(prompt string) *expTag {
	first, _, _ := strings.Cut(prompt, "\n")
	m := expLine.FindStringSubmatch(strings.TrimSuffix(first, "\r"))
	if m == nil {
		return nil
	}
	var tag expTag
	for kv := range strings.FieldsSeq(m[1]) {
		key, value, _ := strings.Cut(kv, "=")
		switch key {
		case "kind":
			tag.Kind = value
		case "size":
			tag.Size = value
		case "arm":
			tag.Arm = value
		}
	}
	return &tag
}

func (a *app) outcomesDir() string {
	return filepath.Join(a.stateDir, outcomesDirName)
}

func (a *app) appendOutcome(e outcomeEntry) error {
	if a.stateDir == "" {
		return nil
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	a.outcomesMu.Lock()
	defer a.outcomesMu.Unlock()
	return a.appendLocked(e, line)
}

func (a *app) secureOutcomes() {
	dir := a.outcomesDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logError("secure outcomes", err)
		}
		return
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	for _, name := range names {
		logError("secure outcomes", os.Chmod(name, 0o600))
	}
}

func (a *app) appendLocked(e outcomeEntry, line []byte) error {
	dir := a.outcomesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, e.At.UTC().Format(outcomesMonth)+".jsonl")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		pruneOutcomes(dir, e.At)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

func pruneOutcomes(dir string, now time.Time) {
	names, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	for _, name := range names {
		month, err := time.Parse(outcomesMonth, strings.TrimSuffix(filepath.Base(name), ".jsonl"))
		if err == nil && now.Sub(month.AddDate(0, 1, 0)) > outcomesKeep {
			logError("prune outcomes", os.Remove(name))
		}
	}
}

func (a *app) readOutcomes() []outcomeEntry {
	a.outcomesMu.Lock()
	defer a.outcomesMu.Unlock()
	names, _ := filepath.Glob(filepath.Join(a.outcomesDir(), "*.jsonl"))
	slices.Sort(names)
	var out []outcomeEntry
	for _, name := range names {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		r := bufio.NewReader(f)
		for {
			line, err := r.ReadBytes('\n')
			var e outcomeEntry
			if len(line) > 0 && json.Unmarshal(line, &e) == nil {
				out = append(out, e)
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					logError("read outcomes", err)
				}
				break
			}
		}
		f.Close()
	}
	slices.SortStableFunc(out, func(x, y outcomeEntry) int { return x.At.Compare(y.At) })
	return out
}

func (a *app) journal() outcomeJournal {
	j := outcomeJournal{sessions: map[string]sessionOutcome{}, costs: map[string]float64{}}
	for _, e := range a.readOutcomes() {
		switch {
		case e.Type == outcomeSession && e.Session != nil:
			j.sessions[e.Session.Session] = *e.Session
		case e.Type == outcomeVerdict && e.Verdict != nil:
			j.verdicts = append(j.verdicts, *e.Verdict)
		case e.Type == outcomeLanding && e.Landing != nil:
			j.landings = append(j.landings, e)
			for id, c := range e.Landing.Costs {
				j.costs[id] = c
			}
		}
	}
	return j
}

func (a *app) journalVerdict(v gateVerdict) {
	logError("journal verdict", a.appendOutcome(outcomeEntry{Type: outcomeVerdict, At: v.At, Workspace: v.Workspace, Verdict: &v}))
}

func (a *app) journalSession(s *session) {
	a.journalFacts(s.outcome())
}

func (a *app) journalFacts(o sessionOutcome) {
	key, err := json.Marshal(o)
	if err != nil {
		return
	}
	sum := sha256.Sum256(key)
	if a.stateDir == "" {
		return
	}
	entry := outcomeEntry{Type: outcomeSession, At: time.Now().UTC(), Workspace: o.Workspace, Session: &o}
	line, err := json.Marshal(entry)
	if err != nil {
		return
	}
	a.outcomesMu.Lock()
	defer a.outcomesMu.Unlock()
	if a.journaled[o.Session] == sum {
		return
	}
	if err := a.appendLocked(entry, line); err != nil {
		logError("journal session", err)
		return
	}
	if a.journaled == nil {
		a.journaled = map[string][sha256.Size]byte{}
	}
	a.journaled[o.Session] = sum
}

func (a *app) forgetJournaled(id string) {
	a.outcomesMu.Lock()
	delete(a.journaled, id)
	a.outcomesMu.Unlock()
}

func (a *app) journalLanding(workspaceID string, args landGateArgs) {
	l := landingOutcome{Lander: args.Session, Into: args.Into, Source: args.Source, Worktree: args.Worktree, Squash: args.Commit, Costs: map[string]float64{}}
	at := time.Now().UTC()
	queued, head := a.queues.timesOf(args)
	if !head.IsZero() {
		l.QueueWait, l.GateSeconds = head.Sub(queued).Seconds(), at.Sub(head).Seconds()
	}
	if args.Target != "" {
		l.Repo = gitrepo.Canonical(args.Target)
	}
	builder, fixers := a.builderOf(args)
	if builder != nil {
		l.Builder = builder.snapshot().ID
		l.Costs[l.Builder] = builder.outcome().Cost
	}
	for _, s := range fixers {
		id := s.snapshot().ID
		l.Fixers = append(l.Fixers, id)
		l.Costs[id] = s.outcome().Cost
	}
	for _, s := range a.allSessions() {
		if rec := s.snapshot(); sameLanding(rec.GateFor, l) {
			l.Costs[rec.ID] = s.outcome().Cost
		}
	}
	logError("journal landing", a.appendOutcome(outcomeEntry{Type: outcomeLanding, At: at, Workspace: workspaceID, Landing: &l}))
}

func sameLanding(gf *gateFor, l landingOutcome) bool {
	return gf != nil && gf.Lander == l.Lander && gf.Into == l.Into && gf.Source == l.Source
}

func (a *app) builderOf(args landGateArgs) (*session, []*session) {
	if args.Worktree == "" {
		return nil, nil
	}
	dir := gitrepo.Canonical(args.Worktree)
	if lander := a.session(args.Session); lander != nil && (args.Target != "" && gitrepo.Canonical(args.Target) == dir || gitrepo.Canonical(lander.snapshot().Worktree) == dir) {
		return lander, nil
	}
	var on []*session
	resolved := map[string]string{}
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		if rec.isAside() || rec.GateFor != nil || rec.Worktree == "" {
			continue
		}
		real, ok := resolved[rec.Worktree]
		if !ok {
			real = gitrepo.Canonical(rec.Worktree)
			resolved[rec.Worktree] = real
		}
		if real == dir {
			on = append(on, s)
		}
	}
	if len(on) == 0 {
		return nil, nil
	}
	slices.SortFunc(on, func(x, y *session) int { return x.snapshot().CreatedAt.Compare(y.snapshot().CreatedAt) })
	ids := map[string]bool{}
	for _, s := range on {
		ids[s.snapshot().ID] = true
	}
	builder := on[len(on)-1]
	for _, s := range slices.Backward(on) {
		if !ids[s.snapshot().ParentSession] {
			builder = s
			break
		}
	}
	since := builder.snapshot().CreatedAt
	seen := map[*session]bool{builder: true}
	var fixers []*session
	for _, s := range slices.Concat(on, a.subtree(builder)) {
		rec := s.snapshot()
		if seen[s] || rec.ID == args.Session || rec.isAside() || rec.GateFor != nil || rec.closed() && rec.UpdatedAt.Before(since) {
			continue
		}
		seen[s] = true
		fixers = append(fixers, s)
	}
	return builder, fixers
}

func (s *session) outcome() sessionOutcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	var o sessionOutcome
	s.readColdLocked(func() { o = s.outcomeLocked() })
	return o
}

func (s *session) outcomeLocked() sessionOutcome {
	rec := s.rec
	o := sessionOutcome{
		Session:     rec.ID,
		Workspace:   rec.Workspace,
		Title:       rec.Title,
		Parent:      rec.ParentSession,
		Root:        cmp.Or(rec.Root, rec.ID),
		HandoffFrom: rec.HandoffFrom,
		Worktree:    rec.Worktree,
		Model:       cmp.Or(configCurrent(s.configs, acp.CategoryModel), rec.StartModel),
		Effort:      cmp.Or(configCurrent(s.configs, acp.CategoryThoughtLevel), rec.StartEffort),
		CreatedAt:   rec.CreatedAt,
		LastTurnEnd: s.lastEnd,
		Turns:       s.turn,
		ToolCalls:   countTools(s.entries),
		Cost:        s.cost.total,
		SlotSeconds: rec.SlotSeconds,
		GateFor:     rec.GateFor,
		Prompts:     rec.Prompts,
		PromptArms:  rec.PromptArms,
		Night:       rec.unlisted(),
		Closed:      rec.closed(),
	}
	if rec.Exp != nil {
		o.Kind, o.KindBy, o.Size, o.Arm, o.ArmBy = rec.Exp.Kind, rec.Exp.KindBy, rec.Exp.Size, rec.Exp.Arm, rec.Exp.ArmBy
	}
	return o
}

func countTools(entries []*entry) int {
	n := 0
	for _, e := range entries {
		if e.Kind == entryTool {
			n++
		}
	}
	return n
}

func configCurrent(configs []acp.SessionConfigOption, category string) string {
	i := slices.IndexFunc(configs, func(o acp.SessionConfigOption) bool { return o.Category == category })
	if i < 0 {
		return ""
	}
	var v string
	if json.Unmarshal(configs[i].CurrentValue, &v) != nil {
		return ""
	}
	return v
}

type costMeter struct {
	total float64
	last  float64
}

func (m *costMeter) add(amount float64) float64 {
	delta := amount
	if amount >= m.last {
		delta = amount - m.last
	}
	m.total += delta
	m.last = amount
	return delta
}

func parseSince(since string) (time.Time, error) {
	if since == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, since); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.DateOnly, since); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%w: %q", errOutcomeTime, since)
}

func (a *app) outcomesCommand(ctx context.Context, cmd pluginsdk.CommandRun, args outcomesArgs) (any, error) {
	if args.OldWorkspace != nil {
		return nil, errOutcomesWorkspaceArg
	}
	since, err := parseSince(args.Since)
	if err != nil {
		return nil, err
	}
	agent := a.bySession(cmd)
	if agent {
		args.OnlyWorkspace = cmd.WorkspaceID
	}
	j := a.journal()
	pending := a.refreshRepairs(j.landings)
	landedAt := map[string]time.Time{}
	for _, e := range j.landings {
		landedAt[e.Landing.Squash] = e.At
	}
	hits := map[string]repairs.Hit{}
	if a.repairs != nil {
		hits = a.repairs.Of(landedAt)
	}
	live := map[string]*session{}
	recs := map[string]record{}
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		if rec.isAside() || agent && rec.unlisted() && rec.ID != cmd.Caller {
			continue
		}
		live[rec.ID], recs[rec.ID] = s, rec
	}
	if agent {
		maps.DeleteFunc(j.sessions, func(id string, o sessionOutcome) bool { return o.Night && id != cmd.Caller })
	}
	facts := map[string]sessionOutcome{}
	factsOf := func(id string) (sessionOutcome, bool) {
		if o, ok := facts[id]; ok {
			return o, true
		}
		o, ok := j.sessions[id]
		if s := live[id]; s != nil && !(ok && recs[id].closed()) {
			o, ok = s.outcome(), true
			if recs[id].closed() {
				a.journalFacts(o)
			}
		}
		if ok {
			facts[id] = o
		}
		return o, ok
	}
	costOf := func(id string) float64 {
		if o, ok := factsOf(id); ok && (o.Cost > 0 || j.costs[id] == 0) {
			return o.Cost
		}
		return j.costs[id]
	}
	match := func(workspace string, created time.Time) bool {
		return (args.OnlyWorkspace == "" || workspace == args.OnlyWorkspace) && !created.Before(since)
	}
	builders := map[string]outcomeEntry{}
	for _, e := range j.landings {
		if e.Landing.Builder != "" {
			builders[e.Landing.Builder] = e
		}
	}
	ids := map[string]bool{}
	for id, rec := range recs {
		if rec.ParentSession != "" && rec.GateFor == nil && match(rec.Workspace, rec.CreatedAt) {
			ids[id] = true
		}
	}
	for id, o := range j.sessions {
		if o.Parent != "" && o.GateFor == nil && match(o.Workspace, o.CreatedAt) {
			ids[id] = true
		}
	}
	for id := range builders {
		if o, ok := factsOf(id); ok && match(o.Workspace, o.CreatedAt) {
			ids[id] = true
		}
	}
	gates := map[string]*gateFor{}
	created := map[string]time.Time{}
	for id, o := range j.sessions {
		gates[id], created[id] = o.GateFor, o.CreatedAt
	}
	for id, rec := range recs {
		gates[id], created[id] = rec.GateFor, rec.CreatedAt
	}
	rows := []outcomeRow{}
	for id := range ids {
		o, ok := factsOf(id)
		if !ok {
			continue
		}
		row := outcomeRow{sessionOutcome: o}
		if !o.LastTurnEnd.IsZero() {
			row.WallSeconds = int64(o.LastTurnEnd.Sub(o.CreatedAt).Seconds())
		}
		if e, ok := builders[id]; ok {
			l := j.landingRow(e, gates, created)
			l.Repairs = append([]string{}, hits[l.Squash].Fixes...)
			l.RepairWeight = hits[l.Squash].Weight
			row.Landing = &l
			for _, r := range l.Reviewers {
				row.ReviewersCost += costOf(r)
			}
			chain := map[string]bool{}
			for prev := o.HandoffFrom; prev != "" && !chain[prev] && len(chain) < treeDepth; {
				chain[prev] = true
				p, _ := factsOf(prev)
				prev = p.HandoffFrom
			}
			for _, f := range l.Fixers {
				if !chain[f] {
					row.FixersCost += costOf(f)
				}
			}
			row.CostToLanding = costOf(id) + row.ReviewersCost + row.FixersCost
			for prev := range chain {
				row.CostToLanding += costOf(prev)
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(x, y outcomeRow) int {
		return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.Session, y.Session))
	})
	trees := buildTrees(ctx, treeInput{journal: j, recs: recs, gates: gates, created: created, match: match, factsOf: factsOf, costOf: costOf, landingRow: func(e outcomeEntry) landingRow { return j.landingRow(e, gates, created) }})
	chains := handoffChains(rows)
	return outcomesResult{Outcomes: rows, Trees: trees, Arms: summarizeArms(chains, time.Now()), PromptArms: summarizePromptArms(chains, time.Now()), PromptTrees: summarizePromptTrees(trees), RepairsPending: pending}, nil
}

func handoffChains(rows []outcomeRow) []outcomeRow {
	at := map[string]int{}
	for i, r := range rows {
		at[r.Session] = i
	}
	slot := map[int]int{}
	out := []outcomeRow{}
	for i, r := range rows {
		head := i
		for range treeDepth {
			j, ok := at[rows[head].HandoffFrom]
			if !ok || j == i {
				break
			}
			head = j
		}
		k, ok := slot[head]
		if !ok {
			slot[head], k = len(out), len(out)
			out = append(out, rows[head])
		}
		if head == i {
			continue
		}
		c := &out[k]
		c.Cost += r.Cost
		if r.LastTurnEnd.After(c.LastTurnEnd) {
			c.LastTurnEnd, c.WallSeconds = r.LastTurnEnd, int64(r.LastTurnEnd.Sub(c.CreatedAt).Seconds())
		}
		if r.Landing != nil {
			c.Landing, c.ReviewersCost, c.FixersCost, c.CostToLanding = r.Landing, r.ReviewersCost, r.FixersCost, r.CostToLanding
		}
	}
	return out
}

func summarizeArms(rows []outcomeRow, now time.Time) []armSummary {
	type cell struct {
		armSummary
		costs    []float64
		walls    []int64
		verdicts int
		changes  int
		matured  int
		repaired int
		weight   float64
		deferred int
	}
	cells := map[[3]string]*cell{}
	for _, r := range rows {
		if r.ArmBy != armByAuto {
			continue
		}
		kind := r.Kind
		if r.KindBy == kindByRouter {
			kind = ""
		}
		key := [3]string{cmp.Or(kind, stratumBlank), cmp.Or(r.Size, stratumBlank), r.Arm}
		c := cells[key]
		if c == nil {
			c = &cell{armSummary: armSummary{Kind: key[0], Size: key[1], Arm: key[2]}}
			cells[key] = c
		}
		c.N++
		if !r.LastTurnEnd.IsZero() {
			c.walls = append(c.walls, r.WallSeconds)
		}
		if r.Landing != nil {
			c.Landed++
			c.costs = append(c.costs, r.CostToLanding)
			c.verdicts += len(r.Landing.Verdicts)
			c.changes += r.Landing.Changes
			c.deferred += r.Landing.Deferred
			if now.Sub(r.Landing.At) >= repairs.Window {
				c.matured++
				c.weight += r.Landing.RepairWeight
				if len(r.Landing.Repairs) > 0 {
					c.repaired++
				}
			}
		}
	}
	out := []armSummary{}
	for _, c := range cells {
		s := c.armSummary
		if len(c.costs) > 0 {
			var sum float64
			for _, v := range c.costs {
				sum += v
			}
			s.MeanCostToLanding = sum / float64(len(c.costs))
			s.MedianCostToLanding = median(c.costs)
			s.MeanDeferred = float64(c.deferred) / float64(len(c.costs))
		}
		s.Matured = c.matured
		if c.matured > 0 {
			s.RepairedShare = float64(c.repaired) / float64(c.matured)
			s.MeanRepairWeight = c.weight / float64(c.matured)
		}
		if c.verdicts > 0 {
			s.ChangesShare = float64(c.changes) / float64(c.verdicts)
		}
		if len(c.walls) > 0 {
			s.MedianWallSeconds = median(c.walls)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(x, y armSummary) int {
		return cmp.Or(strings.Compare(x.Kind, y.Kind), strings.Compare(x.Size, y.Size), strings.Compare(x.Arm, y.Arm))
	})
	return out
}

func median[T int64 | float64](values []T) T {
	sorted := slices.Sorted(slices.Values(values))
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func (j outcomeJournal) landingRow(e outcomeEntry, gates map[string]*gateFor, created map[string]time.Time) landingRow {
	l := *e.Landing
	var prev time.Time
	for _, p := range j.landings {
		if p.At.Before(e.At) && p.Landing.Lander == l.Lander && p.Landing.Into == l.Into && p.Landing.Source == l.Source {
			prev = p.At
		}
	}
	within := func(t time.Time) bool { return t.After(prev) && !t.After(e.At) }
	row := landingRow{landingOutcome: l, At: e.At, Verdicts: []landingVerdict{}, Reviewers: []string{}}
	for _, v := range j.verdicts {
		if v.Lander != l.Lander || v.Into != l.Into || v.Source != l.Source || !within(v.At) {
			continue
		}
		row.Gate = cmp.Or(row.Gate, v.Gate)
		row.Verdicts = append(row.Verdicts, landingVerdict{Round: v.Round, Outcome: v.Outcome, By: v.By, Reviewer: v.Reviewer, At: v.At})
		if v.Outcome == gateChanges {
			row.Changes++
		}
		row.Deferred += len(v.Deferred)
		if v.By == landgate.ByReviewer || v.By == landgate.ByCheck || v.By == landgate.ByCarried {
			row.Rounds++
		}
		if v.Reviewer != "" && !slices.Contains(row.Reviewers, v.Reviewer) {
			row.Reviewers = append(row.Reviewers, v.Reviewer)
		}
	}
	for id, gf := range gates {
		if sameLanding(gf, l) && within(created[id]) && !slices.Contains(row.Reviewers, id) {
			row.Reviewers = append(row.Reviewers, id)
		}
	}
	slices.Sort(row.Reviewers)
	return row
}

func (a *app) buildersOf(commits []string) map[string]string {
	out := map[string]string{}
	if len(commits) == 0 {
		return out
	}
	for _, e := range a.readOutcomes() {
		if e.Type == outcomeLanding && e.Landing != nil && e.Landing.Builder != "" && slices.Contains(commits, e.Landing.Squash) {
			out[e.Landing.Squash] = e.Landing.Builder
		}
	}
	return out
}

func (a *app) withBuilders(ats []provenance.Attribution) []provenance.Attribution {
	var commits []string
	for _, at := range ats {
		commits = append(commits, at.Commit)
	}
	builders := a.buildersOf(commits)
	for i := range ats {
		ats[i].Builder = builders[ats[i].Commit]
	}
	return ats
}

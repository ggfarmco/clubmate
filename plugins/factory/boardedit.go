package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	impactKeeps           = "keeps"
	impactNextMoveChanges = "nextMoveChanges"
	impactStepRemoved     = "stepRemoved"

	askBoardChanged = "The board changed: where does this card go?"

	maxSteps          = 64
	maxMoves          = 256
	maxCap            = 100
	maxOutsideWakeCap = 20
)

var (
	errUserOnlyBoardOn = errors.New("only the user can switch a board on; an agent session of Clubmate asks them with factory_board_on")
	errUserOnlyOff     = errors.New("only the user can switch a board off")
	errBoardOff        = errors.New("this board is off already")
	errPluginBoard     = errors.New("only the user and agent sessions write a board")
	errNothingToWrite  = errors.New("invalid_params: give steps, moves, roles, columns, sources, automationOn, perDay, outsideWakeCap, risk, base, branchName or ends")
	errNoPending       = errors.New("this board is live and has no pending change")

	idPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,39}$`)
	sessionKinds = []string{"feature", "fix", "refactor", "docs", "test", "ui-check", "review", "spike"}
	columnKinds  = []string{columnNeedsYou, columnBacklog, columnProgress, columnBlocked, columnMerge, columnDone, columnArchive}
)

type Impact struct {
	Card   string `json:"card"`
	Number int    `json:"number"`
	Now    string `json:"now"`
	After  string `json:"after"`
	Kind   string `json:"kind"`
}

type TrialItem struct {
	Step    string `json:"step"`
	Problem string `json:"problem"`
}

type boardWriteArgs struct {
	Board          string       `json:"board"`
	Steps          *[]stepArg   `json:"steps"`
	Moves          *[]Move      `json:"moves"`
	Roles          *[]roleArg   `json:"roles"`
	Columns        *[]Column    `json:"columns"`
	Sources        *[]sourceArg `json:"sources"`
	AutomationOn   *bool        `json:"automationOn"`
	PerDay         *int         `json:"perDay"`
	OutsideWakeCap *int         `json:"outsideWakeCap"`
	Risk           *[]RiskRule  `json:"risk"`
	Base           *string      `json:"base"`
	BranchName     *string      `json:"branchName"`
	Ends           *string      `json:"ends"`
	Edit           *int         `json:"edit"`

	literal  bool
	fromFile bool
	by       poster
}

type stepArg struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Role        string   `json:"role"`
	Column      string   `json:"column"`
	Kind        string   `json:"kind"`
	Code        bool     `json:"code"`
	GateDecider Address  `json:"gateDecider"`
	GateWhen    []string `json:"gateWhen"`
	GateAfter   string   `json:"gateAfter"`
	GateTo      Address  `json:"gateTo"`
	GateFinal   bool     `json:"gateFinal"`
	SameAgentAs string   `json:"sameAgentAs"`
	Experts     []string `json:"experts"`

	GateCommittee []string `json:"gateCommittee"`
	GateRule      string   `json:"gateRule"`

	Instructions *string `json:"instructions"`
}

type roleArg struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Filler Address   `json:"filler"`
	Agents *[]string `json:"agents"`

	Instructions *string `json:"instructions"`
}

type sourceArg struct {
	Item  string `json:"item"`
	Kind  string `json:"kind"`
	Words string `json:"words"`
}

type boardEditArgs struct {
	Board string `json:"board"`
	Edit  *int   `json:"edit,omitempty"`
}

type boardOnReply struct {
	Board  Board    `json:"board"`
	Impact []Impact `json:"impact"`
}

type trialReply struct {
	OK      bool        `json:"ok"`
	Pending bool        `json:"pending"`
	Items   []TrialItem `json:"items"`
}

func boardWriteCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args boardWriteArgs) (any, error) {
	switch cmd.Via {
	case "", pluginsdk.ViaRemote, pluginsdk.ViaCore:
	default:
		return nil, errPluginBoard
	}
	if args.empty() {
		return nil, errNothingToWrite
	}
	steps, err := args.steps()
	if err != nil {
		return nil, err
	}
	if _, err := readEnds(args.Ends); err != nil {
		return nil, err
	}
	args.by = a.poster(ctx, cmd, "", isUser(cmd))
	before, after, err := a.writeBoard(ctx, cmd, args, steps, false)
	if err != nil {
		return nil, err
	}
	return a.boardAnswer(cmd, before, after), nil
}

func (a *app) writeBoard(ctx context.Context, cmd pluginsdk.CommandRun, args boardWriteArgs, steps []Step, draftOnly bool) (before, after Board, err error) {
	ws, by := cmd.WorkspaceID, a.editorOf(ctx, cmd)
	if args.Base = trimmed(args.Base); args.Base != nil {
		b, ok := a.store.board(ws, args.Board)
		if !ok {
			return Board{}, Board{}, errBoardNotFound
		}
		if err := a.checkBase(ctx, ws, b.Repo, *args.Base, b.Ends == endsPR); err != nil {
			return Board{}, Board{}, err
		}
	}
	if args.fromFile {
		by.From = proposedByFile
	} else if _, _, ok := a.writerOf(ctx, cmd); ok {
		by.From = proposedByWriter
	}
	people, err := a.peopleFor(ctx, ws, args.people(steps))
	if err != nil {
		return Board{}, Board{}, err
	}
	after, err = a.store.mutateBoard(ctx, ws, args.Board, by, func(b *Board) error {
		before = b.clone()
		if err := checkEdit(*b, cmd, args.Edit); err != nil {
			return err
		}
		if draftOnly && b.Live {
			return errAgentImportLive
		}
		if args.Ends != nil {
			if err := args.proposeEnds(b, a.now()); err != nil {
				return err
			}
			if args.onlyEnds() {
				return nil
			}
		}
		next := b.clone()
		if b.Pending != nil {
			next = b.Pending.clone()
		}
		next.Pending = nil
		was := next.clone()
		args.apply(&next, steps)
		if err := checkBoard(next); err != nil {
			return err
		}
		if err := a.store.checkNewAgentRefs(ws, *b, next); err != nil {
			return err
		}
		if err := checkNewPeople(*b, next, people); err != nil {
			return err
		}
		if b.Live || b.Version > 0 {
			next.ID, next.Live, next.Version, next.EndsProposed = b.ID, false, b.Version, nil
			if !sameSetup(was, next) {
				b.PendingBy = withAuthor(*b, by)
			}
			b.Pending = &next
			return nil
		}
		if err := checkDraftCards(next, a.store.cardsAll(ws, b.ID)); err != nil {
			return err
		}
		*b = next
		return nil
	})
	return before, after, a.editError(ctx, cmd, err)
}

func boardWithdrawCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args boardEditArgs) (any, error) {
	if !agentCall(cmd) && !isUser(cmd) {
		return nil, errPluginBoard
	}
	by := a.editorOf(ctx, cmd)
	var before Board
	b, err := a.store.mutateBoard(ctx, cmd.WorkspaceID, args.Board, by, func(b *Board) error {
		before = b.clone()
		if err := checkEdit(*b, cmd, args.Edit); err != nil {
			return err
		}
		if b.Pending == nil {
			return errNoPendingYet
		}
		if agentCall(cmd) {
			if err := ownPending(*b, by.By); err != nil {
				return err
			}
		}
		b.Pending = nil
		return nil
	})
	if err != nil {
		return nil, a.editError(ctx, cmd, err)
	}
	return a.boardAnswer(cmd, before, b), nil
}

func ownPending(b Board, by Address) error {
	if len(b.PendingBy) == 0 {
		return &foreignPending{By: authorUnknown}
	}
	for _, author := range b.PendingBy {
		if author.By != by {
			return &foreignPending{By: author.By}
		}
	}
	return nil
}

func boardOnCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args boardEditArgs) (any, error) {
	if agentCall(cmd) {
		return a.askOn(ctx, cmd, args)
	}
	if !isUser(cmd) {
		return nil, errUserOnlyBoardOn
	}
	if err := mayWake(ctx, "Turning on a board"); err != nil {
		return nil, err
	}
	b, changes, err := a.switchOn(ctx, cmd.WorkspaceID, args.Board, a.editorOf(ctx, cmd), args.Edit, "")
	if err != nil {
		return nil, a.editError(ctx, cmd, err)
	}
	if changes == nil {
		changes = []Impact{}
	}
	return boardOnReply{Board: b, Impact: changes}, nil
}

func (a *app) switchOn(ctx context.Context, ws, board string, by Editor, edit *int, onAsk string) (Board, []Impact, error) {
	if b, ok := a.store.board(ws, board); ok {
		base, moves := b.Base, b.Version == 0
		if b.Pending != nil && b.Pending.Base != b.Base {
			base, moves = b.Pending.Base, true
		}
		if moves {
			if err := a.checkBase(ctx, ws, b.Repo, base, b.Ends == endsPR); err != nil {
				return Board{}, nil, err
			}
		}
	}
	var changes []Impact
	b, asked, err := a.store.mutateBoardCards(ctx, ws, board, by, func(b *Board, cards []Card) ([]Card, error) {
		if onAsk != "" && b.OnAsk == onAsk {
			return nil, errAskDone
		}
		if edit != nil {
			if err := sameEdit(*b, *edit); err != nil {
				return nil, err
			}
		}
		b.OnAsk = onAsk
		if b.Pending == nil {
			if b.Live {
				return nil, errNoPending
			}
			b.Live, b.Version = true, max(b.Version, 1)
			return nil, nil
		}
		b.Live = true
		next := b.Pending.clone()
		changes = impact(*b, next, cards)
		applyPending(b, next)
		b.Pending = nil
		b.Version++
		var asked []Card
		for _, c := range cards {
			freed := unstick(&c, *b)
			if slices.ContainsFunc(changes, func(i Impact) bool { return i.Card == c.ID && i.Kind == impactStepRemoved }) {
				c.State = stateAsksYou
				c.Ask = askBoardChanged
				freed = true
			}
			if freed {
				asked = append(asked, c)
			}
		}
		return asked, nil
	})
	if b.ID == "" {
		return Board{}, nil, err
	}
	for _, c := range asked {
		a.dropAsks(ctx, ws, c.ID, b)
	}
	a.emit(ctx, topicBoardChanged, BoardChanged{Workspace: ws, Board: b.ID, Version: b.Version, Live: b.Live})
	if err != nil {
		return b, nil, err
	}
	a.tellBoardChange(ctx, ws, b, changes)
	a.pokeSettle(ws)
	return b, changes, nil
}

func boardOffCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args boardArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyOff
	}
	b, err := a.store.mutateBoard(ctx, cmd.WorkspaceID, args.Board, a.editorOf(ctx, cmd), func(b *Board) error {
		if !b.Live {
			return errBoardOff
		}
		b.Live = false
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.emit(ctx, topicBoardChanged, BoardChanged{Workspace: cmd.WorkspaceID, Board: b.ID, Version: b.Version, Live: false})
	return b, nil
}

func trialCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args boardArgs) (any, error) {
	b, ok := a.store.board(cmd.WorkspaceID, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	target, pending := b, b.Pending != nil
	if pending {
		target = *b.Pending
	}
	items := a.trialItems(ctx, cmd.WorkspaceID, target)
	if items == nil {
		items = []TrialItem{}
	}
	return trialReply{OK: len(items) == 0, Pending: pending, Items: items}, nil
}

// impact says what the change does to each open card. An epic has no moves and is left out: when its step goes, leaveLostStep takes it on.
func impact(old, next Board, cards []Card) []Impact {
	var out []Impact
	for _, c := range cards {
		if closed(c.State) || c.Epic != nil {
			continue
		}
		i := Impact{Card: c.ID, Number: c.Number, Now: c.Step, After: c.Step, Kind: impactKeeps}
		switch {
		case !hasStep(next, c.Step):
			i.After = ""
			i.Kind = impactStepRemoved
		case !slices.Equal(movesFrom(old, c.Step), movesFrom(next, c.Step)) || !sameMain(old, next, c.Step):
			i.Kind = impactNextMoveChanges
		}
		out = append(out, i)
	}
	return out
}

func (a *app) trialItems(ctx context.Context, ws string, b Board) []TrialItem {
	items := routeTrial(b, func(r Role) bool { return a.roleFilled(ws, r) })
	items = append(items, councilTrial(b, func(r Role) []Address { return a.workers(ws, r) }, func(who Address) string { return a.whoName(ws, who) })...)
	if err := a.checkBase(ctx, ws, b.Repo, b.Base, b.Ends == endsPR); err != nil {
		items = append(items, TrialItem{Problem: baseProblem(b.Base, err)})
	}
	return append(items, a.runtimeTrial(ctx, ws, b)...)
}

func routeTrial(b Board, filled func(Role) bool) []TrialItem {
	if len(b.Steps) == 0 {
		return []TrialItem{{Problem: "the board has no steps"}}
	}
	reach := reachable(b, b.Steps[0].ID)
	toDone := reachesDone(b)
	var items []TrialItem
	for _, s := range b.Steps {
		if !reach[s.ID] {
			items = append(items, TrialItem{Step: s.ID, Problem: "no move goes to this step from the first step"})
		}
		if r, ok := roleOf(b, s.Role); ok && !filled(r) {
			items = append(items, TrialItem{Step: s.ID, Problem: fmt.Sprintf("no one fills the role %s", r.Title)})
		}
		if s.Gate != nil && !s.Gate.Final && s.Gate.Decider == "" {
			items = append(items, TrialItem{Step: s.ID, Problem: "the gate has no decider"})
		}
		if reach[s.ID] && !toDone[s.ID] {
			items = append(items, TrialItem{Step: s.ID, Problem: "a card on this step cannot get to Done"})
		}
	}
	for _, m := range b.Moves {
		if m.Back && m.Cap == 0 {
			items = append(items, TrialItem{Step: m.From, Problem: fmt.Sprintf("the back move %s → %s has no cap", m.From, m.To)})
		}
	}
	return items
}

func checkBoard(b Board) error {
	if len(b.Steps) > maxSteps {
		return fmt.Errorf("invalid_params: a board has at most %d steps", maxSteps)
	}
	if len(b.Moves) > maxMoves {
		return fmt.Errorf("invalid_params: a board has at most %d moves", maxMoves)
	}
	if b.OutsideWakeCap < 0 || b.OutsideWakeCap > maxOutsideWakeCap {
		return fmt.Errorf("invalid_params: outsideWakeCap must be from 0 to %d", maxOutsideWakeCap)
	}
	if b.Automation.PerDay < 1 || b.Automation.PerDay > maxPerDay {
		return fmt.Errorf("invalid_params: automation perDay must be from 1 to %d", maxPerDay)
	}
	if b.Base != "" && !gitrepo.ValidBranchName(b.Base) {
		return baseError{Kind: baseBadName}
	}
	if err := checkTemplate(branchTemplate(b)); err != nil {
		return err
	}
	return errors.Join(checkColumns(b.Columns), checkRoles(b.Roles), checkSteps(b), checkMoves(b), checkSources(b.Source), checkRisk(b.Risk))
}

func checkColumns(columns []Column) error {
	seen := map[string]bool{}
	for _, col := range columns {
		if err := checkID("column", col.ID, seen); err != nil {
			return err
		}
		if !slices.Contains(columnKinds, col.Kind) {
			return fmt.Errorf("invalid_params: column %s: kind must be one of %s", col.ID, strings.Join(columnKinds, ", "))
		}
	}
	for _, kind := range []string{columnNeedsYou, columnBlocked, columnArchive} {
		if !slices.ContainsFunc(columns, func(col Column) bool { return col.Kind == kind }) {
			return fmt.Errorf("invalid_params: the board needs a column of kind %s", kind)
		}
	}
	return nil
}

func checkRoles(roles []Role) error {
	seen := map[string]bool{}
	for _, r := range roles {
		if err := checkID("role", r.ID, seen); err != nil {
			return err
		}
		if r.Filler != "" && !fillerKind(r.Filler) {
			return fmt.Errorf("invalid_params: role %s: a filler is user:…, agent:… or model:…", r.ID)
		}
		if r.Filler != "" && r.Agents != nil {
			return fmt.Errorf("invalid_params: role %s: give filler or agents, not both", r.ID)
		}
		if err := checkAgentSet(r); err != nil {
			return fmt.Errorf("role %s: %w", r.ID, err)
		}
		if err := checkInstructions("role", r.ID, r.Instructions); err != nil {
			return err
		}
	}
	return nil
}

func checkSteps(b Board) error {
	seen := map[string]bool{}
	for _, s := range b.Steps {
		if err := checkID("step", s.ID, seen); err != nil {
			return err
		}
		kind := columnKind(b, s.Column)
		switch {
		case kind == "":
			return fmt.Errorf("invalid_params: step %s: the board has no column %q", s.ID, s.Column)
		case s.Role == "" && kind != columnDone && kind != columnArchive:
			return fmt.Errorf("invalid_params: step %s needs a role", s.ID)
		case s.Role != "" && !slices.ContainsFunc(b.Roles, func(r Role) bool { return r.ID == s.Role }):
			return fmt.Errorf("invalid_params: step %s: the board has no role %q", s.ID, s.Role)
		case s.Kind != "" && !slices.Contains(sessionKinds, s.Kind):
			return fmt.Errorf("invalid_params: step %s: kind must be one of %s", s.ID, strings.Join(sessionKinds, ", "))
		case len([]rune(s.Title)) > maxTitle:
			return fmt.Errorf("invalid_params: step %s: the title is longer than %d characters", s.ID, maxTitle)
		}
		if err := checkExperts(b, s); err != nil {
			return err
		}
		if err := checkGate(b, s); err != nil {
			return err
		}
		if err := checkSameAgent(b, s); err != nil {
			return err
		}
		if err := checkInstructions("step", s.ID, s.Instructions); err != nil {
			return err
		}
	}
	return nil
}

func checkSameAgent(b Board, s Step) error {
	if s.SameAgentAs == "" {
		return nil
	}
	other, ok := stepOf(b, s.SameAgentAs)
	switch {
	case s.SameAgentAs == s.ID:
		return fmt.Errorf("invalid_params: step %s: sameAgentAs names the step itself", s.ID)
	case !ok:
		return fmt.Errorf("invalid_params: step %s: sameAgentAs names the step %q the board does not have", s.ID, s.SameAgentAs)
	case other.Role != s.Role:
		return fmt.Errorf("invalid_params: step %s: sameAgentAs names the step %s of another role", s.ID, s.SameAgentAs)
	}
	return nil
}

func checkGate(b Board, s Step) error {
	g := s.Gate
	switch {
	case g == nil:
		return nil
	case g.Decider != "" && !fillerKind(g.Decider):
		return fmt.Errorf("invalid_params: step %s: a decider is user:…, person:…, agent:… or model:…", s.ID)
	case g.Fallback != nil && (g.Fallback.After <= 0 || !fillerKind(g.Fallback.To)):
		return fmt.Errorf("invalid_params: step %s: a fallback needs after > 0 and to user:…, agent:… or model:…", s.ID)
	}
	return checkCommittee(b, s)
}

func checkMoves(b Board) error {
	seen := map[string]bool{}
	for _, m := range b.Moves {
		switch {
		case !hasStep(b, m.From) || !hasStep(b, m.To):
			return fmt.Errorf("invalid_params: move %s → %s names a step the board does not have", m.From, m.To)
		case m.From == m.To:
			return fmt.Errorf("invalid_params: move %s → %s goes nowhere", m.From, m.To)
		case seen[m.From+">"+m.To]:
			return fmt.Errorf("invalid_params: move %s → %s is there twice", m.From, m.To)
		case m.Cap < 0 || m.Cap > maxCap:
			return fmt.Errorf("invalid_params: move %s → %s: cap must be from 1 to %d", m.From, m.To, maxCap)
		}
		seen[m.From+">"+m.To] = true
	}
	return nil
}

func checkSources(sources map[string]Source) error {
	for key, src := range sources {
		switch {
		case key == "":
			return errors.New("invalid_params: a source needs an item")
		case src.Kind != sourceWords && src.Kind != sourceAssumption:
			return fmt.Errorf("invalid_params: source %s: kind must be %s or %s", key, sourceWords, sourceAssumption)
		case src.Kind == sourceWords && strings.TrimSpace(src.Words) == "":
			return fmt.Errorf("invalid_params: source %s: kind words needs the user's words", key)
		}
	}
	return nil
}

func checkID(what, id string, seen map[string]bool) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid_params: %s id %q: use 1 to 40 of A-Z, a-z, 0-9, - and _", what, id)
	}
	if seen[id] {
		return fmt.Errorf("invalid_params: %s %s is there twice", what, id)
	}
	seen[id] = true
	return nil
}

func checkDraftCards(next Board, cards []Card) error {
	for _, c := range cards {
		if !hasStep(next, c.Step) {
			return fmt.Errorf("card #%d is on the step %s: move it first or keep the step", c.Number, c.Step)
		}
	}
	return nil
}

func (args boardWriteArgs) empty() bool {
	return args.Steps == nil && args.Moves == nil && args.Roles == nil && args.Columns == nil &&
		args.Sources == nil && args.AutomationOn == nil && args.PerDay == nil && args.OutsideWakeCap == nil && args.Risk == nil &&
		args.Base == nil && args.BranchName == nil && args.Ends == nil
}

// people are those whom the written roles and gates name.
func (args boardWriteArgs) people(steps []Step) []Address {
	var b Board
	args.apply(&b, steps)
	return boardPeople(b)
}

func (args boardWriteArgs) onlyEnds() bool {
	args.Ends = nil
	return args.empty()
}

func (args boardWriteArgs) proposeEnds(b *Board, now time.Time) error {
	ends, err := readEnds(args.Ends)
	if err != nil {
		return err
	}
	b.EndsProposed = nil
	if ends != b.Ends {
		b.EndsProposed = &EndsProposal{Ends: ends, By: args.by.by, From: args.by.from, At: now}
	}
	return nil
}

func (args boardWriteArgs) steps() ([]Step, error) {
	if args.Steps == nil {
		return nil, nil
	}
	out := make([]Step, 0, len(*args.Steps))
	for _, in := range *args.Steps {
		s := Step{ID: in.ID, Title: cmp.Or(strings.TrimSpace(in.Title), in.ID), Role: in.Role, Column: in.Column, Kind: in.Kind, Code: in.Code, SameAgentAs: in.SameAgentAs, Experts: slices.Clone(in.Experts), Instructions: instructionsOf(in.Instructions, "")}
		votes := len(in.GateCommittee) > 0 || in.GateRule != ""
		if in.GateDecider != "" || len(in.GateWhen) > 0 || in.GateAfter != "" || in.GateTo != "" || in.GateFinal || votes {
			s.Gate = &Gate{Decider: in.GateDecider, When: slices.Clone(in.GateWhen), Final: in.GateFinal}
		}
		if votes {
			s.Gate.Committee = &Committee{Roles: slices.Clone(in.GateCommittee), Rule: cmp.Or(in.GateRule, ruleAll)}
			s.Gate.Decider = cmp.Or(s.Gate.Decider, userLocal)
		}
		if in.GateAfter != "" || in.GateTo != "" {
			after, err := time.ParseDuration(in.GateAfter)
			if err != nil {
				return nil, fmt.Errorf("invalid_params: step %s: gateAfter: %w", in.ID, err)
			}
			s.Gate.Fallback = &Fallback{After: after, To: in.GateTo}
		}
		out = append(out, s)
	}
	return out, nil
}

func (args boardWriteArgs) apply(b *Board, steps []Step) {
	if args.Columns != nil {
		b.Columns = slices.Clone(*args.Columns)
	}
	if args.Roles != nil {
		roles := make([]Role, 0, len(*args.Roles))
		for _, in := range *args.Roles {
			r := Role{ID: in.ID, Title: cmp.Or(strings.TrimSpace(in.Title), in.ID), Filler: in.Filler, Agents: in.Agents}
			if !args.literal {
				old, _ := roleOf(*b, in.ID)
				r = r.over(*b)
				r.Instructions = old.Instructions
			}
			r.Instructions = instructionsOf(in.Instructions, r.Instructions)
			roles = append(roles, r.clone())
		}
		b.Roles = roles
	}
	if args.Steps != nil {
		b.Steps = args.keepInstructions(b.Steps, steps)
	}
	if args.Moves != nil {
		b.Moves = slices.Clone(*args.Moves)
	}
	if args.Sources != nil {
		b.Source = make(map[string]Source, len(*args.Sources))
		for _, src := range *args.Sources {
			b.Source[src.Item] = Source{Kind: src.Kind, Words: src.Words}
		}
	}
	if args.AutomationOn != nil {
		b.Automation.On = *args.AutomationOn
	}
	if args.PerDay != nil {
		b.Automation.PerDay = *args.PerDay
	}
	if args.OutsideWakeCap != nil {
		b.OutsideWakeCap = *args.OutsideWakeCap
	}
	if args.Risk != nil {
		b.Risk = cleanRisk(*args.Risk)
	}
	if args.Base != nil {
		b.Base = strings.TrimSpace(*args.Base)
	}
	if args.BranchName != nil {
		b.BranchName = cleanTemplate(*args.BranchName)
	}
}

func (args boardWriteArgs) keepInstructions(old, steps []Step) []Step {
	steps = slices.Clone(steps)
	if args.literal {
		return steps
	}
	for i, in := range *args.Steps {
		if j := slices.IndexFunc(old, func(s Step) bool { return s.ID == in.ID }); in.Instructions == nil && j >= 0 {
			steps[i].Instructions = old[j].Instructions
		}
	}
	return steps
}

func (r Role) over(b Board) Role {
	if r.Agents != nil {
		return r
	}
	old, ok := roleOf(b, r.ID)
	if ok && (r.Filler == "" || r.Filler == old.Filler) {
		r.Filler, r.Agents = old.Filler, old.Agents
		return r
	}
	exact := exactRole(r.Filler)
	r.Filler, r.Agents = exact.Filler, exact.Agents
	return r
}

func sameMain(old, next Board, step string) bool {
	was, _ := mainNext(old, step)
	now, _ := mainNext(next, step)
	return was == now
}

func movesFrom(b Board, step string) []Move {
	var out []Move
	for _, m := range b.Moves {
		if m.From == step {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(x, y Move) int { return strings.Compare(x.To, y.To) })
	return out
}

func reachable(b Board, from string) map[string]bool {
	seen := map[string]bool{from: true}
	for queue := []string{from}; len(queue) > 0; queue = queue[1:] {
		for _, m := range b.Moves {
			if m.From == queue[0] && !seen[m.To] {
				seen[m.To] = true
				queue = append(queue, m.To)
			}
		}
	}
	return seen
}

func reachesDone(b Board) map[string]bool {
	seen := map[string]bool{}
	var queue []string
	for _, s := range b.Steps {
		if columnKind(b, s.Column) == columnDone {
			seen[s.ID] = true
			queue = append(queue, s.ID)
		}
	}
	for ; len(queue) > 0; queue = queue[1:] {
		for _, m := range b.Moves {
			if m.To == queue[0] && !seen[m.From] {
				seen[m.From] = true
				queue = append(queue, m.From)
			}
		}
	}
	return seen
}

func hasStep(b Board, id string) bool {
	_, ok := stepOf(b, id)
	return ok
}

func roleOf(b Board, id string) (Role, bool) {
	i := slices.IndexFunc(b.Roles, func(r Role) bool { return r.ID == id })
	if i < 0 {
		return Role{}, false
	}
	return b.Roles[i], true
}

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/memoryapi"
)

const (
	maxAgentName   = 80
	maxRoles       = 10
	maxRoleName    = 40
	maxAgentSteps  = 64
	maxCardsAtOnce = 10
	maxKnowledge   = 20
	maxPagePath    = 300
	maxModelName   = 100
	maxEffort      = 20

	modelCardsAtOnce = 3

	trialInstall = "%s runs on %s, which is not installed yet: Clubmate installs its own %s adapter at the first step (%s); a %s CLI on PATH is not used"
)

var (
	errAgentNotFound  = errors.New("agent not found")
	errAgentName      = fmt.Errorf("invalid_params: name must be 1 to %d characters", maxAgentName)
	errAgentRoles     = fmt.Errorf("invalid_params: roles must be 1 to %d names of 1 to %d characters", maxRoles, maxRoleName)
	errAgentSteps     = fmt.Errorf("invalid_params: steps must be at most %d step ids", maxAgentSteps)
	errCardsPer       = fmt.Errorf("invalid_params: cardsPer must be %s or %s", cardsPerAll, cardsPerBoard)
	errCardsAtOnce    = fmt.Errorf("invalid_params: cardsAtOnce must be from 1 to %d", maxCardsAtOnce)
	errKnowledge      = fmt.Errorf("invalid_params: knowledge must be at most %d wiki page paths of 1 to %d characters, without ..", maxKnowledge, maxPagePath)
	errModelLong      = fmt.Errorf("invalid_params: model is longer than %d characters", maxModelName)
	errEffortLong     = fmt.Errorf("invalid_params: effort is longer than %d characters", maxEffort)
	errPluginTeam     = errors.New("only the user and agent sessions change the team")
	errFillLiveBoard  = errors.New("only the user fills a role of a live board")
	errRoleNotFound   = errors.New("the board has no such role")
	errFillArgs       = errors.New("invalid_params: give filler or agents, not both and not neither")
	errRoleChanged    = errors.New("the role changed in the meantime")
	errFillerKind     = errors.New("invalid_params: filler must be user:local, person:<id>, agent:<id> or model:<runtime>/<model>")
	errInstructionLen = fmt.Errorf("invalid_params: instructions are longer than %d characters", maxText)
	errFallbacks      = errors.New(`invalid_params: fallbacks must be strings kind=address, each kind once; the kind is question or limit; the address is user:…, agent:<id> or model:<runtime>/<model> (limit: only model:<runtime>/<model>), or empty to clear the kind`)
	errFallbackLimit  = errors.New("invalid_params: the limit fallback must be model:<runtime>/<model> on another runtime than the agent's, since a usage limit holds the whole runtime")
	errFallbackLive   = errors.New("only the user changes the fallbacks of an agent that fills a role of a live board; an agent session asks them with factory_fallbacks_set")
)

var fallbackKinds = []string{fallbackQuestion, fallbackLimit}

type Agent struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Roles        []string           `json:"roles"`
	Runtime      string             `json:"runtime"`
	Model        string             `json:"model,omitempty"`
	Effort       string             `json:"effort,omitempty"`
	Instructions string             `json:"instructions,omitempty"`
	Steps        []string           `json:"steps,omitempty"`
	CardsAtOnce  int                `json:"cardsAtOnce"`
	CardsPer     string             `json:"cardsPer,omitempty"`
	Fallbacks    map[string]Address `json:"fallbacks,omitempty"`
	Knowledge    []string           `json:"knowledge,omitempty"`
	Frozen       []Note             `json:"memory,omitempty"`
	NotesMoved   bool               `json:"memoryMigrated,omitempty"`

	addr Address
}

type Note = memoryapi.Note

type agentWriteArgs struct {
	Agent        string    `json:"agent"`
	Name         string    `json:"name"`
	Roles        []string  `json:"roles"`
	Runtime      *string   `json:"runtime"`
	Model        *string   `json:"model"`
	Effort       *string   `json:"effort"`
	Instructions *string   `json:"instructions"`
	Steps        *[]string `json:"steps"`
	CardsAtOnce  *int      `json:"cardsAtOnce"`
	CardsPer     *string   `json:"cardsPer"`
	Knowledge    *[]string `json:"knowledge"`
	Fallbacks    *[]string `json:"fallbacks"`
}

type fillArgs struct {
	Board  string     `json:"board"`
	Role   string     `json:"role"`
	Filler Address    `json:"filler,omitempty"`
	Agents *[]string  `json:"agents,omitempty"`
	Expect *[]Address `json:"expect,omitempty"`
	Edit   *int       `json:"edit,omitempty"`
	// GiveAccess is the yes of the owner or an admin to the access that the role needs.
	GiveAccess bool `json:"giveAccess,omitempty"`
}

func agentsCommand(a *app, _ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	return a.viewAgents(a.store.agents(cmd.WorkspaceID)), nil
}

func agentWriteCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args agentWriteArgs) (any, error) {
	if !teamCaller(cmd) {
		return nil, errPluginTeam
	}
	ws := cmd.WorkspaceID
	ag := Agent{CardsAtOnce: 1}
	var old Agent
	if args.Agent != "" {
		var ok bool
		if old, ok = a.store.agent(ws, args.Agent); !ok {
			return nil, errAgentNotFound
		}
		ag = old
	}
	if err := args.apply(&ag); err != nil {
		return nil, err
	}
	if err := a.nameRuntime(ctx, ws, &ag, args); err != nil {
		return nil, err
	}
	if args.Fallbacks != nil {
		fallbacks, err := a.fallbackMap(ctx, ws, *args.Fallbacks)
		if err != nil {
			return nil, err
		}
		if !isUser(cmd) && (a.onLiveBoard(ws, old) || a.onLiveBoard(ws, ag)) {
			return nil, errFallbackLive
		}
		ag.Fallbacks = fallbacks
	}
	if !isUser(cmd) && len(ag.Fallbacks) > 0 && a.onLiveBoard(ws, ag) && !a.onLiveBoard(ws, old) {
		return nil, errFallbackLive
	}
	if !limitFallbackOK(ag) {
		return nil, errFallbackLimit
	}
	if ag.ID == "" {
		ag.ID = id.New("fa")
	}
	if args.Agent == "" {
		ag.NotesMoved = true
	}
	stored, err := a.store.putAgent(ctx, ws, ag, args.Agent == "")
	if err != nil {
		return nil, err
	}
	if args.Agent == "" {
		a.notes.set(map[string][]Note{stored.ID: {}})
	}
	a.poke(ws)
	return a.viewAgent(stored), nil
}

func fillCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args fillArgs) (any, error) {
	if !teamCaller(cmd) {
		return nil, errPluginTeam
	}
	ws := cmd.WorkspaceID
	b, ok := a.store.board(ws, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if b.Live && !isUser(cmd) {
		return nil, errFillLiveBoard
	}
	if (args.Filler == "") == (args.Agents == nil) {
		return nil, errFillArgs
	}
	if args.Filler != "" {
		if err := a.checkFiller(ctx, ws, b.Repo, args.Filler); err != nil {
			return nil, err
		}
	}
	want := args.role()
	if err := checkAgentSet(want); err != nil {
		return nil, err
	}
	if isPerson(args.Filler) {
		if err := a.fillAccess(ctx, cmd, b, args, want); err != nil {
			return nil, err
		}
	}
	var before Board
	stored, err := a.store.mutateBoard(ctx, ws, args.Board, a.editorOf(ctx, cmd), func(b *Board) error {
		before = b.clone()
		target, waits, err := a.checkFill(cmd, *b, args, want)
		if err != nil {
			return err
		}
		if waits {
			next := target.clone()
			next.Pending = nil
			if err := refill(&next, args.Role, want); err != nil {
				return err
			}
			b.PendingBy, b.Pending = withAuthor(*b, a.editorOf(ctx, cmd)), &next
			return nil
		}
		if err := refill(b, args.Role, want); err != nil {
			return err
		}
		if b.Pending != nil {
			return refill(b.Pending, args.Role, want)
		}
		return nil
	})
	if errors.Is(err, errNoChange) {
		b, _ = a.store.board(ws, args.Board)
		return a.boardAnswer(cmd, b, b), nil
	}
	if err != nil {
		return nil, a.editError(ctx, cmd, err)
	}
	a.poke(ws)
	return a.boardAnswer(cmd, before, stored), nil
}

// checkFill gives the setup that the role is written to, and says if that is a change that waits to be switched on.
func (a *app) checkFill(cmd pluginsdk.CommandRun, b Board, args fillArgs, want Role) (target Board, waits bool, err error) {
	if args.Edit != nil {
		if err := sameEdit(b, *args.Edit); err != nil {
			return b, false, err
		}
	}
	if b.Live && !isUser(cmd) {
		return b, false, errFillLiveBoard
	}
	waits = !isUser(cmd) && b.Version > 0
	target = b
	if waits {
		target = switchTarget(b)
	}
	role, ok := roleOf(target, args.Role)
	if !ok {
		return b, false, errRoleNotFound
	}
	for _, id := range want.agents() {
		if _, ok := a.store.agent(cmd.WorkspaceID, id); !ok {
			return b, false, errAgentNotFound
		}
	}
	same := role.filledLike(want)
	if b.Pending != nil && !waits {
		pending, ok := roleOf(*b.Pending, args.Role)
		same = same && (!ok || pending.filledLike(want))
	}
	if same {
		return b, false, errNoChange
	}
	if now := a.workers(cmd.WorkspaceID, role); args.Expect != nil && !lists.SameMembers(now, *args.Expect) {
		return b, false, fmt.Errorf("%w: now %s", errRoleChanged, a.workerNames(cmd.WorkspaceID, now))
	}
	return target, waits, nil
}

// fillAccess writes the access that a person needs for the role before the role itself: a stop between the two leaves only a person who sees the board.
func (a *app) fillAccess(ctx context.Context, cmd pluginsdk.CommandRun, b Board, args fillArgs, want Role) error {
	if err := mayChange(ctx, b.ID, contract.RightBoardBuild); err != nil {
		return err
	}
	if _, _, err := a.checkFill(cmd, b, args, want); err != nil {
		return ignoreNoChange(a.editError(ctx, cmd, err))
	}
	people, err := a.peopleFor(ctx, cmd.WorkspaceID, []Address{args.Filler})
	if err != nil {
		return err
	}
	by, _ := pluginsdk.SubjectFrom(ctx)
	write, err := roleAccess(memberAt(people, args.Filler), b.ID, args.GiveAccess, isUser(cmd) && givesAccess(by))
	if err != nil || !write {
		return err
	}
	access := contract.BoardAccess{Person: personOf(args.Filler), Board: liveBoard(b.ID)}
	return a.host.RunCommand(ctx, cmdid.RemoteBoardAccess, cmd.WorkspaceID, access, nil)
}

func (args fillArgs) role() Role {
	if args.Agents != nil {
		return Role{Agents: agentSet(*args.Agents)}
	}
	return exactRole(args.Filler)
}

func (args agentWriteArgs) apply(ag *Agent) error {
	name := strings.TrimSpace(args.Name)
	if name == "" || len([]rune(name)) > maxAgentName {
		return errAgentName
	}
	roles, err := cleanNames(args.Roles, maxRoles, maxRoleName)
	if err != nil || len(roles) == 0 {
		return errAgentRoles
	}
	ag.Name, ag.Roles = name, roles
	if args.Runtime != nil {
		ag.Runtime = strings.TrimSpace(*args.Runtime)
	}
	if args.Model != nil {
		if len(*args.Model) > maxModelName {
			return errModelLong
		}
		ag.Model = strings.TrimSpace(*args.Model)
	}
	if args.Effort != nil {
		if len(*args.Effort) > maxEffort {
			return errEffortLong
		}
		ag.Effort = strings.TrimSpace(*args.Effort)
	}
	if args.Instructions != nil {
		if len([]rune(*args.Instructions)) > maxText {
			return errInstructionLen
		}
		ag.Instructions = *args.Instructions
	}
	if args.Steps != nil {
		steps, err := cleanNames(*args.Steps, maxAgentSteps, maxRoleName)
		if err != nil {
			return errAgentSteps
		}
		ag.Steps = steps
	}
	if args.CardsAtOnce != nil {
		if *args.CardsAtOnce < 1 || *args.CardsAtOnce > maxCardsAtOnce {
			return errCardsAtOnce
		}
		ag.CardsAtOnce = *args.CardsAtOnce
	}
	if args.CardsPer != nil {
		switch *args.CardsPer {
		case cardsPerAll:
			ag.CardsPer = ""
		case cardsPerBoard:
			ag.CardsPer = cardsPerBoard
		default:
			return errCardsPer
		}
	}
	if args.Knowledge != nil {
		pages, err := cleanNames(*args.Knowledge, maxKnowledge, maxPagePath)
		if err != nil || slices.ContainsFunc(pages, func(p string) bool { return strings.Contains(p, "..") }) {
			return errKnowledge
		}
		ag.Knowledge = pages
	}
	return nil
}

func (a *app) fallbackMap(ctx context.Context, ws string, list []string) (map[string]Address, error) {
	out := map[string]Address{}
	for _, item := range list {
		kind, to, ok := strings.Cut(item, "=")
		kind, to = strings.TrimSpace(kind), strings.TrimSpace(to)
		if !ok || !slices.Contains(fallbackKinds, kind) {
			return nil, errFallbacks
		}
		if _, dup := out[kind]; dup {
			return nil, errFallbacks
		}
		if to == "" {
			out[kind] = ""
			continue
		}
		if kind == fallbackLimit {
			if k, _, err := ParseAddress(to); err != nil || k != addrModel {
				return nil, errFallbackLimit
			}
		}
		if err := a.checkFiller(ctx, ws, "", Address(to)); err != nil {
			return nil, err
		}
		out[kind] = Address(to)
	}
	for kind, to := range out {
		if to == "" {
			delete(out, kind)
		}
	}
	return out, nil
}

func limitFallbackOK(ag Agent) bool {
	to, ok := ag.Fallbacks[fallbackLimit]
	if !ok {
		return true
	}
	runtime, model := modelOf(to)
	return model != "" && runtime != cmp.Or(ag.Runtime, legacyRuntime)
}

func (a *app) onLiveBoard(ws string, ag Agent) bool {
	for _, b := range a.store.boards(ws) {
		if b.Live && slices.ContainsFunc(b.Roles, func(r Role) bool { return fills(ag, r) }) {
			return true
		}
	}
	return false
}

// nameRuntime writes the runtime into an agent that names none. An agent from an older version ran on the legacy one.
func (a *app) nameRuntime(ctx context.Context, ws string, ag *Agent, args agentWriteArgs) error {
	switch {
	case ag.Runtime != "":
	case args.Agent != "" && args.Runtime == nil:
		ag.Runtime = legacyRuntime
	default:
		ag.Runtime = ownRuntime(a.exec.Runtimes(ctx, ws, ""), "")
	}
	return a.checkRuntime(ctx, ws, ag.Runtime, ag.Model)
}

func (a *app) checkRuntime(ctx context.Context, ws, runtime, model string) error {
	infos := a.exec.Runtimes(ctx, ws, "")
	switch {
	case runtime == "":
		return errRuntimesUnknown
	case len(infos) == 0:
		// A failed read refuses nothing: the start checks again.
		return nil
	}
	i := slices.IndexFunc(infos, func(r RuntimeInfo) bool { return r.Name == runtime })
	if i < 0 {
		names := make([]string, 0, len(infos))
		for _, r := range infos {
			names = append(names, r.Name)
		}
		return fmt.Errorf("invalid_params: runtime %q is not known here; known: %s", runtime, strings.Join(names, ", "))
	}
	if model != "" && len(infos[i].Models) > 0 && !slices.Contains(infos[i].Models, model) {
		return fmt.Errorf("invalid_params: runtime %s has no model %q; models: %s", runtime, model, strings.Join(infos[i].Models, ", "))
	}
	return nil
}

func (a *app) checkFiller(ctx context.Context, ws, repo string, filler Address) error {
	kind, ref, err := ParseAddress(string(filler))
	if err != nil || !fillerKind(filler) {
		return errFillerKind
	}
	switch kind {
	case addrAgent:
		if _, ok := a.store.agent(ws, ref); !ok {
			return errAgentNotFound
		}
	case addrModel:
		runtime, model := modelOf(filler)
		return a.checkRuntime(ctx, ws, runtime, model)
	}
	return nil
}

func (a *app) runtimeTrial(ctx context.Context, ws string, b Board) []TrialItem {
	var infos []RuntimeInfo
	var items []TrialItem
	for _, s := range b.Steps {
		r, ok := roleOf(b, s.Role)
		if !ok {
			continue
		}
		for _, ag := range a.fillers(ws, b, s, r) {
			if infos == nil {
				infos = a.exec.Runtimes(ctx, ws, b.Repo)
			}
			if info := runtimeInfo(infos, ag.Runtime); info.State == runtimeInstall {
				items = append(items, TrialItem{Step: s.ID, Problem: fmt.Sprintf(trialInstall, ag.Name, ag.Runtime, ag.Runtime, installSize(info.Why), ag.Runtime)})
			} else if why, ok := usable(infos, ag.Runtime); !ok {
				items = append(items, TrialItem{Step: s.ID, Problem: fmt.Sprintf("%s runs on %s, which cannot run here: %s", ag.Name, ag.Runtime, why)})
			} else if why, ok := hasModel(infos, ag); !ok {
				items = append(items, TrialItem{Step: s.ID, Problem: why})
			}
		}
	}
	return items
}

func (a *app) roleFilled(ws string, r Role) bool {
	return r.Filler != "" || slices.ContainsFunc(a.store.agents(ws), func(ag Agent) bool { return fills(ag, r) })
}

func fills(ag Agent, r Role) bool {
	switch {
	case r.Agents != nil:
		return slices.Contains(*r.Agents, ag.ID)
	case r.Filler == Address(addrAgent+":"+ag.ID):
		return true
	case r.Filler != "" && !strings.HasPrefix(string(r.Filler), addrAgent+":"):
		return false
	}
	return slices.ContainsFunc(ag.Roles, func(name string) bool {
		return strings.EqualFold(name, r.ID) || strings.EqualFold(name, r.Title)
	})
}

func (a *app) workers(ws string, r Role) []Address {
	if r.Filler != "" && !strings.HasPrefix(string(r.Filler), addrAgent+":") {
		return []Address{r.Filler}
	}
	var out []Address
	for _, ag := range a.store.agents(ws) {
		if fills(ag, r) {
			out = append(out, ag.address())
		}
	}
	return out
}

func (a *app) workerNames(ws string, addrs []Address) string {
	if len(addrs) == 0 {
		return "nobody has it"
	}
	names := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		names = append(names, a.whoName(ws, addr))
	}
	return strings.Join(names, ", ") + " has it"
}

func (a *app) stillFills(ws, board, step string, addr Address) bool {
	b, ok := a.store.board(ws, board)
	if !ok {
		return false
	}
	s, ok := stepOf(b, step)
	if !ok {
		return false
	}
	r, ok := roleOf(b, s.Role)
	return ok && (isHuman(addr) && r.Filler == addr || slices.ContainsFunc(a.fillers(ws, b, s, r), func(ag Agent) bool { return ag.address() == addr }))
}

func (ag Agent) address() Address {
	if ag.addr != "" {
		return ag.addr
	}
	return agentAddress(ag.ID)
}

func modelFiller(addr Address, r Role) Agent {
	runtime, model := modelOf(addr)
	return Agent{Name: modelName(addr), Roles: []string{cmp.Or(r.Title, r.ID)}, Runtime: runtime, Model: model, CardsAtOnce: modelCardsAtOnce, addr: addr}
}

func modelName(addr Address) string {
	runtime, model := modelOf(addr)
	switch model {
	case "":
		return "a model"
	case "default":
		model = runtime
	}
	return modelLabel(model) + " (model)"
}

func (a *app) fillers(ws string, b Board, step Step, r Role) []Agent {
	if kind, _, err := ParseAddress(string(r.Filler)); err == nil && kind == addrModel {
		return []Agent{modelFiller(r.Filler, r)}
	}
	var out []Agent
	for _, ag := range a.store.agents(ws) {
		if fills(ag, r) && (len(ag.Steps) == 0 || slices.Contains(ag.Steps, step.ID)) {
			out = append(out, ag)
		}
	}
	return out
}

func (a *app) fillerOf(ws string, b Board, step Step, addr Address) (Agent, bool) {
	kind, ref, err := ParseAddress(string(addr))
	switch {
	case err != nil:
		return Agent{}, false
	case kind == addrModel:
		r, _ := roleOf(b, step.Role)
		return modelFiller(addr, r), true
	case kind == addrAgent:
		return a.store.agent(ws, ref)
	}
	return Agent{}, false
}

func usable(infos []RuntimeInfo, runtime string) (string, bool) {
	i := slices.IndexFunc(infos, func(r RuntimeInfo) bool { return r.Name == runtime })
	switch {
	case len(infos) == 0:
		return "", true
	case i < 0:
		return whyNoRuntime, false
	case !infos[i].Usable:
		return cmp.Or(infos[i].Why, "it is not usable"), false
	}
	return "", true
}

func hasModel(infos []RuntimeInfo, ag Agent) (string, bool) {
	i := slices.IndexFunc(infos, func(r RuntimeInfo) bool { return r.Name == ag.Runtime })
	if ag.addr == "" || i < 0 || len(infos[i].Models) == 0 || slices.Contains(infos[i].Models, ag.Model) {
		return "", true
	}
	return fmt.Sprintf("%s: %s has no model %q", ag.Name, ag.Runtime, ag.Model), false
}

func (r Role) agents() []string {
	if r.Agents == nil {
		return nil
	}
	return *r.Agents
}

func (r Role) filledLike(want Role) bool {
	if (r.Agents == nil) != (want.Agents == nil) || r.Filler != want.Filler {
		return false
	}
	return lists.SameMembers(r.agents(), want.agents())
}

func exactRole(filler Address) Role {
	if kind, ref, err := ParseAddress(string(filler)); err == nil && kind == addrAgent {
		return Role{Agents: agentSet([]string{ref})}
	}
	return Role{Filler: filler}
}

func refill(b *Board, id string, want Role) error {
	next := b.clone()
	setRole(next.Roles, id, want)
	if err := checkSteps(next); err != nil && checkSteps(*b) == nil {
		return err
	}
	b.Roles = next.Roles
	return nil
}

func setRole(roles []Role, id string, want Role) {
	if i := slices.IndexFunc(roles, func(r Role) bool { return r.ID == id }); i >= 0 {
		want = want.clone()
		roles[i].Filler, roles[i].Agents = want.Filler, want.Agents
	}
}

func checkAgentSet(r Role) error {
	ids := slices.Sorted(slices.Values(r.agents()))
	switch {
	case slices.Contains(ids, ""):
		return errors.New("invalid_params: agents must be agent ids, as in fa_…")
	case len(slices.Compact(ids)) < len(r.agents()):
		return errors.New("invalid_params: agents names an agent twice")
	}
	return nil
}

func teamCaller(cmd pluginsdk.CommandRun) bool {
	switch cmd.Via {
	case "", pluginsdk.ViaRemote, pluginsdk.ViaCore:
		return true
	}
	return false
}

func cleanNames(in []string, most, longest int) ([]string, error) {
	if len(in) > most {
		return nil, errors.New("too many")
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || len([]rune(s)) > longest {
			return nil, errors.New("bad name")
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (s *store) agents(ws string) []Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]Agent, 0, len(st.agents))
	for _, ag := range st.agents {
		out = append(out, ag.clone())
	}
	slices.SortFunc(out, func(x, y Agent) int { return cmp.Or(strings.Compare(x.Name, y.Name), strings.Compare(x.ID, y.ID)) })
	return out
}

func (s *store) agent(ws, id string) (Agent, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return Agent{}, false
	}
	ag, ok := st.agents[id]
	return ag.clone(), ok
}

func (s *store) putAgent(ctx context.Context, ws string, ag Agent, create bool) (Agent, error) {
	if err := s.ensure(ctx, ws); err != nil {
		return Agent{}, err
	}
	defer s.lock(ws)()
	if err := mayBuildAll(ctx); err != nil {
		return Agent{}, err
	}
	old, ok := s.agent(ws, ag.ID)
	if expected, yes := ctx.Value(profileVersion{}).(string); yes && (!ok || revisionOf(old) != expected) {
		return Agent{}, errRoomChanged
	}
	for _, to := range ag.Fallbacks {
		if kind, ref, err := ParseAddress(string(to)); err == nil && kind == addrAgent && !slices.Contains(slices.Collect(maps.Values(old.Fallbacks)), to) {
			if _, found := s.agent(ws, ref); !found {
				return Agent{}, errAgentNotFound
			}
		}
	}
	switch {
	case ok:
		ag.Frozen, ag.NotesMoved = old.Frozen, old.NotesMoved
		if ag.Fallbacks == nil {
			ag.Fallbacks = old.Fallbacks
		}
	case !create:
		return Agent{}, errAgentNotFound
	}
	if err := s.h.StorageSet(ctx, agentKey(ws, ag.ID), ag); err != nil {
		return Agent{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].agents[ag.ID] = ag.clone()
	s.touched(ws, "", "")
	return ag, nil
}

func (s *store) loadTeam(ctx context.Context, ws string, st *workspaceState) error {
	if err := loadEach(ctx, s.h, agentKey(ws, ""), func(ag Agent) { st.agents[ag.ID] = ag }); err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	if err := loadEach(ctx, s.h, claimKey(ws, ""), func(cl claim) { st.claims[cl.Card] = cl }); err != nil {
		return fmt.Errorf("claims: %w", err)
	}
	if err := loadEach(ctx, s.h, retroKey(ws, ""), func(r Retro) { st.retros[r.Run] = r }); err != nil {
		return fmt.Errorf("retros: %w", err)
	}
	keys, err := s.h.StorageList(ctx, pastKey(ws, ""))
	if err != nil {
		return fmt.Errorf("past runs: %w", err)
	}
	for _, key := range keys {
		var runs []pastRun
		if ok, err := s.h.StorageGet(ctx, key, &runs); err != nil || !ok {
			return fmt.Errorf("read %s: %w", key, err)
		}
		st.past[strings.TrimPrefix(key, pastKey(ws, ""))] = runs
	}
	return nil
}

func loadEach[T any](ctx context.Context, h storage, prefix string, keep func(T)) error {
	keys, err := h.StorageList(ctx, prefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		var v T
		if ok, err := h.StorageGet(ctx, key, &v); err != nil || !ok {
			return fmt.Errorf("read %s: %w", key, err)
		}
		keep(v)
	}
	return nil
}

func (ag Agent) clone() Agent {
	ag.Roles = slices.Clone(ag.Roles)
	ag.Steps = slices.Clone(ag.Steps)
	ag.Fallbacks = maps.Clone(ag.Fallbacks)
	ag.Knowledge = slices.Clone(ag.Knowledge)
	ag.Frozen = slices.Clone(ag.Frozen)
	return ag
}

func agentKey(ws, id string) string {
	return "agent/" + ws + "/" + id
}

func goneNotesKey(ws, agent string) string {
	return "notes-gone/" + ws + "/" + agent
}

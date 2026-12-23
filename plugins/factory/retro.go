package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	retroStep     = "retro"
	retroKind     = "review"
	retroSize     = "S"
	retroEntries  = 60
	retroChars    = 12000
	retroOps      = 20
	maxNoteChars  = 1000
	maxMemory     = 200
	retroDrops    = 500
	notifyTitle   = "Factory"
	notifyKind    = "info"
	notifyTimeout = 5 * time.Second

	notifyPostMethod = "notify.post"

	sourceUser = "you"
	sourceSelf = "own note"

	transcriptGone = "transcript not available"

	markRetroNoChange = "retro ended without changes"
)

var (
	errUserOnlyMemory  = errors.New("only the user edits or removes a memory note; an agent adds a note to its own memory")
	errUserOnlyRetro   = errors.New("only the user starts a retro")
	errUserOnlyUndo    = errors.New("only the user undoes a retro note")
	errNotRetroRun     = errors.New("only a retro run can apply a retro")
	errRetroApplied    = errors.New("this retro is already applied")
	errNoteNotFound    = errors.New("note not found")
	errUserNote        = errors.New("a retro cannot change or remove a note from the user: leave it out and call again")
	errNoteNotUndoable = errors.New("this note was not added or changed by a retro")
	errRetroTarget     = errors.New("invalid_params: give agent or card")
	errNoCardOfAgent   = errors.New("this agent has not worked on a card yet: give card")
	errNoteText        = fmt.Errorf("invalid_params: a note is 1 to %d characters", maxNoteChars)
	errMemoryFull      = fmt.Errorf("memory is full (%d notes): remove a note first", maxMemory)
	errRetroOps        = fmt.Errorf("invalid_params: at most %d items in each of add, change and remove", retroOps)
	errLessonsGrow     = errors.New("invalid_params: the lessons grow over the limit of a step prompt: merge or remove lessons of the same agent in this call, or leave the add out, and call again")
	errRetroMismatch   = errors.New("invalid_params: agent, team and card must match the retro this run was started for")
	errPairText        = errors.New(`invalid_params: write each item as "<id>|<text>"`)
)

type Retro struct {
	Run     string    `json:"run"`
	Card    string    `json:"card"`
	Number  int       `json:"number"`
	Agent   string    `json:"agent,omitempty"`
	Team    bool      `json:"team,omitempty"`
	Auto    bool      `json:"auto,omitempty"`
	By      Address   `json:"by"`
	At      time.Time `json:"at"`
	Started bool      `json:"started,omitempty"`
	Applied bool      `json:"applied,omitempty"`
	Done    bool      `json:"done,omitempty"`
	Changed int       `json:"changed,omitempty"`
	Posted  bool      `json:"posted,omitempty"`
	Shown   []string  `json:"shown,omitempty"`
	ShownAt time.Time `json:"shownAt,omitzero"`
}

type memoryNoteArgs struct {
	Agent  string `json:"agent"`
	Text   string `json:"text"`
	Note   string `json:"note"`
	Remove bool   `json:"remove"`
}

type retroArgs struct {
	Agent string `json:"agent"`
	Card  string `json:"card"`
}

type retroApplyArgs struct {
	Agent  string   `json:"agent"`
	Team   bool     `json:"team"`
	Card   string   `json:"card"`
	Add    []string `json:"add"`
	Change []string `json:"change"`
	Remove []string `json:"remove"`
}

type retroUndoArgs struct {
	Agent string `json:"agent"`
	Note  string `json:"note"`
}

type retroReply struct {
	Run   string `json:"run"`
	Card  string `json:"card"`
	Agent string `json:"agent,omitempty"`
}

type retroApplyReply struct {
	Changed int         `json:"changed"`
	Entry   Entry       `json:"entry"`
	Agents  []agentView `json:"agents"`
	Refused []string    `json:"refused,omitempty"`
}

type memoryReply struct {
	Agent agentView `json:"agent"`
	Note  Note      `json:"note,omitempty"`
}

func memoryNoteCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args memoryNoteArgs) (any, error) {
	ws := cmd.WorkspaceID
	user := isUser(cmd)
	run := ""
	if !user {
		agent, r, ok := a.callerAgent(ctx, ws, cmd)
		if !ok || agent != args.Agent || args.Note != "" || args.Remove {
			return nil, errUserOnlyMemory
		}
		run = r
	}
	text := strings.TrimSpace(args.Text)
	if !args.Remove && (text == "" || len([]rune(text)) > maxNoteChars) {
		return nil, errNoteText
	}
	now := a.now()
	var note Note
	_, _, err := a.changeNotes(ctx, ws, []string{args.Agent}, "", func(nb map[string][]Note) (string, error) {
		notes := nb[args.Agent]
		switch {
		case args.Note == "" && !args.Remove:
			notes, ok := makeRoom(notes)
			if !ok {
				return "", errMemoryFull
			}
			source := sourceUser
			if !user {
				source = sourceSelf
			}
			note = Note{ID: id.New("fn"), Text: text, Source: source, Run: run, At: now}
			nb[args.Agent] = append(notes, note)
			return "", nil
		case args.Note == "":
			return "", errNoteNotFound
		}
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == args.Note })
		if i < 0 {
			return "", errNoteNotFound
		}
		if args.Remove {
			nb[args.Agent] = slices.Delete(notes, i, i+1)
			return "", nil
		}
		notes[i] = Note{ID: args.Note, Text: text, Source: sourceUser, At: now}
		note = notes[i]
		return "", nil
	})
	if err != nil {
		return nil, err
	}
	ag, _ := a.store.agent(ws, args.Agent)
	return memoryReply{Agent: a.viewAgent(ag), Note: note}, nil
}

func retroCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args retroArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyRetro
	}
	ws := cmd.WorkspaceID
	if args.Agent == "" && args.Card == "" {
		return nil, errRetroTarget
	}
	var ag *Agent
	if args.Agent != "" {
		found, ok := a.store.agent(ws, args.Agent)
		if !ok {
			return nil, errAgentNotFound
		}
		ag = &found
	}
	cardID := args.Card
	if cardID == "" {
		last, ok := a.lastCardOf(ws, agentAddress(ag.ID))
		if !ok {
			return nil, errNoCardOfAgent
		}
		cardID = last
	}
	c, ok := a.store.card(ws, cardID)
	if !ok {
		return nil, errCardNotFound
	}
	if err := a.still(ctx, ws, c.Board); err != nil {
		return nil, err
	}
	rec := a.newRetro(c, ag, false)
	if _, err := a.store.addRetro(ctx, ws, rec, false); err != nil {
		return nil, err
	}
	a.poke(ws)
	return retroReply{Run: rec.Run, Card: c.ID, Agent: rec.Agent}, nil
}

func (a *app) startTeamRetro(ctx context.Context, ws string, c Card) error {
	if err := a.still(ctx, ws, c.Board); err != nil {
		return err
	}
	added, err := a.store.addRetro(ctx, ws, a.newRetro(c, nil, true), true)
	if err != nil {
		return err
	}
	if added {
		a.poke(ws)
	}
	return nil
}

func (a *app) teamRetroLater(ws string, c Card) {
	pl := a.pl
	if pl == nil || pl.bg.Err() != nil {
		return
	}
	pl.wg.Add(1)
	go func() {
		defer pl.wg.Done()
		ctx, cancel := context.WithTimeout(pl.bg, writeTimeout)
		defer cancel()
		if err := a.startTeamRetro(ctx, ws, c); err != nil && pl.bg.Err() == nil {
			fmt.Fprintf(os.Stderr, "factory: start the retro of card %s: %v\n", c.ID, err)
		}
	}()
}

func (a *app) newRetro(c Card, ag *Agent, auto bool) Retro {
	rec := Retro{Run: id.New("fs"), Card: c.ID, Number: c.Number, Auto: auto, At: a.now()}
	if ag == nil {
		rec.Team, rec.By = true, Address(addrModel+":"+defaultRuntime)
		return rec
	}
	rec.Agent, rec.By = ag.ID, agentAddress(ag.ID)
	return rec
}

func (a *app) startRetroRun(ctx context.Context, ws string, rec Retro) error {
	if cur, ok := a.store.retro(ws, rec.Run); !ok || cur.Started || cur.Done {
		return nil
	}
	c, ok := a.store.card(ws, rec.Card)
	if !ok {
		return errCardNotFound
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	for _, p := range append([]Card{c}, a.store.partsOf(ws, c.ID)...) {
		if err := a.tl.load(ctx, ws, p.ID); err != nil {
			return err
		}
	}
	start := StepStart{
		Workspace: ws,
		Card:      c.ID,
		Ref:       cardRef(c, b, Step{ID: retroStep, Title: "Retro"}),
		Step:      retroStep,
		Kind:      retroKind,
		Size:      retroSize,
		Base:      startBase(c, b),
		Repo:      b.Repo,
		Run:       rec.Run,
		Runtime:   defaultRuntime,
	}
	var owners []Agent
	if rec.Team {
		owners = a.store.agents(ws)
	} else if ag, ok := a.store.agent(ws, rec.Agent); ok {
		owners = []Agent{ag}
		start.Runtime, start.Model, start.Effort = cmp.Or(ag.Runtime, defaultRuntime), ag.Model, ag.Effort
	}
	shownAt := a.now()
	notes, err := a.fetchNotes(ctx, ws, agentIDs(owners), "")
	if err != nil {
		return err
	}
	shown := owners
	if rec.Team {
		shown = a.workedOn(ws, c)
	}
	start.Prompt = retroPrompt(rec, c, owners, shown, notes.Notes, a.tl.list(ws, c.ID, 0, retroEntries), a.retroParts(ws, c))
	if start.Base != "" {
		place, err := a.openBase(ctx, ws, c, b)
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: the retro of card #%d runs in the main checkout: %v\n", c.Number, err)
		}
		start.Worktree = place.Path
	}
	if err := a.still(ctx, ws, b.ID); err != nil {
		return err
	}
	if _, err := a.store.updateRetro(ctx, ws, rec.Run, func(r *Retro) {
		if r.ShownAt.IsZero() {
			r.Shown, r.ShownAt = agentIDs(shown), shownAt
		}
	}); err != nil {
		return err
	}
	if _, err := a.exec.StartStep(ctx, start); err != nil {
		return err
	}
	_, err = a.store.updateRetro(ctx, ws, rec.Run, func(r *Retro) { r.Started = true })
	return err
}

func (a *app) giveUpRetro(ws, run string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(a.pl.bg), commandTimeout)
	defer cancel()
	if _, err := a.store.updateRetro(ctx, ws, run, func(r *Retro) { r.Done = true }); err != nil {
		fmt.Fprintf(os.Stderr, "factory: close retro %s: %v\n", run, err)
	}
}

func (a *app) retroEnded(ctx context.Context, ev ExecEvent) {
	rec, ok := a.store.retro(ev.Workspace, ev.Run)
	if !ok || rec.Done {
		return
	}
	if _, err := a.store.updateRetro(ctx, ev.Workspace, ev.Run, func(r *Retro) { r.Done = true }); err != nil {
		fmt.Fprintf(os.Stderr, "factory: close retro %s: %v\n", ev.Run, err)
		return
	}
	a.poke(ev.Workspace)
	if rec.Applied {
		return
	}
	c, ok := a.store.card(ev.Workspace, rec.Card)
	if !ok {
		return
	}
	entry := Entry{Kind: entryMark, By: rec.By, Step: retroStep, Run: ev.Run, Text: markRetroNoChange}
	if _, err := a.record(ctx, ev.Workspace, c, []Entry{entry}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: mark retro %s: %v\n", ev.Run, err)
	}
}

func retroApplyCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args retroApplyArgs) (any, error) {
	if len(args.Add) > retroOps || len(args.Change) > retroOps || len(args.Remove) > retroOps {
		return nil, errRetroOps
	}
	ws := cmd.WorkspaceID
	run, ok := a.runOfCaller(ctx, cmd)
	if !ok {
		return nil, errNotRetroRun
	}
	rec, ok := a.store.retro(ws, run)
	if !ok {
		return nil, errNotRetroRun
	}
	switch {
	case rec.Applied:
		return nil, errRetroApplied
	case args.Card != rec.Card, args.Agent != "" && args.Agent != rec.Agent, args.Team && !rec.Team:
		return nil, errRetroMismatch
	}
	ops, err := a.parseOps(ws, rec, args)
	if err != nil {
		return nil, err
	}
	c, ok := a.store.card(ws, rec.Card)
	if !ok {
		return nil, errCardNotFound
	}
	now := a.now()
	var res applied
	reply, again, err := a.changeNotes(ctx, ws, agentIDs(ops.agents), run, func(nb map[string][]Note) (string, error) {
		owners := ops.owners(nb)
		if !rec.Team && slices.ContainsFunc(owners, func(owner string) bool { return owner != rec.Agent }) {
			return "", errRetroMismatch
		}
		var err error
		if res, err = ops.apply(nb, rec, now); err != nil {
			return "", err
		}
		res.Owners = owners
		raw, err := json.Marshal(res)
		return string(raw), err
	})
	if err != nil {
		return nil, err
	}
	if again {
		if err := json.Unmarshal([]byte(reply.Meta), &res); err != nil {
			return nil, err
		}
	}
	if _, err := a.store.mutateAgents(ctx, ws, nil, run, func(_ map[string]*Agent, r *Retro) error {
		if r.Applied {
			return errRetroApplied
		}
		r.Applied, r.Done, r.Changed = true, true, res.count()
		return nil
	}); err != nil {
		return nil, err
	}
	var agents []Agent
	for _, ag := range ops.agents {
		if slices.Contains(res.Owners, ag.ID) {
			agents = append(agents, ag)
		}
	}
	entry := Entry{Kind: entryRetro, By: rec.By, Step: retroStep, Run: run, Text: res.summary(agents), Why: res.why()}
	a.poke(ws)
	stored, err := a.record(ctx, ws, c, []Entry{entry})
	if err != nil {
		return nil, err
	}
	return retroApplyReply{Changed: res.count(), Entry: stored[0], Agents: a.viewAgents(agents), Refused: res.Refused}, nil
}

func retroUndoCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args retroUndoArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyUndo
	}
	var note Note
	_, _, err := a.changeNotes(ctx, cmd.WorkspaceID, []string{args.Agent}, "", func(nb map[string][]Note) (string, error) {
		notes := nb[args.Agent]
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == args.Note })
		if i < 0 {
			return "", errNoteNotFound
		}
		n := notes[i]
		switch {
		case n.New:
			nb[args.Agent] = slices.Delete(notes, i, i+1)
		case n.Prev != "":
			notes[i] = Note{ID: n.ID, Text: n.Prev, Source: n.PrevSource, Run: n.PrevRun, At: n.At}
			note = notes[i]
		default:
			return "", errNoteNotUndoable
		}
		return "", nil
	})
	if err != nil {
		return nil, err
	}
	ag, _ := a.store.agent(cmd.WorkspaceID, args.Agent)
	return memoryReply{Agent: a.viewAgent(ag), Note: note}, nil
}

type retroOpsList struct {
	adds    []retroAdd
	changes []retroChange
	removes []string
	agents  []Agent
}

type retroAdd struct {
	agent string
	text  string
}

type retroChange struct {
	note string
	text string
}

type applied struct {
	Added    map[string]int `json:"added"`
	Changed  int            `json:"changed"`
	Removed  []string       `json:"removed"`
	NewTotal int            `json:"newTotal"`
	Owners   []string       `json:"owners"`
	Refused  []string       `json:"refused,omitempty"`
	Dropped  int            `json:"dropped,omitempty"`
}

func (a *app) parseOps(ws string, rec Retro, args retroApplyArgs) (retroOpsList, error) {
	ops := retroOpsList{agents: a.store.agents(ws)}
	for _, item := range args.Add {
		target, text := rec.Agent, item
		if rec.Team {
			ref, rest, ok := strings.Cut(item, "|")
			if !ok {
				return ops, fmt.Errorf(`invalid_params: in a team retro write each add as "<agent id or name>|<text>"`)
			}
			ag, ok := ops.find(ref)
			if !ok {
				return ops, fmt.Errorf("invalid_params: no agent %q", ref)
			}
			target, text = ag.ID, rest
		}
		if text = strings.TrimSpace(text); text == "" || len([]rune(text)) > maxNoteChars {
			return ops, errNoteText
		}
		ops.adds = append(ops.adds, retroAdd{agent: target, text: text})
	}
	for _, item := range args.Change {
		note, text, ok := strings.Cut(item, "|")
		if !ok {
			return ops, errPairText
		}
		if text = strings.TrimSpace(text); text == "" || len([]rune(text)) > maxNoteChars {
			return ops, errNoteText
		}
		ops.changes = append(ops.changes, retroChange{note: strings.TrimSpace(note), text: text})
	}
	for _, note := range args.Remove {
		ops.removes = append(ops.removes, strings.TrimSpace(note))
	}
	return ops, nil
}

func (o retroOpsList) find(ref string) (Agent, bool) {
	i := slices.IndexFunc(o.agents, func(ag Agent) bool { return ag.ID == ref || strings.EqualFold(ag.Name, ref) })
	if i < 0 {
		return Agent{}, false
	}
	return o.agents[i], true
}

func (o retroOpsList) owners(nb map[string][]Note) []string {
	var ids []string
	for _, add := range o.adds {
		ids = append(ids, add.agent)
	}
	for _, note := range o.notes() {
		for agent, notes := range nb {
			if slices.ContainsFunc(notes, func(n Note) bool { return n.ID == note }) {
				ids = append(ids, agent)
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (o retroOpsList) notes() []string {
	notes := slices.Clone(o.removes)
	for _, ch := range o.changes {
		notes = append(notes, ch.note)
	}
	return notes
}

func (o retroOpsList) apply(nb map[string][]Note, rec Retro, now time.Time) (applied, error) {
	res := applied{Added: map[string]int{}}
	before := map[string]int{}
	for agent, notes := range nb {
		before[agent] = lessonChars(notes)
	}
	source := "retro #" + strconv.Itoa(rec.Number)
	owner := func(note string) (string, int, bool) {
		for agent, notes := range nb {
			if i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == note }); i >= 0 {
				return agent, i, true
			}
		}
		return "", 0, false
	}
	var kept []string
	for _, note := range o.notes() {
		if agent, i, ok := owner(note); ok && nb[agent][i].Source == sourceUser {
			kept = append(kept, note)
		}
	}
	if len(kept) > 0 {
		return res, fmt.Errorf("%w: %s", errUserNote, strings.Join(kept, ", "))
	}
	for _, ch := range o.changes {
		agent, i, ok := owner(ch.note)
		if !ok {
			return res, fmt.Errorf("%w: %s", errNoteNotFound, ch.note)
		}
		old := nb[agent][i]
		if old.Text == ch.text {
			continue
		}
		nb[agent][i] = Note{ID: old.ID, Text: ch.text, Source: source, Run: rec.Run, At: now, New: old.New, Prev: old.Text, PrevSource: old.Source, PrevRun: old.Run}
		res.Changed++
	}
	for _, note := range o.removes {
		agent, i, ok := owner(note)
		if !ok {
			return res, fmt.Errorf("%w: %s", errNoteNotFound, note)
		}
		res.Removed = append(res.Removed, nb[agent][i].Text)
		nb[agent] = slices.Delete(nb[agent], i, i+1)
	}
	for _, add := range o.adds {
		if slices.ContainsFunc(nb[add.agent], func(n Note) bool { return strings.EqualFold(n.Text, add.text) }) {
			continue
		}
		notes, ok := makeRoom(nb[add.agent])
		if !ok {
			ag, _ := o.find(add.agent)
			res.Refused = append(res.Refused, ag.Name+": "+add.text)
			continue
		}
		res.Dropped += len(nb[add.agent]) - len(notes)
		nb[add.agent] = append(notes, Note{ID: id.New("fn"), Text: add.text, Source: source, Run: rec.Run, At: now, New: true})
		res.Added[add.agent]++
		res.NewTotal++
	}
	for _, agent := range rec.Shown {
		if now := lessonChars(nb[agent]); now > memoryChars && now > before[agent] {
			ag, _ := o.find(agent)
			return res, fmt.Errorf("%w (%s: from %d to %d characters, the limit is %d)", errLessonsGrow, ag.Name, before[agent], now, memoryChars)
		}
	}
	for _, agent := range rec.Shown {
		kept := dropReadNotes(nb[agent], rec.ShownAt, retroDrops-res.Dropped)
		res.Dropped += len(nb[agent]) - len(kept)
		nb[agent] = kept
	}
	return res, nil
}

func makeRoom(notes []Note) ([]Note, bool) {
	for len(notes) >= maxMemory {
		oldest := -1
		for i, n := range notes {
			if n.Source == sourceSelf && (oldest < 0 || n.At.Before(notes[oldest].At)) {
				oldest = i
			}
		}
		if oldest < 0 {
			return notes, false
		}
		notes = slices.Delete(notes, oldest, oldest+1)
	}
	return notes, true
}

func dropReadNotes(notes []Note, read time.Time, most int) []Note {
	carried := memoryTail(notes)
	return slices.DeleteFunc(slices.Clone(notes), func(n Note) bool {
		if most <= 0 || n.Source != sourceSelf || !n.At.Before(read) || slices.ContainsFunc(carried, func(c Note) bool { return c.ID == n.ID }) {
			return false
		}
		most--
		return true
	})
}

func lessonChars(notes []Note) int {
	chars := 0
	for _, n := range notes {
		if n.Source != sourceSelf {
			chars += len([]rune(n.Text))
		}
	}
	return chars
}

func agentIDs(agents []Agent) []string {
	ids := make([]string, 0, len(agents))
	for _, ag := range agents {
		ids = append(ids, ag.ID)
	}
	return ids
}

func (r applied) count() int {
	return r.Changed + len(r.Removed) + r.NewTotal
}

func (r applied) summary(agents []Agent) string {
	parts := []string{"no changes"}
	if r.count() > 0 {
		parts[0] = "changed " + strconv.Itoa(r.count()) + " notes"
	}
	for _, ag := range agents {
		if n := r.Added[ag.ID]; n > 0 {
			role := ag.Name
			if len(ag.Roles) > 0 {
				role = ag.Roles[0]
			}
			parts = append(parts, role+" "+strconv.Itoa(n)+" new")
		}
	}
	if r.Dropped > 0 {
		parts = append(parts, strconv.Itoa(r.Dropped)+" old own notes dropped")
	}
	return strings.Join(parts, " · ")
}

func (r applied) why() string {
	var parts []string
	if len(r.Removed) > 0 {
		parts = append(parts, "removed: "+strings.Join(r.Removed, "; "))
	}
	if len(r.Refused) > 0 {
		parts = append(parts, "not added, the memory is full: "+strings.Join(r.Refused, "; "))
	}
	return strings.Join(parts, " · ")
}

func (a *app) postRetros(ctx context.Context, ws string) {
	for _, r := range a.store.retroList(ws) {
		if !r.unposted() {
			continue
		}
		if _, ok := a.cardAction(ctx, ws, r.Card); !ok {
			continue
		}
		a.launchAsync(ws, "retro-post/"+r.Run, func(ctx context.Context) error {
			return a.postRetro(ctx, ws, r.Run)
		}, func(error, int) {})
	}
}

func (r Retro) unposted() bool {
	return !r.Auto && r.Done && !r.Posted && r.Changed > 0
}

func (a *app) postRetro(ctx context.Context, ws, run string) error {
	retros := a.store.retroList(ws)
	i := slices.IndexFunc(retros, func(r Retro) bool { return r.Run == run && r.unposted() })
	if i < 0 {
		return nil
	}
	c, ok := a.store.card(ws, retros[i].Card)
	if !ok {
		return nil
	}
	postCtx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()
	req := contract.Notification{
		WorkspaceID: ws,
		Title:       notifyTitle,
		Kind:        notifyKind,
		Message:     retroMessage(c, retros[i].Changed),
		Open:        &contract.NotificationOpen{Section: factorySection, Page: cardPage(c.ID)},
	}
	if err := a.host.Call(postCtx, notifyPostMethod, req, nil); err != nil {
		return fmt.Errorf("notify: %w", err)
	}
	_, err := a.store.updateRetro(ctx, ws, run, func(r *Retro) { r.Posted = true })
	return err
}

func retroMessage(c Card, n int) string {
	notes := "notes"
	if n == 1 {
		notes = "note"
	}
	return fmt.Sprintf("Nothing to do: the agents updated %d memory %s after card %s", n, notes, cardTitle(c))
}

func (a *app) transcriptActionFor(run string, phone bool) (sdui.Action, string) {
	link, ok := a.exec.TranscriptLink(run)
	switch {
	case !ok:
		return sdui.Action{}, transcriptGone
	case phone:
		return link.Phone, ""
	}
	return link.Mac, ""
}

func (a *app) workedOn(ws string, c Card) []Agent {
	seen := map[Address]bool{}
	for _, c := range append([]Card{c}, a.store.partsOf(ws, c.ID)...) {
		if cl, ok := a.store.claim(ws, c.ID); ok {
			seen[cl.Agent] = true
		}
		for _, p := range a.store.pastRuns(ws, c.ID) {
			seen[p.Agent] = true
		}
		for _, e := range a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)) {
			seen[e.By] = true
		}
	}
	var out []Agent
	for _, ag := range a.store.agents(ws) {
		if seen[agentAddress(ag.ID)] {
			out = append(out, ag)
		}
	}
	return out
}

func (a *app) lastCardOf(ws string, agent Address) (string, bool) {
	var best Card
	for _, c := range a.store.cardsAll(ws) {
		worked := slices.ContainsFunc(a.store.pastRuns(ws, c.ID), func(p pastRun) bool { return p.Agent == agent })
		if cl, ok := a.store.claim(ws, c.ID); ok && cl.Agent == agent {
			worked = true
		}
		if worked && (best.ID == "" || c.Updated.After(best.Updated)) {
			best = c
		}
	}
	if parent, part := a.parentOf(ws, best); part {
		return parent.ID, true
	}
	return best.ID, best.ID != ""
}

func (a *app) callerAgent(ctx context.Context, ws string, cmd pluginsdk.CommandRun) (string, string, bool) {
	run, ok := a.runOfCaller(ctx, cmd)
	if !ok {
		return "", "", false
	}
	by, ok := a.store.agentOfRun(ws, run)
	if !ok {
		return "", "", false
	}
	_, ref, err := ParseAddress(string(by))
	return ref, run, err == nil
}

func retroPrompt(rec Retro, c Card, owners, shown []Agent, notes map[string][]Note, thread []Entry, parts string) string {
	var p strings.Builder
	line := func(format string, args ...any) {
		fmt.Fprintf(&p, format, args...)
		p.WriteByte('\n')
	}
	line("%s", promptBlock)
	if rec.Team {
		line("You run a retro for the team on card #%d: %s. The card is done or its work is over.", c.Number, c.Title)
		if len(shown) > 0 {
			line("Agents that worked on it: %s.", agentNames(shown))
		}
	} else {
		line("You run a retro for agent %s on card #%d: %s.", rec.Agent, c.Number, c.Title)
	}
	line("Read the card's history and the verdicts. Find what worked, what the user or a decider corrected, and decisions worth keeping.")
	line("Write a lesson in three parts: when it applies, what to do, and what it is based on (the card and what happened). One lesson is one rule, %d characters at most.", maxNoteChars)
	if rec.Team {
		line("This is the one retro for the whole team. Look at the card from the side of each agent that worked on it: what its role did well, missed or had to redo. Write each lesson once, to the agent that can act on it first; give a second agent a note on the same event only when its role must do something else.")
		line("When the card came back to an earlier step because its route was chosen wrong (something was missing, or a step had nothing to do), write the lesson to the agent that chose the route: the sign on the card that shows it, and the right route.")
	}
	line("A step prompt carries %d characters of an agent's memory: first the notes of the user, then the lessons of retros, then the agent's own notes, the newest first in each group. So keep the lessons few and true:", memoryChars)
	line("- When a lesson already says nearly the same, change it instead of adding one.")
	if rec.Team {
		line("- Merge similar lessons in the memory of each agent whose notes are listed below: change one so that it says it all, and remove the others. Never merge across two agents.")
	} else {
		line("- Merge similar lessons: change one so that it says it all, and remove the others.")
	}
	line("- Remove a lesson that is wrong or out of date.")
	line("- When an agent's lessons are over %d characters, or your call would bring them over, and your call changes that memory, the call must leave it with fewer characters of lessons than it has now: remove more text than you write, in changes and adds together. A call that makes them grow is refused and writes nothing. Do not rewrite a lesson only to give it the three parts. A lesson of 300 to 500 characters is enough.", memoryChars)
	line("- When an own note of an agent is useful on later cards, make it a lesson: change it to the three parts. An own note is not a lesson until you change it. An own note below that has no room in a step prompt goes away after this retro.")
	line("- Change and remove only notes listed below.")
	line("- Do not change or remove a note marked (from the user). Change or remove the lessons that repeat it.")
	line("The history below can be cut at its start: read the rest with factory_card {card: %q}.", c.ID)
	line("")
	line("## Card #%d: %s", c.Number, c.Title)
	if c.Text != "" {
		line("%s", clip(c.Text, threadChars))
	}
	line("")
	if parts != "" {
		line("%s", parts)
	}
	line("## History (oldest first)")
	var total int
	var lines []string
	for i := len(thread) - 1; i >= 0; i-- {
		text := entryLine(thread[i])
		if total += len([]rune(text)); total > retroChars {
			break
		}
		lines = append(lines, text)
	}
	slices.Reverse(lines)
	for _, text := range lines {
		line("- %s", text)
	}
	for _, ag := range shown {
		line("")
		line("## Memory of %s (%s), id %s", ag.Name, strings.Join(ag.Roles, ", "), ag.ID)
		p.WriteString(retroMemory(notes[ag.ID]))
	}
	others := slices.DeleteFunc(slices.Clone(owners), func(ag Agent) bool {
		return slices.ContainsFunc(shown, func(s Agent) bool { return s.ID == ag.ID })
	})
	if len(others) > 0 {
		line("")
		line("## The other agents")
		line("They did not work on the card, so their notes are not here: you can only add a lesson to them.")
	}
	for _, ag := range others {
		lessons := 0
		for _, n := range notes[ag.ID] {
			if n.Source != sourceSelf {
				lessons++
			}
		}
		line("- %s (%s), id %s, %s", ag.Name, strings.Join(ag.Roles, ", "), ag.ID, countNoun(lessons, "lesson"))
	}
	line("")
	if rec.Team {
		line("Finish with factory_retro_apply {card: %q, team: true, add: [\"<agent id or name>|<text>\"], change: [\"<note id>|<new text>\"], remove: [\"<note id>\"]}.", c.ID)
	} else {
		line("Finish with factory_retro_apply {card: %q, agent: %q, add: [\"<text>\"], change: [\"<note id>|<new text>\"], remove: [\"<note id>\"]}.", c.ID, rec.Agent)
	}
	line("Call it once, with at most %d items in each list. The changes apply at once and the user can undo each one. Leave a list out when it has nothing. Ask the user nothing: the card is done, so a question of this run does not reach them.", retroOps)
	return p.String()
}

func retroMemory(notes []Note) string {
	if len(notes) == 0 {
		return "(no notes)\n"
	}
	var p strings.Builder
	ranked, carried := rankNotes(notes), len(memoryTail(notes))
	lessons, chars := 0, 0
	for _, n := range ranked {
		if n.Source != sourceSelf {
			lessons++
			chars += len([]rune(n.Text))
		}
	}
	over := ""
	if carried < lessons {
		over = fmt.Sprintf(", over the %d of a step prompt", memoryChars)
	}
	fmt.Fprintf(&p, "Lessons (%d, %d characters%s):\n", lessons, chars, over)
	for i, n := range ranked {
		if i == lessons {
			fmt.Fprintf(&p, "Own notes of the agent (%d):\n", len(ranked)-lessons)
		}
		if i == carried && i < lessons {
			p.WriteString("The step prompt does not carry the notes below this line.\n")
		}
		mark := ""
		if n.Source == sourceUser {
			mark = "(from the user) "
		}
		fmt.Fprintf(&p, "- %s: %s%s\n", n.ID, mark, strings.ReplaceAll(n.Text, "\n", "\n  "))
	}
	return p.String()
}

func agentNames(agents []Agent) string {
	names := make([]string, 0, len(agents))
	for _, ag := range agents {
		names = append(names, fmt.Sprintf("%s (%s)", ag.Name, strings.Join(ag.Roles, ", ")))
	}
	return strings.Join(names, ", ")
}

func (s *store) retro(ws, run string) (Retro, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return Retro{}, false
	}
	r, ok := st.retros[run]
	return r, ok
}

func (s *store) retroList(ws string) []Retro {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]Retro, 0, len(st.retros))
	for _, r := range st.retros {
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y Retro) int { return cmp.Or(x.At.Compare(y.At), strings.Compare(x.Run, y.Run)) })
	return out
}

func (s *store) addRetro(ctx context.Context, ws string, rec Retro, once bool) (bool, error) {
	if err := s.ensure(ctx, ws); err != nil {
		return false, err
	}
	defer s.lock(ws)()
	if once && slices.ContainsFunc(s.retroList(ws), func(r Retro) bool { return r.Card == rec.Card && r.Auto }) {
		return false, nil
	}
	if err := s.h.StorageSet(ctx, retroKey(ws, rec.Run), rec); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].retros[rec.Run] = rec
	return true, nil
}

func (s *store) updateRetro(ctx context.Context, ws, run string, fn func(*Retro)) (Retro, error) {
	if err := s.ensure(ctx, ws); err != nil {
		return Retro{}, err
	}
	defer s.lock(ws)()
	r, ok := s.retro(ws, run)
	if !ok {
		return Retro{}, errNotRetroRun
	}
	fn(&r)
	if err := s.h.StorageSet(ctx, retroKey(ws, run), r); err != nil {
		return Retro{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].retros[run] = r
	return r, nil
}

func (s *store) mutateAgents(ctx context.Context, ws string, ids []string, retroRun string, fn func(map[string]*Agent, *Retro) error) ([]Agent, error) {
	if err := s.ensure(ctx, ws); err != nil {
		return nil, err
	}
	defer s.lock(ws)()
	old := make(map[string]Agent, len(ids))
	work := make(map[string]*Agent, len(ids))
	for _, agentID := range ids {
		ag, ok := s.agent(ws, agentID)
		if !ok {
			return nil, errAgentNotFound
		}
		old[agentID] = ag
		next := ag.clone()
		work[agentID] = &next
	}
	var rec *Retro
	var oldRec Retro
	if retroRun != "" {
		r, ok := s.retro(ws, retroRun)
		if !ok {
			return nil, errNotRetroRun
		}
		oldRec, rec = r, &r
	}
	if err := fn(work, rec); err != nil {
		return nil, err
	}
	restore := func(written []string) {
		for _, agentID := range written {
			_ = s.h.StorageSet(ctx, agentKey(ws, agentID), old[agentID])
		}
	}
	var written []string
	for _, agentID := range ids {
		if err := s.h.StorageSet(ctx, agentKey(ws, agentID), work[agentID]); err != nil {
			restore(written)
			return nil, err
		}
		written = append(written, agentID)
	}
	if rec != nil {
		if err := s.h.StorageSet(ctx, retroKey(ws, retroRun), *rec); err != nil {
			restore(written)
			_ = s.h.StorageSet(ctx, retroKey(ws, retroRun), oldRec)
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Agent, 0, len(ids))
	for _, agentID := range ids {
		s.state[ws].agents[agentID] = work[agentID].clone()
		out = append(out, work[agentID].clone())
	}
	if rec != nil {
		s.state[ws].retros[retroRun] = *rec
	}
	s.touched(ws, "", "")
	return out, nil
}

func (s *store) agentOfRun(ws, run string) (Address, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return "", false
	}
	for _, cl := range st.claims {
		if cl.Run == run {
			return cl.Agent, true
		}
	}
	for _, runs := range st.past {
		for _, p := range runs {
			if p.Run == run {
				return p.Agent, true
			}
		}
	}
	if r, ok := st.retros[run]; ok && r.Agent != "" {
		return agentAddress(r.Agent), true
	}
	return "", false
}

func retroKey(ws, run string) string {
	return "retro/" + ws + "/" + run
}

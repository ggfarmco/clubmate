package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	analystRole    = "analyst"
	maxAttachments = 20
	backlogTimeout = 5 * time.Second
	writerNew      = "new"
	handoffOff     = "off"
	writerTitle    = "Board writer · "
	newBoardTitle  = "new board"
)

var (
	attachmentKinds = []string{"spec", "prototype", "image", "doc"}

	errUserOnlyIdea    = errors.New("only the user brings an idea")
	errIdeaText        = fmt.Errorf("invalid_params: text must be 1 to %d characters", maxText)
	errTalkText        = fmt.Errorf("invalid_params: text must be at most %d characters", maxText)
	errNoBoard         = errors.New("there is no board yet: make one first")
	errNoAnalyst       = errors.New("no agent fills the Analyst role of this board: add one on the team page")
	errNotAnalyst      = errors.New("only the card's Analyst run writes the card, while it is a draft or on its analyst step")
	errMoveDraftOnly   = errors.New("invalid_params: board moves only a draft card")
	errAcceptLong      = fmt.Errorf("invalid_params: acceptWhen is longer than %d characters", maxText)
	errAttachments     = fmt.Errorf("invalid_params: attachments must be at most %d strings kind|path|title, kind spec, prototype, image or doc, a path of 1 to %d characters without ..", maxAttachments, maxPagePath)
	errUserOnlyTalk    = errors.New("only the user talks a board through")
	errUserOnlyBacklog = errors.New("only the user sends a backlog task to a board")
	errTaskNumber      = errors.New("invalid_params: task must be a backlog task number")
)

type ideaArgs struct {
	Text  string `json:"text"`
	Board string `json:"board"`
	Talk  bool   `json:"talk"`
	Base  string `json:"base"`
}

type cardWriteArgs struct {
	Card        string    `json:"card"`
	Title       *string   `json:"title"`
	Text        *string   `json:"text"`
	AcceptWhen  *string   `json:"acceptWhen"`
	Conditions  *[]string `json:"conditions"`
	Board       string    `json:"board"`
	Attachments *[]string `json:"attachments"`
	Base        *string   `json:"base"`
	// Why is needed when base is the shared branch of an open epic: the card then joins it.
	Why string `json:"why"`
}

type cardWriteReply struct {
	Card
	LandsIn *landsInReply `json:"landsIn,omitempty"`
}

type boardTalkArgs struct {
	Board string `json:"board"`
	Text  string `json:"text"`
}

type boardTalkReply struct {
	Run     string `json:"run"`
	Started bool   `json:"started"`
}

type fromBacklogArgs struct {
	Task  int    `json:"task"`
	Board string `json:"board"`
}

type backlogTask struct {
	backlogapi.Source
	Status    string `json:"status"`
	ClaimedBy string `json:"claimedBy"`
	OnBoard   struct {
		Card string `json:"card"`
	} `json:"board"`
}

type placedCard struct {
	Card
	Placed backlogapi.Card `json:"placed"`
}

type writerRecord struct {
	Run   string    `json:"run"`
	Board string    `json:"board,omitempty"`
	At    time.Time `json:"at"`
	Ended bool      `json:"ended,omitempty"`
}

func ideaCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args ideaArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyIdea
	}
	text := strings.TrimSpace(args.Text)
	if text == "" || len([]rune(args.Text)) > maxText {
		return nil, errIdeaText
	}
	ws := cmd.WorkspaceID
	b, err := a.ideaBoard(ws, args.Board)
	if err != nil {
		return nil, err
	}
	made := madeBy(cardIDPrefix, cmd)
	if c, ok := a.store.card(ws, made); ok {
		return a.ideaMade(ctx, ws, b, c)
	}
	base := strings.TrimSpace(args.Base)
	title := clip(strings.TrimSpace(strings.SplitN(text, "\n", 2)[0]), maxTitle)
	if join := (cardAddArgs{Board: b.ID, Title: title, Text: text, Base: base, talk: args.Talk}); a.store.joins(ws, &join) {
		return a.joinEpic(ctx, cmd, join)
	}
	if err := a.checkBase(ctx, ws, b.Repo, base, b.Ends == endsPR); err != nil {
		return nil, err
	}
	c := Card{
		ID:           made,
		Board:        b.ID,
		Title:        title,
		Text:         text,
		Base:         base,
		Step:         b.Steps[0].ID,
		State:        stateQueued,
		Requester:    actorOf(ctx),
		BroughtBy:    actorOf(ctx),
		BoardVersion: b.Version,
		Since:        a.now(),
	}
	if args.Talk {
		step := analystStep(b)
		role, ok := roleOf(b, step.Role)
		if !ok || len(a.fillers(ws, b, step, role)) == 0 {
			return nil, errNoAnalyst
		}
		c.Step, c.Draft = step.ID, true
		if err := mayWake(ctx, wakesAgent); err != nil {
			return nil, err
		}
	}
	if err := mayEnter(ctx, b, c.Step); err != nil {
		return nil, err
	}
	c, err = a.store.addCard(ctx, ws, c)
	if err != nil {
		return nil, err
	}
	return a.ideaMade(ctx, ws, b, c)
}

// ideaMade gives the draft of a talk to the Analyst. A repeat of the idea comes here with the card it made: a draft that somebody has is left alone.
func (a *app) ideaMade(ctx context.Context, ws string, b Board, c Card) (any, error) {
	if _, held := a.store.claim(ws, c.ID); c.Draft && !held && len(a.store.pastRuns(ws, c.ID)) == 0 {
		if _, err := a.take(ctx, ws, pullItem{Board: b, Card: c}, a.runtimeReader(ctx, ws), false); err != nil {
			return nil, err
		}
		c, _ = a.store.card(ws, c.ID)
	}
	return a.withColumn(ws, c), nil
}

// checked gives the title of the call, when its texts are not too long.
func (args cardWriteArgs) checked() (string, error) {
	title, err := args.title()
	switch {
	case err != nil:
		return "", err
	case args.Text != nil && len([]rune(*args.Text)) > maxText:
		return "", errTextLong
	case args.AcceptWhen != nil && len([]rune(*args.AcceptWhen)) > maxText:
		return "", errAcceptLong
	case len([]rune(args.Why)) > maxTitle*2:
		return "", errJoinWhyLong
	}
	return title, nil
}

func cardWriteCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardWriteArgs) (any, error) {
	title, err := args.checked()
	if err != nil {
		return nil, err
	}
	var conditions []string
	if args.Conditions != nil {
		if conditions, err = cleanNames(*args.Conditions, maxConditions, maxCondition); err != nil {
			return nil, errConditionArgs
		}
	}
	var attachments []Attachment
	if args.Attachments != nil {
		if attachments, err = parseAttachments(*args.Attachments); err != nil {
			return nil, err
		}
	}
	ws := cmd.WorkspaceID
	run, ok := a.runOfCaller(ctx, cmd)
	c, found := a.store.card(ws, args.Card)
	switch {
	case !found:
		return nil, errCardNotFound
	case !ok || !a.analystRun(ws, c, run):
		return nil, errNotAnalyst
	}
	var to Board
	if args.Board != "" && args.Board != c.Board {
		if !c.Draft {
			return nil, errMoveDraftOnly
		}
		if to, ok = a.store.board(ws, args.Board); !ok {
			return nil, errBoardNotFound
		}
		if len(to.Steps) == 0 {
			return nil, errNoSteps
		}
	}
	args.Base = trimmed(args.Base)
	if err := a.checkCardBase(ctx, ws, c.ID, to.ID, args.Base); err != nil {
		return nil, err
	}
	var branchMark string
	var by Address
	var held heldBack
	var joined []Entry
	c, err = a.store.mutateCard(ctx, ws, args.Card, func(c *Card) error {
		if !a.analystRun(ws, *c, run) {
			return errNotAnalyst
		}
		if args.Base != nil {
			b, ok := a.store.board(ws, cmp.Or(to.ID, c.Board))
			if !ok {
				return errBoardNotFound
			}
			var err error
			if branchMark, err = setBase(c, b, *args.Base); err != nil {
				return err
			}
			cl, _ := a.store.claim(ws, c.ID)
			by = cl.Agent
			if held, joined, err = a.comesIn(ctx, ws, c, a.store.joinsByBase(ws, *c, branchMark), joinAsk{By: by, Why: strings.TrimSpace(args.Why), Agent: true, Run: run}); err != nil {
				return draftsWay(err)
			}
		}
		if args.Title != nil {
			c.Title = title
		}
		if args.Text != nil {
			c.Text = *args.Text
		}
		if args.AcceptWhen != nil {
			c.AcceptWhen = strings.TrimSpace(*args.AcceptWhen)
		}
		if args.Conditions != nil {
			b, _ := a.store.board(ws, cmp.Or(to.ID, c.Board))
			c.Conditions = keepLabels(b.Risk, c.Conditions, conditions)
		}
		if args.Attachments != nil {
			c.Attachments = attachments
		}
		if to.ID == "" {
			return nil
		}
		step := analystStep(to)
		c.Board, c.Step, c.BoardVersion = to.ID, step.ID, to.Version
		cl, _ := a.store.claim(ws, c.ID)
		cl.Step = step.ID
		return a.store.setClaimLocked(ctx, ws, cl)
	})
	a.letGo(ctx, ws, held.stored(err))
	if err != nil {
		return nil, err
	}
	if branchMark != "" {
		if _, err := a.record(ctx, ws, c, append([]Entry{{Kind: entryMark, By: by, Step: c.Step, Text: branchMark, Run: run}}, joined...)); err != nil {
			return nil, err
		}
	}
	if to.ID != "" {
		a.recheck(ctx, ws)
	}
	reply := cardWriteReply{Card: a.withColumn(ws, c)}
	if args.Base != nil {
		b, _ := a.store.board(ws, c.Board)
		at := a.openLandsIn(ctx, ws, c, b)
		reply.LandsIn = &at
	}
	return reply, nil
}

func boardTalkCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args boardTalkArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyTalk
	}
	if len([]rune(args.Text)) > maxText {
		return nil, errTalkText
	}
	ws := cmd.WorkspaceID
	var b Board
	if args.Board != "" {
		var ok bool
		if b, ok = a.store.board(ws, args.Board); !ok {
			return nil, errBoardNotFound
		}
	}
	key := cmp.Or(b.ID, writerNew)
	rec, ok, err := a.writer(ctx, ws, key)
	if err != nil {
		return nil, err
	}
	if ok && !rec.Ended {
		if strings.TrimSpace(args.Text) == "" {
			return boardTalkReply{Run: rec.Run}, nil
		}
		if err := a.exec.Deliver(ctx, Delivery{Run: rec.Run, Text: args.Text, Wake: true}); err != nil {
			return nil, err
		}
		return boardTalkReply{Run: rec.Run}, nil
	}
	return a.startWriter(ctx, ws, key, b, args.Text)
}

func (a *app) startWriter(ctx context.Context, ws, key string, b Board, text string) (any, error) {
	runtime := ownRuntime(a.exec.Runtimes(ctx, ws, b.Repo), "")
	if runtime == "" {
		return nil, errRuntimesUnknown
	}
	rec := writerRecord{Run: id.New("fs"), Board: b.ID, At: a.now()}
	if err := a.store.h.StorageSet(ctx, writerKey(ws, key), rec); err != nil {
		return nil, err
	}
	_, err := a.exec.StartStep(ctx, StepStart{
		Workspace: ws,
		Title:     writerTitle + cmp.Or(b.Title, newBoardTitle),
		Kind:      kindOther,
		Size:      sizeOther,
		Prompt:    writerPrompt(b, text),
		Repo:      b.Repo,
		Base:      b.Base,
		Run:       rec.Run,
		Runtime:   runtime,
		Handoff:   handoffOff,
	})
	if err != nil {
		if derr := a.store.h.StorageDelete(ctx, writerKey(ws, key)); derr != nil {
			fmt.Fprintf(os.Stderr, "factory: drop the Board writer record %s: %v\n", key, derr)
		}
		return nil, err
	}
	return boardTalkReply{Run: rec.Run, Started: true}, nil
}

func cardFromBacklogCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args fromBacklogArgs) (any, error) {
	if !isUser(cmd) && (cmd.Via != viaBacklog || cmd.Caller != "" || cmd.Agent) {
		return nil, errUserOnlyBacklog
	}
	if args.Task <= 0 {
		return nil, errTaskNumber
	}
	ws := cmd.WorkspaceID
	if _, ok := a.store.board(ws, args.Board); !ok {
		return nil, errBoardNotFound
	}
	task, err := a.readTask(ctx, ws, args.Task)
	if err != nil {
		return nil, err
	}
	title := clip(strings.TrimSpace(task.Title), maxTitle)
	if title == "" {
		return nil, errTitleNeeded
	}
	text, attachments := cardContent(task)
	c, err := a.addBacklogCard(ctx, ws, args, task.OnBoard.Card != "", Card{Title: title, Text: text, Attachments: attachments})
	if err != nil {
		return nil, err
	}
	b, _ := a.store.board(ws, c.Board)
	return placedCard{Card: a.withColumn(ws, c), Placed: a.backlogCard(ws, b, c)}, nil
}

func (a *app) readTask(ctx context.Context, ws string, id int) (backlogTask, error) {
	ctx, cancel := context.WithTimeout(ctx, backlogTimeout)
	defer cancel()
	var task backlogTask
	if err := a.host.RunCommand(byRole(ctx, "read the task that becomes a card"), cmdid.BacklogGet, ws, map[string]int{"id": id}, &task); err != nil {
		return backlogTask{}, fmt.Errorf("read backlog task #%d: %w", id, err)
	}
	return task, nil
}

func (a *app) addBacklogCard(ctx context.Context, ws string, args fromBacklogArgs, onBoard bool, content Card) (Card, error) {
	if err := a.store.mayWrite(ctx, ws); err != nil {
		return Card{}, err
	}
	defer a.store.lock(ws)()
	b, ok := a.store.board(ws, args.Board)
	if !ok {
		return Card{}, errBoardNotFound
	}
	if len(b.Steps) == 0 {
		return Card{}, errNoSteps
	}
	if err := mayEnter(ctx, b, b.Steps[0].ID); err != nil {
		return Card{}, err
	}
	if c, ok := a.store.openCardOf(ws, args.Task); ok && !onBoard && c.Board == args.Board {
		return c, nil
	} else if ok {
		return Card{}, fmt.Errorf("backlog task #%d is already card #%d", args.Task, c.Number)
	}
	return a.store.addCardLocked(ctx, ws, Card{
		Board:        b.ID,
		Title:        content.Title,
		Text:         content.Text,
		Attachments:  content.Attachments,
		Step:         b.Steps[0].ID,
		State:        stateQueued,
		Requester:    actorOf(ctx),
		BroughtBy:    actorOf(ctx),
		From:         fmt.Sprintf("backlog #%d", args.Task),
		Backlog:      args.Task,
		BoardVersion: b.Version,
		Since:        a.now(),
	})
}

func (a *app) ideaBoard(ws, board string) (Board, error) {
	if board != "" {
		b, ok := a.store.board(ws, board)
		if !ok {
			return Board{}, errBoardNotFound
		}
		return b, b.hasSteps()
	}
	boards := a.store.boards(ws)
	if len(boards) == 0 {
		return Board{}, errNoBoard
	}
	if i := slices.IndexFunc(boards, func(b Board) bool { return b.Live }); i >= 0 {
		return boards[i], boards[i].hasSteps()
	}
	return boards[0], boards[0].hasSteps()
}

func (b Board) hasSteps() error {
	if len(b.Steps) == 0 {
		return errNoSteps
	}
	return nil
}

func (a *app) analystRun(ws string, c Card, run string) bool {
	cl, held := a.store.claim(ws, c.ID)
	if !held || cl.Run != run {
		return false
	}
	b, ok := a.store.board(ws, c.Board)
	return c.Draft || ok && c.Step == analystStep(b).ID
}

func (a *app) writer(ctx context.Context, ws, key string) (writerRecord, bool, error) {
	var rec writerRecord
	ok, err := a.store.h.StorageGet(ctx, writerKey(ws, key), &rec)
	return rec, ok, err
}

func (a *app) writerOf(ctx context.Context, cmd pluginsdk.CommandRun) (string, writerRecord, bool) {
	run, ok := a.runOfCaller(ctx, cmd)
	if !ok {
		return "", writerRecord{}, false
	}
	keys, err := a.store.h.StorageList(ctx, writerKey(cmd.WorkspaceID, ""))
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: list Board writers: %v\n", err)
		return "", writerRecord{}, false
	}
	for _, key := range keys {
		var rec writerRecord
		if ok, err := a.store.h.StorageGet(ctx, key, &rec); err == nil && ok && rec.Run == run {
			return strings.TrimPrefix(key, writerKey(cmd.WorkspaceID, "")), rec, true
		}
	}
	return "", writerRecord{}, false
}

func (a *app) bindWriter(ctx context.Context, ws, run, board string) {
	a.writers.Lock()
	defer a.writers.Unlock()
	if err := a.store.h.StorageSet(ctx, writerKey(ws, board), writerRecord{Run: run, Board: board, At: a.now()}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: bind the Board writer to %s: %v\n", board, err)
		return
	}
	if rec, ok, err := a.writer(ctx, ws, writerNew); err != nil || !ok || rec.Run != run {
		return
	}
	if err := a.store.h.StorageDelete(ctx, writerKey(ws, writerNew)); err != nil {
		fmt.Fprintf(os.Stderr, "factory: drop the new-board writer record: %v\n", err)
	}
}

func (a *app) writerEnded(ctx context.Context, ws, run string) {
	a.editWriters(ctx, ws, run, func(rec *writerRecord) { rec.Ended = true })
}

func (a *app) editWriters(ctx context.Context, ws, run string, edit func(*writerRecord)) {
	a.writers.Lock()
	defer a.writers.Unlock()
	keys, err := a.store.h.StorageList(ctx, writerKey(ws, ""))
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: list Board writers: %v\n", err)
		return
	}
	for _, key := range keys {
		var rec writerRecord
		if ok, err := a.store.h.StorageGet(ctx, key, &rec); err != nil || !ok || rec.Run != run {
			continue
		}
		edit(&rec)
		if err := a.store.h.StorageSet(ctx, key, rec); err != nil {
			fmt.Fprintf(os.Stderr, "factory: save the Board writer run %s: %v\n", run, err)
		}
	}
}

func (args cardWriteArgs) title() (string, error) {
	if args.Title == nil {
		return "", nil
	}
	title := strings.TrimSpace(*args.Title)
	switch {
	case title == "":
		return "", errTitleNeeded
	case len([]rune(title)) > maxTitle:
		return "", errTitleLong
	}
	return title, nil
}

func parseAttachments(in []string) ([]Attachment, error) {
	if len(in) > maxAttachments {
		return nil, errAttachments
	}
	out := make([]Attachment, 0, len(in))
	for _, s := range in {
		parts := strings.SplitN(s, "|", 3)
		for len(parts) < 3 {
			parts = append(parts, "")
		}
		at := Attachment{Kind: strings.TrimSpace(parts[0]), Path: strings.TrimSpace(parts[1]), Title: strings.TrimSpace(parts[2])}
		switch {
		case !slices.Contains(attachmentKinds, at.Kind),
			at.Path == "" || len([]rune(at.Path)) > maxPagePath,
			slices.Contains(strings.Split(at.Path, "/"), ".."),
			len([]rune(at.Title)) > maxTitle:
			return nil, errAttachments
		}
		out = append(out, at)
	}
	return out, nil
}

// analystStep is the step of the Analyst, or the first step of a board that has none.
func analystStep(b Board) Step {
	if s, ok := analystStepOf(b); ok || len(b.Steps) == 0 {
		return s
	}
	return b.Steps[0]
}

func analystStepOf(b Board) (Step, bool) {
	if s, ok := stepOf(b, analystRole); ok {
		return s, true
	}
	for _, s := range b.Steps {
		if r, ok := roleOf(b, s.Role); ok && (strings.EqualFold(r.ID, analystRole) || strings.EqualFold(r.Title, analystRole)) {
			return s, true
		}
	}
	return Step{}, false
}

func draftPrompt(c Card, prompt string) string {
	head, rest, _ := strings.Cut(prompt, "\n")
	var p strings.Builder
	p.WriteString(head + "\n")
	fmt.Fprintf(&p, "Card #%d is a draft: the user's new idea. Talk it through with the user in this session. Ask for what is missing, one question at a time, and wait for the answers.\n", c.Number)
	fmt.Fprintf(&p, "Write the card as you learn it with factory_card_write {card: %q, title, text, acceptWhen, conditions, attachments}. attachments is a list of strings kind|path|title (kind spec, prototype, image or doc; a path in the card's branch or a workspace folder).\n", c.ID)
	p.WriteString("When the user agrees that the card is ready, end your step with factory_step_done; the card then leaves the draft and goes to the team.\n")
	p.WriteString(rest)
	return p.String()
}

func writerPrompt(b Board, text string) string {
	var p strings.Builder
	line := func(format string, args ...any) {
		fmt.Fprintf(&p, format, args...)
		p.WriteByte('\n')
	}
	line("%s", promptBlock)
	line("You are the Board writer. You set up a Factory board with the user in this session: ask how their work goes, one question at a time, and write the board as you learn it.")
	if b.ID == "" {
		line("There is no board yet. Make it with factory_board_new {template, title}: template %s (steps analyst, architect, dev, qa, security, merge, done, with an architecture gate) or %s (columns only).", templateDevelopment, templateBlank)
	} else {
		line("The board is %q (%s), made from the template %s. Read it with factory_board {board: %q}.", b.Title, b.ID, b.Template, b.ID)
	}
	line("")
	line("%s", writerGuide())
	line("")
	line("## The user")
	line("The user talks with you in this session and may paste screenshots, pictures or files; read them as part of what they say.")
	if strings.TrimSpace(text) == "" {
		line("The user opened this session from the Factory and has said nothing yet. Greet them in one line and ask your first question.")
	} else {
		line("%s", text)
	}
	return p.String()
}

func writerGuide() string {
	return fmt.Sprintf(`## Board commands
- factory_rules {topic}: how a board works: steps with and without code, base and branch, gates, the landing, back moves, how a card ends. Read it with no topic before you propose steps; do not guess.
- factory_board {board}: the board and its edit number.
- factory_board_write {board, edit, steps, moves, roles, columns, sources, automationOn, perDay, outsideWakeCap, base, branchName}: each list you give replaces the old one. A step has id, title, role, column, kind, code and its gate (gateDecider, gateWhen, gateAfter, gateTo, gateFinal, gateCommittee, gateRule) and experts. A role and a step can have instructions: what the agent there must know on this board only, 4000 characters at most; without the field the text stays, "" clears it. Put a rule of one board there, never into the agent, whose instructions each board reads. edit is the number you read; when someone changed the board since, the write is refused: read the board again and write on top of their change.
  base is the branch that the cards start from and land in (a local branch, or on a board that opens pull requests also one of origin; empty is the default branch); a card can name its own. branchName says how their branches are called, with {number} and {slug}, such as feature/{number}-{slug}. Ask for them only when the user speaks of branches.
- experts of a step: 2 to 6 role ids. Their agents look at each card at the same time, before the agent of the step starts, and it gets every opinion. gateRule (all or majority) lets them vote at the gate in place of the user; gateCommittee names other voters. Not on a step that writes code (a review step can have them), not at the final gate, no role that the user fills. Each expert is one more session for each card: propose them only when the user wants several views, and say this price.
- factory_fill {board, role, filler}: user:local, agent:<id> or model:<runtime>/<model>; it replaces who has the role. For several agents give agents, a list of ids, in place of filler.
- factory_agents and factory_agent_write: the team. An agent with roles on two boards takes cardsAtOnce cards on both together, so cards of one board can wait for the other; cardsPer: board counts on each board. Set it only when the user wants that.
- factory_trial {board}: what is not ready yet.
- factory_board_on {board, edit}: asks the user to switch on exactly this edit; they see the changes on a card and you get the answer as a prompt. Ask when the user agrees with the board.
- factory_import {json, board, edit}: a whole board file at once.
- factory_board_withdraw {board, edit}: takes back your own pending change of a live board.

Record where each step, move and gate comes from in sources: kind %q with the user's own words, or kind %q when you assumed it. The item is the step id for a step, <from>><to> for a move and gate:<step> for a gate; an item with no source reads as an assumption. The user reads them on Workflow, assumptions first. On a live board your changes wait as pending until the user switches them on.`, sourceWords, sourceAssumption)
}

func writerKey(ws, key string) string {
	return "writer/" + ws + "/" + key
}

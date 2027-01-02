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
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/factory/internal/dossier"
)

const (
	promptBlock    = "[Clubmate factory]"
	threadEntries  = 20
	threadChars    = 6000
	memoryChars    = dayretro.PromptChars
	knowledgePage  = 4000
	knowledgeTotal = 12000
	wikiTimeout    = 5 * time.Second
	maxConditions  = 10
	maxCondition   = 40

	kindCode   = "feature"
	kindOther  = "spike"
	sizeCode   = "M"
	sizeOther  = "S"
	clippedEnd = " …"

	promptLands   = "This card lands in the branch %s."
	promptMayName = "When the work of this card belongs in another branch, name that branch with factory_card_write {card: %q, base} before you end the step: every later step then works on that code and the card lands there. The branch can't change after the code starts."
	promptReadsIn = "That branch is open in %s: read the code there. Do not commit there and do not switch its branch."
	promptChange  = "Its change is in the branch %s, open in %s: read the change there. Do not commit there and do not switch its branch."
	promptClosed  = "Its change is in the branch %s, which is open in no folder: read the change with git."
	promptBefore  = "The branch %s is open in %s, with the code before the change. Do not commit there and do not switch its branch."
	wikiPrompt    = "If a page of the wiki explains what you change (wiki_search), update it with wiki_write. Do not add a page for the card."
	promptDocs    = "Write documents under %s, not in the folder of a branch."

	resultPrompt = "When your work changed the code, also pass the result with factory_step_done: the user reads it at the final gate and on your session's page, so write it in the language of the card's text, for a person who did not follow the work, with no file or function names. changed: what is different now in the whole card (not only in this round) and how it was before, up to 400 characters. check: up to 3 things only the user can check, what works before the landing first; a later one starts with \"after it lands\". notDone: up to 3 things left out or not checked. shots: when the interface changed, image files {after, before?, label?}, cropped to the part that changed. The notes stay for the next agent: don't repeat the result there, the thread gets both."
)

var (
	errNotStepRun    = errors.New("only the run of the card's current step can end the step")
	errNextNeeded    = errors.New("invalid_params: next or close is required")
	errCardsAlone    = errors.New("invalid_params: give next, close or cards, not two of them")
	errPartsGone     = errors.New("invalid_params: parts are gone: give cards, the card becomes an epic")
	errNotesLong     = fmt.Errorf("invalid_params: notes are longer than %d characters", maxText)
	errResultStep    = errors.New("only the Developer's step gives changed, check, notDone and shots: write it in the notes")
	errChangedNeeded = errors.New("invalid_params: changed is required with check, notDone or shots: what is different now, in the user's words")
	errPostLong      = fmt.Errorf("invalid_params: notes with changed, check and notDone are longer than %d characters", maxText)
	errConditionArgs = fmt.Errorf("invalid_params: conditions must be at most %d names of 1 to %d characters", maxConditions, maxCondition)
)

type hostCalls interface {
	RunCommandFor(ctx context.Context, caller, id, workspaceID string, args any, out any) error
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
	Call(ctx context.Context, method string, params, result any) error
	SetNeedsYou(ctx context.Context, workspaceID, section string, count int) error
}

type stepDoneArgs struct {
	Card       string   `json:"card"`
	Next       string   `json:"next"`
	Notes      string   `json:"notes"`
	Conditions []string `json:"conditions"`
	ResultWords
	briefArgs
	Close string `json:"close"`

	// Parts and Over cut a card into parts before. They are read only to name what came in their place.
	Parts any    `json:"parts"`
	Over  string `json:"over"`

	// Cards makes the card an epic. The other four say how: its short name, the way its cards land and why, and what comes after them.
	Cards     *[]CutCard `json:"cards"`
	EpicName  string     `json:"epicName"`
	Lands     string     `json:"lands"`
	LandsWhy  string     `json:"landsWhy"`
	NextStage string     `json:"nextStage"`

	SkipExperts *[]ExpertSkip `json:"skipExperts"`

	Docs      []dossier.Source   `json:"docs"`
	Decisions []dossier.Decision `json:"decisions"`
}

type stepDoneReply struct {
	moveReply
	Documents []string `json:"documents,omitempty"`
	Decisions []string `json:"decisions,omitempty"`
}

type stepWork struct {
	prompt string
	place  Place
	pages  []Page
	told   comments
}

func (a *app) stepWork(ctx context.Context, ws string, c Card, b Board, step Step, ag Agent, cl claim) (stepWork, error) {
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return stepWork{}, err
	}
	place, err := a.stepPlace(ctx, ws, c, b, step)
	if err != nil {
		return stepWork{}, err
	}
	pages := a.readPages(ctx, ws, ag.Knowledge)
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	var unread comments
	if !c.Draft {
		unread = unreadPosts(entries, a.store.deliveriesOf(ws, c.ID), commentChars)
	}
	parts := ""
	if c.Split != nil && step.Code {
		parts = partsSection(a.store.partsOf(ws, c.ID))
	}
	sections := slices.DeleteFunc([]string{a.store.epicLines(ws, b, c, step), parts, councilSections(c, entries)}, func(s string) bool { return s == "" })
	prompt := stepPrompt(c, b, step, ag, cl.BoardTexts, a.promptNotes(ctx, ws, ag.ID), entries, unread, pages, place, strings.Join(sections, "\n"), a.dossierLines(ctx, ws, c))
	if c.Draft {
		prompt = draftPrompt(c, prompt)
	}
	if cl.Moved {
		prompt += movedLine + "\n"
	}
	if facts := a.store.waitFacts(ws, c, b, cl.Run); facts != "" {
		prompt += "\n" + facts + "\n"
	}
	return stepWork{prompt: prompt, place: place, pages: pages, told: unread}, nil
}

func (a *app) keepBoardTexts(ctx context.Context, ws string, b Board, step Step, cl claim) {
	if !cl.BoardTexts && len(instructionLines(b, step)) > 0 {
		a.store.updateClaim(ctx, ws, cl.Card, cl.Run, func(cl *claim) { cl.BoardTexts = true })
	}
}

func (a *app) startStep(ctx context.Context, ws string, c Card, b Board, step Step, ag Agent, cl claim) (comments, error) {
	work, err := a.stepWork(ctx, ws, c, b, step, ag, cl)
	if err != nil {
		return comments{}, err
	}
	a.keepBoardTexts(ctx, ws, b, step, cl)
	if cl.Reuse {
		if err := a.unpark(ctx, ws, c.ID, cl.Run); err != nil {
			return comments{}, err
		}
		return work.told, a.exec.Deliver(ctx, Delivery{Card: c.ID, Run: cl.Run, Text: work.prompt, Wake: true})
	}
	s := StepStart{
		Workspace: ws,
		Card:      c.ID,
		Ref:       cardRef(c, b, step),
		Step:      step.ID,
		Kind:      cmp.Or(step.Kind, kindOther),
		Size:      sizeOther,
		Model:     ag.Model,
		Effort:    ag.Effort,
		Prompt:    work.prompt,
		Base:      startBase(c, b),
		Repo:      b.Repo,
		Worktree:  work.place.Path,
		Knowledge: work.pages,
		Run:       cl.Run,
		Runtime:   cmp.Or(ag.Runtime, legacyRuntime),
	}
	if cl.Runtime != "" {
		s.Runtime, s.Model, s.Effort = cl.Runtime, cl.Model, cl.Effort
	}
	if step.Code {
		s.Kind, s.Size = cmp.Or(step.Kind, kindCode), sizeCode
		s.onBranch(b, c)
	}
	_, err = a.exec.StartStep(ctx, s)
	return work.told, err
}

func (s *StepStart) onBranch(b Board, c Card) {
	s.Branch = c.Branch
	if endsOf(b, c) == endsPR {
		s.Remote = prBase(b, c)
	}
}

func (a *app) stepPlace(ctx context.Context, ws string, c Card, b Board, step Step) (Place, error) {
	base := startBase(c, b)
	switch {
	case base == "":
		return Place{}, nil
	case c.Epic != nil && mergedRef(a.store.membersOf(ws, c.ID), b) != "":
		return Place{Branch: base}, nil
	case c.Epic != nil:
		// Its code is that of its cards, also when the card had a branch before it became an epic.
		return a.openBase(ctx, ws, c, b)
	case !step.Code:
		place, err := a.openBase(ctx, ws, c, b)
		place.Change = a.changeOf(c)
		return place, err
	case ownTarget(c, b):
		return Place{Branch: base}, nil
	}
	return Place{}, nil
}

func (a *app) changeOf(c Card) Change {
	if c.Branch == "" || c.Landing != nil && c.Landing.Commit != "" {
		return Change{}
	}
	out := Change{Branch: c.Branch}
	if a.reviewTree == nil {
		return out
	}
	if path, ok := a.reviewTree(c.ID); ok {
		if _, err := os.Stat(path); err == nil {
			out.Path = path
		}
	}
	return out
}

func (p Place) lines() []string {
	out := p.reads()
	if p.Path != "" && p.Path != p.Docs {
		out = append(out, fmt.Sprintf(promptDocs, p.Docs))
	}
	return out
}

func (p Place) reads() []string {
	if p.Branch == "" {
		return nil
	}
	out := []string{fmt.Sprintf(promptLands, p.Branch)}
	if p.Path == "" {
		return out
	}
	switch ch := p.Change; {
	case ch.Branch == "":
		out = append(out, fmt.Sprintf(promptReadsIn, p.Path))
	case ch.Path == "":
		out = append(out, fmt.Sprintf(promptClosed, ch.Branch), fmt.Sprintf(promptBefore, p.Branch, p.Path))
	default:
		out = append(out, fmt.Sprintf(promptChange, ch.Branch, ch.Path), fmt.Sprintf(promptBefore, p.Branch, p.Path))
	}
	return out
}

func stepDoneCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args stepDoneArgs) (any, error) {
	ws := cmd.WorkspaceID
	if args.Parts != nil || args.Over != "" {
		return nil, errPartsGone
	}
	c, ok := a.store.card(ws, args.Card)
	reason, err := args.end(c.Epic != nil)
	if err != nil {
		return nil, err
	}
	if len([]rune(args.Notes)) > maxText {
		return nil, errNotesLong
	}
	conditions, err := cleanNames(args.Conditions, maxConditions, maxCondition)
	if err != nil {
		return nil, errConditionArgs
	}
	cl, err := a.endingClaim(ctx, cmd, args.Card)
	if err != nil {
		return nil, err
	}
	run := cl.Run
	if !ok {
		return nil, errCardNotFound
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if err := c.staysOpen(); reason != "" && err != nil {
		return nil, err
	}
	if _, ok := allowed(b, c.Step, args.Next); !ok && strings.TrimSpace(args.Next) != "" {
		return nil, ErrNotAllowed
	}
	skips, err := checkSkips(b, c, args.SkipExperts)
	if err != nil {
		return nil, err
	}
	turn := a.exec.Turn(run)
	developer, _ := lastCodeStep(b)
	writes := c.Step == developer.ID
	if err := args.checkResult(writes); err != nil {
		return nil, err
	}
	post := args.post()
	if len([]rune(post)) > maxText {
		return nil, errPostLong
	}
	named, short, err := args.short(b, c, reason != "" || args.Cards != nil || c.Epic != nil)
	if err != nil {
		return nil, err
	}
	decisions, err := dossier.CleanDecisions(args.Decisions, a.dossierOf(ws, c.ID).Decisions, run, cl.At)
	if err != nil {
		return nil, err
	}
	if args.Cards != nil && c.Epic == nil {
		if _, err := a.store.cutOf(ws, b, c, args, run); err != nil {
			return nil, err
		}
	}
	copies, err := a.checkNamed(ctx, ws, c, named)
	if err != nil {
		return nil, err
	}
	resultRun, err := a.putResult(ctx, run, args.ResultWords)
	if err != nil {
		return nil, err
	}
	var recorded dossier.Recorded
	leave := func(c *Card) ([]Entry, error) {
		if a.store.parked(ws, c.ID, run) {
			return nil, a.store.parkedStep(ws, c.ID)
		}
		cur, ok := a.store.claim(ws, c.ID)
		if !ok || cur.Run != run || cur.Step != c.Step {
			return nil, errNotStepRun
		}
		var err error
		recorded, err = a.dossiers.Record(ctx, ws, c.ID, dossier.Change{
			Step: c.Step, Run: run, By: string(cur.Agent), Round: cur.At, At: a.now(), Copies: copies, Decisions: decisions,
		})
		if err != nil {
			return nil, err
		}
		c.addConditions(conditions)
		if args.SkipExperts != nil {
			c.SkipExperts = skips
		}
		past := cur.past()
		past.Turn = turn
		if err := a.store.setPastLocked(ctx, ws, c.ID, past); err != nil {
			return nil, err
		}
		if err := a.store.dropClaimLocked(ctx, ws, c.ID); err != nil {
			return nil, err
		}
		if writes {
			c.ResultRun = resultRun
		}
		c.Kept, c.StepEndedRun = nil, run
		short.put(c, a.now())
		var entries []Entry
		if post != "" {
			entries = append(entries, Entry{Kind: entryPost, By: cur.Agent, Step: c.Step, Text: post, Run: run})
		}
		return entries, nil
	}
	var done Card
	var entries []Entry
	switch {
	case c.Epic != nil:
		done, entries, err = a.epicStepDone(ctx, ws, c, args, leave)
	case args.Cards != nil:
		done, entries, err = a.proposeCut(ctx, ws, c, args, leave)
	case reason != "":
		done, entries, err = a.suggestClosing(ctx, ws, args.Card, reason, leave)
	default:
		done, entries, err = a.advanceWith(ctx, ws, args.Card, args.Next, cl.Agent, "", leave)
	}
	if err != nil {
		return nil, err
	}
	a.endedAsk(ctx, ws, args.Card, run)
	a.poke(ws)
	if entries == nil {
		entries = []Entry{}
	}
	return stepDoneReply{moveReply: moveReply{Card: a.withColumn(ws, done), Entries: entries}, Documents: recorded.Lines, Decisions: recorded.Decisions}, nil
}

// end gives the reason to close the card, if the step ends so. On an epic the step has neither a next step nor a reason to close.
func (args stepDoneArgs) end(epic bool) (string, error) {
	reason, next := strings.TrimSpace(args.Close), strings.TrimSpace(args.Next)
	switch {
	case next != "" && reason != "":
		return "", errNextOrClose
	case args.Cards != nil && (next+reason != ""):
		return "", errCardsAlone
	case args.Cards == nil && !epic && args.EpicName+args.Lands+args.LandsWhy+args.NextStage != "":
		return "", errCutWords
	case epic || args.Cards != nil:
	case next == "" && reason == "":
		return "", errNextNeeded
	case len([]rune(reason)) > maxCloseReason:
		return "", errCloseReason
	}
	return reason, nil
}

// staysOpen says why an agent can not suggest to close this card.
func (c Card) staysOpen() error {
	if c.endsEpic() {
		return errEndsEpic
	}
	return nil
}

func (c *Card) addConditions(names []string) {
	for _, name := range names {
		if !slices.Contains(c.Conditions, name) {
			c.Conditions = append(c.Conditions, name)
		}
	}
}

// endingClaim gives the claim of the run that ends its step. Every other caller is told what it does in place of that.
func (a *app) endingClaim(ctx context.Context, cmd pluginsdk.CommandRun, card string) (claim, error) {
	ws := cmd.WorkspaceID
	run, ok := a.runOfCaller(ctx, cmd)
	cl, held := a.store.claim(ws, card)
	if ok && (!held || cl.Run != run) {
		if role, seated := a.store.seatOfRun(ws, card, run); seated && role != "" {
			return claim{}, errGiveOpinion
		}
	}
	if ok && a.store.parked(ws, card, run) {
		return claim{}, a.store.parkedStep(ws, card)
	}
	if !ok || !held || cl.Run != run {
		return claim{}, errNotStepRun
	}
	return cl, nil
}

func (args stepDoneArgs) checkResult(writes bool) error {
	w := args.ResultWords
	changed := strings.TrimSpace(w.Changed) != ""
	switch {
	case !changed && len(w.Check)+len(w.NotDone)+len(w.Shots) == 0:
		return nil
	case !writes:
		return errResultStep
	case !changed:
		return errChangedNeeded
	}
	return nil
}

func (args stepDoneArgs) post() string {
	var parts []string
	if strings.TrimSpace(args.Notes) != "" {
		parts = append(parts, args.Notes)
	}
	if changed := strings.TrimSpace(args.Changed); changed != "" {
		parts = append(parts, "Changed: "+changed)
	}
	for _, list := range []struct {
		title string
		items []string
	}{{"Check:", args.Check}, {"Not done:", args.NotDone}} {
		if len(list.items) > 0 {
			parts = append(parts, list.title+"\n- "+strings.Join(list.items, "\n- "))
		}
	}
	return strings.Join(parts, "\n\n")
}

func (a *app) putResult(ctx context.Context, run string, words ResultWords) (string, error) {
	if strings.TrimSpace(words.Changed) == "" {
		return "", nil
	}
	err := a.exec.PutResult(ctx, run, words)
	switch {
	case errors.Is(err, ErrResultRefused):
		return "", err
	case err != nil:
		fmt.Fprintf(os.Stderr, "factory: result of run %s: %v\n", run, err)
		return "", nil
	}
	return run, nil
}

func stepPrompt(c Card, b Board, step Step, ag Agent, had bool, notes []Note, entries []Entry, unread comments, pages []Page, place Place, cut, known string) string {
	var p strings.Builder
	line := func(format string, args ...any) {
		fmt.Fprintf(&p, format, args...)
		p.WriteByte('\n')
	}
	line("%s", promptBlock)
	line("You are %s (%s) on the board %q. You work the step %q of card #%s.", ag.Name, strings.Join(ag.Roles, ", "), b.Title, cmp.Or(step.Title, step.ID), cardNo(c))
	line("")
	writeCard(line, c, "")
	if c.Branch != "" && step.Code {
		line("Branch: %s", c.Branch)
		if prIsOpen(c.PR) {
			line("%s of this branch is open: %s. Run git fetch origin, then merge origin/%s first, since reviewers can push to it; then merge %s. Do not push and do not rebase: your commits go to the %s after the user approves again.", prName(*c.PR), c.PR.URL, c.Branch, originRef(c.PR.Base), c.PR.words().Long)
		}
	}
	mayName := c.Epic == nil && mayNameBase(c, b, step)
	if mayName && place.Branch == "" {
		line(promptLands, landsIn(c, b))
	}
	for _, text := range place.lines() {
		line("%s", text)
	}
	if mayName {
		line(promptMayName, c.ID)
	}
	writeWays(line, b, c, step)
	if cut != "" {
		line("")
		p.WriteString(cut)
	}
	if c.Kept != nil {
		line("")
		line("%s", keptPrompt(c))
	}
	if ag.Instructions != "" {
		line("")
		line("## Your instructions")
		line("%s", ag.Instructions)
	}
	for i, text := range workerInstructions(b, step, had) {
		if i%2 == 0 {
			line("")
		}
		line("%s", text)
	}
	if len(notes) > 0 {
		line("")
		line("%s", memoryText(notes))
	}
	for _, page := range pages {
		line("")
		line("## Knowledge: %s", page.Path)
		line("%s", page.Text)
	}
	if later := laterExperts(b, step); c.Epic == nil && len(later) > 0 {
		line("")
		line("## Experts of later steps")
		line("They look at every card there, each in a session of its own. When this card has nothing for one of them, leave it out with skipExperts: [{role: \"<role id>\", why: \"<the reason, for the user>\"}] in factory_step_done.")
		for _, l := range later {
			line("- %s", l)
		}
	}
	if len(unread.In)+len(unread.Left) > 0 {
		line("")
		line("## Comments of the user that no agent got (oldest first)")
		for _, e := range unread.In {
			line("- %s", entryLine(e))
		}
		if n := len(unread.Left); n > 0 {
			line("%s did not fit: read them with factory_card {card: %q}.", countNoun(n, "comment"), c.ID)
		}
	}
	if known != "" {
		line("")
		p.WriteString(known)
	}
	writeThread(line, unread.without(entries))
	line("")
	if c.Epic != nil {
		line("End your step with factory_step_done {card: %q, notes: \"<what the epic gives now>\"}, and with cards when something is missing. Give no next and no close.", c.ID)
		return p.String()
	}
	if step.Gate != nil && step.Gate.Committee != nil {
		line("The experts vote on your result at the gate after this step and read your notes there; the user reads them when the vote does not decide: write the notes of factory_step_done in the language of the card's text.")
	} else if userReadsNotes(b, c, step) {
		line("The user decides the gate after this step and reads your notes there: write the notes of factory_step_done in the language of the card's text.")
	}
	line("When the user should look at a document (.html, .md or .mmd), give it in docs or write its full path in the notes: the card then shows it at its gate as a row that opens it.")
	if developer, ok := lastCodeStep(b); ok && step.ID == developer.ID {
		line("%s", resultPrompt)
		line(wikiPrompt)
	}
	line("%s", briefPrompt(b, c, step))
	if step.ID == analystStep(b).ID {
		line(waitRuleAnalyst)
	}
	if !prIsOpen(c.PR) {
		line("%s", waitRule(b, c, step))
	}
	line("End your step with factory_step_done {card: %q, next: \"<one of the next steps>\", notes: \"<what you did and why>\", now: \"<where the card stands>\"}.", c.ID)
	if c.staysOpen() != nil {
		return p.String()
	}
	line("When nobody needs this card any more (the work is done already, another card covers it, its reason is gone), end the step with close: \"<the reason>\" in place of next. Give the main fact first, in 1 or 2 sentences of %d characters at most, in the language of the card's text. Only the user closes the card: it waits for the answer and no session starts before that.", maxCloseReason)
	return p.String()
}

// writeWays names the steps that may come next and the conditions that change the way. An epic has neither.
func writeWays(line func(string, ...any), b Board, c Card, step Step) {
	if c.Epic != nil {
		return
	}
	line("")
	line("## Next steps you may pick")
	for _, m := range b.Moves {
		if m.From != step.ID {
			continue
		}
		next, _ := stepOf(b, m.To)
		text := fmt.Sprintf("- %s (%s)", m.To, cmp.Or(next.Title, m.To))
		if m.Back {
			text += fmt.Sprintf(": back, %d of %d rounds left", max(0, m.Cap-c.Loops[m.From+">"+m.To]), m.Cap)
		}
		line("%s", text)
	}
	if conds := gateConditions(b); len(conds) > 0 {
		line("Gates of this board apply only when a card has one of these conditions: %s. Add the ones that are true with conditions.", strings.Join(conds, ", "))
	}
	if labels := riskLabels(b.Risk); len(labels) > 0 {
		line("On this board only the user approves the merge of a card with one of these labels: %s. Add a label that is true of the card with conditions; nobody but the user passes it, and you can not remove it.", strings.Join(labels, ", "))
	}
}

func userReadsNotes(b Board, c Card, step Step) bool {
	if step.Gate != nil && isHuman(step.Gate.Decider) {
		return true
	}
	return slices.ContainsFunc(b.Moves, func(m Move) bool {
		next, ok := stepOf(b, m.To)
		return ok && m.From == step.ID && !m.Back && next.Gate != nil && next.Gate.Final && !c.landsShared() && isHuman(next.Gate.Decider)
	})
}

func (a *app) readPages(ctx context.Context, ws string, paths []string) []Page {
	var pages []Page
	left := knowledgeTotal
	for _, path := range paths {
		if left <= 0 {
			break
		}
		var out struct {
			Content string `json:"content"`
		}
		readCtx, cancel := context.WithTimeout(ctx, wikiTimeout)
		err := a.host.RunCommand(readCtx, cmdid.WikiRead, ws, map[string]string{"page": path}, &out)
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: read wiki page %s: %v\n", path, err)
			continue
		}
		text := clip(out.Content, min(knowledgePage, left))
		left -= len([]rune(text))
		pages = append(pages, Page{Path: path, Text: text})
	}
	return pages
}

func threadTail(entries []Entry) []Entry {
	entries = slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.Kind == entryOpinion || e.Kind == entryVote })
	tail := entries[max(0, len(entries)-threadEntries):]
	total := 0
	for i := len(tail) - 1; i >= 0; i-- {
		total += len([]rune(entryLine(tail[i])))
		if total > threadChars {
			return tail[i+1:]
		}
	}
	return tail
}

func entryLine(e Entry) string {
	var b strings.Builder
	b.WriteString(e.At.UTC().Format("Jan 2 15:04") + " " + string(e.By) + " ")
	switch e.Kind {
	case entryMove:
		b.WriteString("moved " + e.From + " → " + e.To)
	case entryVerdict:
		b.WriteString("verdict " + e.Text)
		if e.To != "" {
			b.WriteString(" → " + e.To)
		}
	case entryMark:
		b.WriteString("mark: " + e.Text)
	default:
		b.WriteString(e.Kind + ": " + e.Text)
	}
	switch {
	case e.Talk != "":
		b.WriteString(" (decided in a discussion with the user: " + e.Why + ")")
	case e.Why != "":
		b.WriteString(" (" + e.Why + ")")
	}
	return b.String()
}

func gateConditions(b Board) []string {
	var out []string
	for _, s := range b.Steps {
		if s.Gate == nil {
			continue
		}
		for _, w := range s.Gate.When {
			if !slices.Contains(out, w) {
				out = append(out, w)
			}
		}
	}
	return out
}

func cardRef(c Card, b Board, step Step) CardRef {
	ref := CardRef{Board: liveBoard(b.ID), BoardTitle: b.Title, ID: c.ID, Number: c.Number, Part: c.part(), Title: c.Title, Step: step.ID, StepTitle: step.Title}
	if r, ok := roleOf(b, step.Role); ok {
		ref.Role = r.Title
	}
	return ref
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:max(0, n-len([]rune(clippedEnd)))]) + clippedEnd
}

func cardTitle(c Card) string {
	return "#" + cardNo(c) + " " + c.Title
}

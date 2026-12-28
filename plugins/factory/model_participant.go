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

	"clubmate/pkg/id"
)

const (
	fallbackQuestion     = "question"
	fallbackLimit        = "limit"
	defaultFallbackAfter = 60 * time.Minute

	deciderKind     = "review"
	deciderSize     = "S"
	deciderDiffWait = 5 * time.Second
	patchChars      = 8000
	noDiffYet       = "diff not read yet"
	noBranchYet     = "no branch yet"
	markNoAnswer    = "the decider did not answer: "
	markNoFallback  = "no fallback ran, it waits for you: "

	whyDeciderEnded = "it ended without a verdict"
)

var errNoDecider = errors.New("this address cannot decide a request")

type participant struct {
	Name         string
	Runtime      string
	Model        string
	Effort       string
	Instructions string
	Memory       []Note
}

func (a *app) startDecider(ctx context.Context, ws string, r Request) error {
	r, err := a.assignRun(ctx, ws, r)
	if errors.Is(err, errNoChange) {
		return nil
	}
	if err != nil {
		return err
	}
	c, ok := a.store.card(ws, r.Card)
	if !ok {
		return errCardNotFound
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	step, ok := stepOf(b, r.Step)
	if !ok {
		return fmt.Errorf("the board has no step %q", r.Step)
	}
	who, err := a.participantOf(ws, r.To)
	if err != nil {
		return err
	}
	rctx, cancel := context.WithTimeout(ctx, runtimeTimeout)
	who, ran, err := a.availableDecider(rctx, ws, b.Repo, who)
	cancel()
	if err != nil {
		if errors.Is(err, errNoRuntime) {
			a.toUser(ctx, ws, r.Card, r.ID, markNoFallback+err.Error())
			return nil
		}
		return err
	}
	if kind, ref, err := ParseAddress(string(r.To)); err == nil && kind == addrAgent {
		who.Memory = a.promptNotes(ctx, ws, ref)
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return err
	}
	if ran != "" {
		if r, err = a.noteRan(ctx, ws, r, ran); err != nil {
			return err
		}
	}
	in := deciderInput{
		Request: r,
		Card:    c,
		Board:   b,
		Step:    step,
		Who:     who,
		Thread:  a.tl.list(ws, c.ID, 0, tailEntries),
		Patch:   noDiffYet,
		ForUser: r.To != r.Decider,
	}
	if r.Kind == requestGate {
		in.Stat, in.Patch = a.readDiff(ctx, b, c)
	}
	if startBase(c, b) != "" {
		if in.Place, err = a.openBase(ctx, ws, c, b); errors.Is(err, errBaseGone) {
			a.toUser(ctx, ws, r.Card, r.ID, markNoAnswer+err.Error())
			return nil
		}
		if err != nil {
			return err
		}
	}
	if err := a.still(ctx, ws, b.ID); err != nil {
		return err
	}
	_, err = a.exec.StartStep(ctx, StepStart{
		Workspace: ws,
		Card:      c.ID,
		Ref:       cardRef(c, b, step),
		Step:      step.ID,
		Kind:      deciderKind,
		Size:      deciderSize,
		Model:     who.Model,
		Effort:    who.Effort,
		Prompt:    deciderPrompt(in),
		Base:      startBase(c, b),
		Repo:      b.Repo,
		Worktree:  in.Place.Path,
		Run:       deciderRunOf(r),
		Runtime:   who.Runtime,
	})
	if err != nil {
		return err
	}
	return a.markStarted(ctx, ws, r)
}

func (a *app) noteRan(ctx context.Context, ws string, r Request, ran string) (Request, error) {
	var out Request
	c, _, err := a.store.mutateGate(ctx, ws, r.Card, func(_ *Card, put func(Request) Request) error {
		cur, ok := a.store.request(ws, r.ID)
		if !ok || cur.Verdict != nil || cur.Ran == ran {
			out = cur
			return errNoChange
		}
		cur.Ran = ran
		out = put(cur)
		return nil
	})
	if errors.Is(err, errNoChange) {
		return out, nil
	}
	if err != nil {
		return r, err
	}
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: r.To, Step: r.Step, Text: a.substituteWords(ws, out)}})
	return out, err
}

func (a *app) startPending(ctx context.Context, ws string) {
	for _, r := range a.store.allRequests(ws) {
		if !a.startsDecider(ws, r) {
			continue
		}
		if _, ok := a.cardAction(ctx, ws, r.Card); !ok {
			continue
		}
		a.launchAsync(ws, deciderKey(r.ID), func(ctx context.Context) error {
			now, ok := a.store.request(ws, r.ID)
			if !ok || !a.startsDecider(ws, now) {
				return nil
			}
			return a.startDecider(ctx, ws, now)
		}, func(err error, _ int) {
			if a.deciderStartFailed(ws, r) >= maxStartFails {
				a.toUser(a.pl.bg, ws, r.Card, r.ID, markNoAnswer+err.Error())
			}
		})
	}
	for _, rt := range a.store.retroList(ws) {
		if rt.Started || rt.Done {
			continue
		}
		if _, ok := a.cardAction(ctx, ws, rt.Card); !ok {
			continue
		}
		a.launchAsync(ws, "retro/"+rt.Run, func(ctx context.Context) error {
			return a.startRetroRun(ctx, ws, rt)
		}, func(err error, tries int) {
			if tries >= maxStartFails && !errors.Is(err, errMemoryNotReady) {
				a.giveUpRetro(ws, rt.Run)
			}
		})
	}
}

func deciderKey(request string) string {
	return "decider/" + request
}

func (a *app) launchAsync(ws, key string, run func(ctx context.Context) error, fail func(err error, tries int)) {
	pl := a.pl
	if pl == nil || pl.bg.Err() != nil {
		return
	}
	pl.mu.Lock()
	if at, ok := pl.failed[key]; pl.starting[key] || ok && a.now().Sub(at) < pullTick {
		pl.mu.Unlock()
		return
	}
	pl.starting[key] = true
	pl.mu.Unlock()
	pl.wg.Add(1)
	go func() {
		defer pl.wg.Done()
		ctx, cancel := context.WithTimeout(pl.bg, startTimeout)
		err := run(ctx)
		cancel()
		pl.mu.Lock()
		delete(pl.starting, key)
		tries := 0
		if err != nil {
			pl.failed[key] = a.now()
			pl.fails[key]++
			tries = pl.fails[key]
		} else {
			delete(pl.failed, key)
			delete(pl.fails, key)
		}
		pl.mu.Unlock()
		if err != nil && pl.bg.Err() == nil {
			fmt.Fprintf(os.Stderr, "factory: start %s: %v\n", key, err)
			fail(err, tries)
		}
		a.poke(ws)
	}()
}

func (a *app) forgetFails(key string) {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	delete(a.pl.failed, key)
	delete(a.pl.fails, key)
}

func (a *app) startsDecider(ws string, r Request) bool {
	_, closing := a.closingOf(ws, r.Card)
	return !closing && a.needsDecider(ws, r)
}

func (a *app) needsDecider(ws string, r Request) bool {
	if r.Verdict != nil || r.Started || r.GivenBack && isUserAddress(r.To) || !a.cardOpen(ws, r.Card) {
		return false
	}
	kind, _, err := ParseAddress(string(r.To))
	if err != nil || kind != addrModel && kind != addrAgent {
		return false
	}
	return !a.limited(ws, r.To)
}

func (a *app) assignRun(ctx context.Context, ws string, r Request) (Request, error) {
	var out Request
	_, _, err := a.store.mutateGate(ctx, ws, r.Card, func(_ *Card, put func(Request) Request) error {
		cur, ok := a.store.request(ws, r.ID)
		if !ok || cur.Verdict != nil || cur.Started || isUserAddress(cur.To) {
			return errNoChange
		}
		if deciderRunOf(cur) == "" {
			setDeciderRun(&cur, id.New("fs"))
			cur = put(cur)
		}
		out = cur
		return nil
	})
	return out, err
}

func (a *app) markStarted(ctx context.Context, ws string, r Request) error {
	_, _, err := a.store.mutateGate(ctx, ws, r.Card, func(_ *Card, put func(Request) Request) error {
		cur, ok := a.store.request(ws, r.ID)
		if !ok || cur.Started {
			return errNoChange
		}
		cur.Started = true
		put(cur)
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

func (a *app) deciderStartFailed(ws string, r Request) int {
	ctx, cancel := context.WithTimeout(withAction(context.WithoutCancel(a.pl.bg)), writeTimeout)
	defer cancel()
	var fails int
	_, _, err := a.store.mutateGate(ctx, ws, r.Card, func(_ *Card, put func(Request) Request) error {
		cur, ok := a.store.request(ws, r.ID)
		if !ok || cur.Verdict != nil {
			return errNoChange
		}
		cur.StartFails++
		fails = cur.StartFails
		put(cur)
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: count the failed start of request %s: %v\n", r.ID, err)
	}
	return fails
}

func (a *app) deciderEnded(ctx context.Context, ev ExecEvent) {
	a.deciderStopped(ctx, ev, whyDeciderEnded)
}

func (a *app) deciderFailed(ctx context.Context, ev ExecEvent) {
	a.deciderStopped(ctx, ev, whyFailed+ev.Text)
}

func (a *app) deciderStopped(ctx context.Context, ev ExecEvent, why string) {
	for _, r := range a.store.requestsOf(ev.Workspace, ev.Card) {
		if r.Verdict == nil && deciderRunOf(r) == ev.Run && !isUserAddress(r.To) {
			a.toUser(ctx, ev.Workspace, ev.Card, r.ID, markNoAnswer+why)
		}
	}
}

func (a *app) toUser(ctx context.Context, ws, card, request, why string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	var by Address
	var back Request
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		r, ok := a.store.request(ws, request)
		if !ok || r.Verdict != nil || isUserAddress(r.To) {
			return errNoChange
		}
		by = r.To
		r.To, r.Fallback, r.Deadline, r.Paused, r.DeciderRun, r.Ran = userLocal, nil, nil, false, "", ""
		if r.Kind == requestGate {
			r.Run, r.NoFallback, r.Past = "", noFallbackFailed, &PastDecision{By: by, At: a.now()}
		}
		back = put(r)
		if r.Kind == requestGate && c.Step == r.Step && c.State == stateWorking {
			c.State = stateWaitsForApproval
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, errNoChange) {
			fmt.Fprintf(os.Stderr, "factory: give request %s to the user: %v\n", request, err)
		}
		return
	}
	if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: by, Step: back.Step, Text: why}}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: give request %s to the user: %v\n", request, err)
	}
	if back.Kind == requestGate {
		a.emitGateWaits(ctx, ws, back)
	}
}

func (a *app) answerQuestion(ctx context.Context, ws string, first Request, pick func(Card) (Request, error), verdict func(Request) Verdict, notes string) (gateReply, error) {
	r, err := pick(Card{})
	if err != nil {
		return gateReply{}, err
	}
	if err := a.stillCard(ctx, ws, first.Card); err != nil {
		return gateReply{}, err
	}
	a.setAnswering(r.ID, true)
	defer a.setAnswering(r.ID, false)
	if err := a.exec.Answer(ctx, first.Run, r.ExecRequest, Reply{Text: notes}); err != nil {
		return gateReply{}, fmt.Errorf("deliver the answer: %w", err)
	}
	reply, err := a.settle(ctx, ws, first.Card, "", pick, verdict)
	if err != nil {
		return gateReply{}, err
	}
	if err := a.answered(ctx, ExecEvent{Kind: execAnswered, Workspace: ws, Card: first.Card, Run: first.Run}); err != nil && !errors.Is(err, errNoChange) {
		return gateReply{}, err
	}
	if c, ok := a.store.card(ws, first.Card); ok {
		reply.Card = a.withColumn(ws, c)
	}
	return reply, nil
}

func (a *app) questionFallback(ws string, c Card, from Address) *Fallback {
	var gate *Fallback
	if b, ok := a.store.board(ws, c.Board); ok {
		if s, ok := stepOf(b, c.Step); ok && s.Gate != nil && s.Gate.Fallback != nil {
			gate = s.Gate.Fallback
		}
	}
	if _, ref, err := ParseAddress(string(from)); err == nil {
		if ag, ok := a.store.agent(ws, ref); ok && ag.Fallbacks[fallbackQuestion] != "" {
			after := defaultFallbackAfter
			if gate != nil {
				after = gate.After
			}
			return &Fallback{After: after, To: ag.Fallbacks[fallbackQuestion]}
		}
	}
	if gate == nil {
		return nil
	}
	own := *gate
	return &own
}

func (a *app) participantOf(ws string, to Address) (participant, error) {
	kind, ref, err := ParseAddress(string(to))
	if err != nil {
		return participant{}, err
	}
	switch kind {
	case addrModel:
		runtime, model := modelOf(to)
		return participant{Name: string(to), Runtime: runtime, Model: model}, nil
	case addrAgent:
		ag, ok := a.store.agent(ws, ref)
		if !ok {
			return participant{}, errAgentNotFound
		}
		return participant{
			Name:         ag.Name,
			Runtime:      cmp.Or(ag.Runtime, defaultRuntime),
			Model:        ag.Model,
			Effort:       ag.Effort,
			Instructions: ag.Instructions,
		}, nil
	}
	return participant{}, errNoDecider
}

func (a *app) runtimeOf(ws string, to Address) (string, bool) {
	who, err := a.participantOf(ws, to)
	return who.Runtime, err == nil
}

func (a *app) limited(ws string, to Address) bool {
	runtime, ok := a.runtimeOf(ws, to)
	return ok && !a.exec.Capacity(runtime).Free
}

func (a *app) limitedTargets(ws string) func(Address) bool {
	held := map[Address]bool{}
	read := func(f *Fallback) {
		if f == nil {
			return
		}
		if _, seen := held[f.To]; !seen {
			held[f.To] = a.limited(ws, f.To)
		}
	}
	for _, r := range a.store.allRequests(ws) {
		read(r.Fallback)
	}
	for _, b := range a.store.boards(ws) {
		for _, s := range b.Steps {
			if isFinal(s) {
				read(s.Gate.Fallback)
			}
		}
	}
	return func(to Address) bool { return held[to] }
}

func (a *app) readDiff(ctx context.Context, b Board, c Card) (DiffStat, string) {
	ctx, cancel := context.WithTimeout(ctx, deciderDiffWait)
	defer cancel()
	if !a.hasWorktree(c.ID) {
		return DiffStat{}, noBranchYet
	}
	d, err := a.exec.ReadDiff(ctx, c.ID, diffBase(b, c))
	if err != nil {
		return DiffStat{}, noDiffYet
	}
	return d, clip(d.Patch, patchChars)
}

func (a *app) setAnswering(request string, on bool) {
	if a.pl == nil {
		return
	}
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	if on {
		a.pl.answering[request] = true
		return
	}
	delete(a.pl.answering, request)
}

func (a *app) isAnswering(request string) bool {
	if a.pl == nil {
		return false
	}
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	return a.pl.answering[request]
}

func (a *app) otherQuestions(ws, card, run string) bool {
	if _, closing := a.closingOf(ws, card); closing {
		return true
	}
	for _, r := range a.store.requestsOf(ws, card) {
		if r.Kind == requestQuestion && r.Verdict == nil && (r.Run != run || a.isAnswering(r.ID)) {
			return true
		}
	}
	return false
}

func deciderRunOf(r Request) string {
	if r.Kind == requestQuestion {
		return r.DeciderRun
	}
	return r.Run
}

func setDeciderRun(r *Request, run string) {
	if r.Kind == requestQuestion {
		r.DeciderRun = run
		return
	}
	r.Run = run
}

type deciderInput struct {
	Request Request
	Card    Card
	Board   Board
	Step    Step
	Who     participant
	Thread  []Entry
	Stat    DiffStat
	Patch   string
	ForUser bool
	Place   Place
}

type promptLine func(format string, args ...any)

func writeCard(line promptLine, c Card, lands string) {
	line("## Card #%s: %s", cardNo(c), c.Title)
	if c.Text != "" {
		line("%s", c.Text)
	}
	if c.AcceptWhen != "" {
		line("Accept when: %s", c.AcceptWhen)
	}
	if len(c.Conditions) > 0 {
		line("Conditions: %s", strings.Join(c.Conditions, ", "))
	}
	if lands != "" {
		line(promptLands, lands)
	}
}

func writeChanges(line promptLine, stat DiffStat, patch string) {
	line("## Changes")
	if patch == noDiffYet || patch == noBranchYet {
		line("%s", patch)
		return
	}
	line("%d files, +%d -%d", stat.Files, stat.Added, stat.Removed)
	line("%s", patch)
}

func writeThread(line promptLine, entries []Entry) {
	tail := threadTail(entries)
	if len(tail) == 0 {
		return
	}
	line("")
	line("## Thread (oldest first)")
	for _, e := range tail {
		line("- %s", entryLine(e))
	}
}

func deciderPrompt(in deciderInput) string {
	var p strings.Builder
	line := func(format string, args ...any) {
		fmt.Fprintf(&p, format, args...)
		p.WriteByte('\n')
	}
	c, step := in.Card, in.Step
	line("%s", promptBlock)
	line("You are %s. You do not work on the card: you decide one request about it, then you stop.", in.Who.Name)
	if in.ForUser {
		line("The user did not answer in time, so you decide for the user.")
	}
	line("")
	if in.Request.Kind == requestQuestion {
		line("## Question of the agent of step %q", cmp.Or(step.Title, step.ID))
		question := cmp.Or(in.Request.Ask, c.Ask, "(no text: read the thread)")
		if in.Request.Form != nil {
			question = in.Request.Form.unanswered().markdown()
		}
		line("%s", question)
		line("")
		line("Answer it as the user would. When your answer is a guess, say so in the answer.")
	} else {
		line("## Gate at the end of step %q", cmp.Or(step.Title, step.ID))
		line("The agent of this step finished its work. Decide if the card may go on.")
		line("- approve: the card moves on along the board's main route.")
		again := "the same agent works again"
		if to, err := reviseStep(in.Board, step.ID); err == nil && to != step.ID {
			again = "the card goes back to " + to
		}
		line("- revise: %s with your notes (at most %d rounds from a decider, then the card waits for the user).", again, reviseCap)
		if back := backStepIDs(in.Board, step.ID); len(back) > 0 {
			line("- sendBack: the card goes to one of these steps: %s.", strings.Join(back, ", "))
		}
	}
	line("")
	writeCard(line, c, in.Place.Branch)
	if in.Who.Instructions != "" {
		line("")
		line("## Your instructions")
		line("%s", in.Who.Instructions)
	}
	if texts := instructionLines(in.Board, step); len(texts) > 0 {
		line("")
		line("%s", textInstructionsOther)
		for _, text := range texts {
			line("%s", text)
		}
	}
	if len(in.Who.Memory) > 0 {
		line("")
		line("## Your memory")
		for _, n := range in.Who.Memory {
			line("- %s", n.Text)
		}
	}
	if in.Request.Kind == requestGate {
		if note, ok := stepNoteOf(in.Thread, step.ID); ok {
			line("")
			line("## %s", summaryTitle(in.Board, note))
			line("%s", note.Text)
		}
		line("")
		writeChanges(line, in.Stat, in.Patch)
	}
	writeThread(line, in.Thread)
	line("")
	if in.Request.Kind == requestQuestion {
		line("Finish with factory_verdict {request: %q, verdict: \"answer\", notes: \"<your answer>\"}.", in.Request.ID)
	} else {
		line("Finish with factory_verdict {request: %q, verdict: \"approve\" | \"revise\" | \"sendBack\", step: \"<for sendBack>\", notes: \"<your reasoning>\"}. notes are required.", in.Request.ID)
	}
	return p.String()
}

func backStepIDs(b Board, step string) []string {
	var out []string
	for _, m := range b.Moves {
		if m.From == step && m.Back {
			out = append(out, m.To)
		}
	}
	return out
}

type stepNote struct {
	Text string
	From string
}

func fromTeam(by Address) bool {
	kind, _, _ := ParseAddress(string(by))
	return kind != addrSession && !isHuman(by)
}

func (e Entry) teamResult() bool { return e.Kind == entryPost && !e.Aside && fromTeam(e.By) }

func arrivalAt(entries []Entry, step string) int {
	for i, e := range slices.Backward(entries) {
		if e.Kind == entryMove && e.To == step {
			return i
		}
	}
	return -1
}

func stepNoteOf(entries []Entry, step string) (stepNote, bool) {
	users := ""
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Step != step || e.Text == "" {
			continue
		}
		if e.teamResult() {
			return stepNote{Text: clip(e.Text, threadChars)}, true
		}
		if e.Kind == entryPost && !e.Aside && isHuman(e.By) {
			users = cmp.Or(users, e.Text)
		}
	}
	if users != "" {
		return stepNote{Text: clip(users, threadChars)}, true
	}
	for i := arrivalAt(entries, step) - 1; i >= 0; i-- {
		e := entries[i]
		if e.teamResult() && e.Text != "" {
			return stepNote{Text: clip(e.Text, threadChars), From: e.Step}, true
		}
	}
	return stepNote{}, false
}

func summaryTitle(b Board, n stepNote) string {
	if n.From == "" {
		return "Summary of the step"
	}
	if s, ok := stepOf(b, n.From); ok {
		return "Summary the card arrived with, by " + roleTitle(b, s)
	}
	return "Summary the card arrived with"
}

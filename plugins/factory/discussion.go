package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/docext"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	markTalkOpened = "opened a discussion with "
	markTalkEnded  = "ended the discussion"
	markTalkOver   = "The discussion ended"

	talkNotSent    = "From the discussion, not sent with the decision: "
	talkNotDecided = "Discussed, not decided: "
	talkNoteSaved  = "The user sees the note with the buttons now. They decide; you can write it again."
)

var (
	errUserTalk   = errors.New("only the user starts, decides or ends a discussion of a card")
	errTalkGate   = errors.New("only a gate that waits for the user can be discussed")
	errTalkAbout  = fmt.Errorf("invalid_params: about has at most %d characters", maxPost)
	errTalkClosed = errors.New("this discussion is closed: decide on the page of the card")
	errTalkNoNote = errors.New("there is no note yet: ask the agent to write what you agreed")
	errTalkWay    = errors.New("invalid_params: way must be approve, return or end")
	errTalkOnly   = errors.New("only the agent that discusses a card with the user writes its note")
	errTalkPost   = errors.New("this session only discusses the card: write what you agreed with factory_discuss_result")
	errTalkEnds   = errors.New("Merge settings changed: look at the buttons again. Nothing was sent.")
)

type discussArgs struct {
	Card    string `json:"card"`
	Request string `json:"request"`
	Agent   string `json:"agent"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	About   string `json:"about"`
}

type discussReply struct {
	Card    string `json:"card"`
	Request string `json:"request"`
	Run     string `json:"run"`
	Session string `json:"session"`
}

type discussResultArgs struct {
	Note string `json:"note"`
	Next string `json:"next"`
}

type discussResultReply struct {
	Rev  int    `json:"rev"`
	Next string `json:"next"`
}

type discussionAnswerArgs struct {
	Card    string `json:"card"`
	Request string `json:"request"`
	Session string `json:"session"`
	Way     string `json:"way"`
	Step    string `json:"step"`
	Notes   string `json:"notes"`
	Rev     int    `json:"rev"`
	Shown   string `json:"shown"`
}

type talkStart struct {
	done chan struct{}
	err  error
}

func discussCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args discussArgs) (any, error) {
	args.About = strings.TrimSpace(args.About)
	switch {
	case !isRelayedUser(cmd, args.Request):
		return nil, errUserTalk
	case len([]rune(args.About)) > maxPost:
		return nil, errTalkAbout
	}
	agents, err := a.exec.Agents(ctx, cmd.WorkspaceID)
	if err != nil {
		logUI("read the agents for a discussion", err)
	}
	if args.Agent == "" && len(agents.Agents) == 0 {
		// A guest of the board may not read the agents, but the board knows its runtimes.
		args.Agent = ownRuntime(a.exec.Runtimes(ctx, cmd.WorkspaceID, ""), agentsapi.ActionDiscuss)
	}
	if args.Agent, err = talkAgent(agents, args.Agent); err != nil {
		return nil, err
	}
	return a.openTalk(ctx, cmd.WorkspaceID, args)
}

func (a *app) openTalk(ctx context.Context, ws string, args discussArgs) (discussReply, error) {
	start := &talkStart{done: make(chan struct{})}
	talk := Discussion{Run: id.New("fs"), Agent: args.Agent, Model: args.Model, Effort: args.Effort, About: args.About, At: a.now()}
	a.talks.Store(talk.Run, start)
	fresh := false
	var r Request
	c, _, err := a.store.mutateGate(ctx, ws, args.Card, func(c *Card, put func(Request) Request) error {
		var err error
		if r, err = a.gateToTalk(ws, *c, args.Request); err != nil {
			return err
		}
		if r.discussed() {
			return errNoChange
		}
		b, _ := a.store.board(ws, c.Board)
		fresh, talk.Ends = true, endsOf(b, *c)
		r.Discuss = &talk
		holdTalk(&r, a.now())
		r = put(r)
		return nil
	})
	if err != nil {
		a.talks.Delete(talk.Run)
	}
	if err := ignoreNoChange(err); err != nil {
		return discussReply{}, err
	}
	run := r.Discuss.Run
	if fresh {
		a.launchTalk(ws, c, r, start)
	} else if known, ok := a.talks.Load(run); ok {
		start = known.(*talkStart)
	} else {
		close(start.done)
	}
	select {
	case <-start.done:
	case <-ctx.Done():
		return discussReply{}, ctx.Err()
	}
	if start.err != nil {
		return discussReply{}, start.err
	}
	now, _ := a.exec.Talk(run)
	return discussReply{Card: args.Card, Request: r.ID, Run: run, Session: now.Session}, nil
}

func (a *app) gateToTalk(ws string, c Card, request string) (Request, error) {
	r, ok := a.store.openGateOf(ws, c)
	if request != "" {
		var err error
		if r, err = a.store.gateByID(ws, c, request); errors.Is(err, errRequestDecided) {
			return Request{}, a.decidedWords(ws, c.ID, request)
		} else if err != nil {
			return Request{}, err
		}
	} else if !ok {
		return Request{}, errNoOpenGate
	}
	if !talkOpenable(c, r) {
		return Request{}, errTalkGate
	}
	return r, nil
}

func (a *app) launchTalk(ws string, c Card, r Request, start *talkStart) {
	pl := a.pl
	pl.wg.Add(1)
	go func() {
		defer pl.wg.Done()
		ctx, cancel := context.WithTimeout(pl.bg, startTimeout)
		defer cancel()
		if err := a.startTalk(ctx, ws, c, r); err != nil {
			start.err = fmt.Errorf("The discussion didn't open: %w. #%s waits as before.", err, cardNo(c))
			if pl.bg.Err() == nil {
				a.dropTalk(ctx, ws, r)
			}
		}
		a.talks.Delete(r.Discuss.Run)
		close(start.done)
		a.poke(ws)
	}()
}

func (a *app) startTalk(ctx context.Context, ws string, c Card, r Request) error {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return err
	}
	step, _ := stepOf(b, r.Step)
	in := talkInput{
		Card: c, Board: b, Step: step, Cut: r.cutNow(c, b).Cut, About: r.Discuss.About, Lands: landsIn(c, b),
		Thread: a.tl.list(ws, c.ID, 0, tailEntries), Docs: a.stepDocs(ctx, ws, c, step.ID), Places: r.backPlaces(a.returnsOf(ws, b, c, step.ID, true)),
	}
	in.Pages = a.pageTexts(ws, c, in.Docs)
	in.Stat, in.Patch = a.readDiff(ctx, b, c)
	tree := ""
	if a.reviewTree != nil {
		tree, _ = a.reviewTree(c.ID)
	}
	if tree == "" && startBase(c, b) != "" {
		place, err := a.openBase(ctx, ws, c, b)
		if err != nil {
			return err
		}
		tree = place.Path
	}
	talk := a.talkCopy(ws, b, c, r)
	_, err := a.exec.StartStep(ctx, StepStart{
		Workspace: ws,
		Card:      c.ID,
		Ref:       talk.Card,
		Step:      step.ID,
		Title:     talkTitle(c),
		Model:     r.Discuss.Model,
		Effort:    r.Discuss.Effort,
		Prompt:    discussPrompt(in),
		Repo:      b.Repo,
		Worktree:  tree,
		Run:       r.Discuss.Run,
		Runtime:   r.Discuss.Agent,
		Talk:      &talk,
	})
	if err != nil {
		return err
	}
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: r.Step, Text: markTalkOpened + agentsapi.AgentName(r.Discuss.Agent), Run: r.Discuss.Run}})
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: mark the discussion of card #%s: %v\n", cardNo(c), err)
	}
	return nil
}

// pageTexts gives the text of each HTML page of the card: the documents of the
// gate and the newest version of every other one.
func (a *app) pageTexts(ws string, c Card, docs []shownDoc) []pageCopy {
	var out []pageCopy
	add := func(page, file string) {
		if file == "" || docext.Kind(file) != docext.KindArtifact || slices.ContainsFunc(out, func(p pageCopy) bool { return p.Page == page }) {
			return
		}
		text, err := a.dossiers.PageText(ws, c.ID, file)
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: the text of a page of card #%s: %v\n", cardNo(c), err)
			return
		}
		out = append(out, pageCopy{Page: page, Text: text})
	}
	for _, d := range docs {
		add(d.source(), d.Path)
	}
	for _, d := range a.dossiers.Of(ws, c.ID).Documents {
		if v, ok := d.Newest(); ok {
			add(v.Origin.Path, a.dossiers.Path(ws, c.ID, v))
		}
	}
	return out
}

func talkTitle(c Card) string { return "#" + cardNo(c) + " Discussion" }

func (a *app) talkCopy(ws string, b Board, c Card, r Request) agentsapi.CardDiscussion {
	step, _ := stepOf(b, r.Step)
	d, places := *r.Discuss, r.backPlaces(a.returnsOf(ws, b, c, r.Step, true))
	out := agentsapi.CardDiscussion{
		Card: cardRef(c, b, step), Request: r.ID, Rev: d.Rev, Note: d.Note, Next: d.Next,
		Wait: "#" + cardNo(c) + " waits at " + titleOf(step) + " · " + a.onlyDecide(), Places: places.Main, Earlier: places.Earlier,
	}
	if r.Fallback != nil {
		out.Wait = "#" + cardNo(c) + " waits at " + titleOf(step) + " · Timer paused"
		if least := min(r.Fallback.After, talkGrace); r.PausedLeft < least {
			out.After = "If you end the chat now, " + a.shortName(ws, r.Fallback.To) + " can decide in " + waitText(least) + "."
		}
	}
	if d.Next != nextApprove {
		out.Next, _ = agentsapi.ReturnTo(places.Main, places.Earlier, d.Next)
	}
	approve := "Approve #" + cardNo(c)
	if r.Cut != nil && r.Cut.End {
		approve, _ = r.Cut.answered(verdictApprove)
	}
	if r.Cut != nil {
		f := a.cutFacts(b, c, r)
		out.Shown = f.Cut.targetMark()
		if f.Cut.Base != r.Cut.Base {
			out.Lines = append(out.Lines, agentsapi.DecisionLine{Text: textCutMoved + f.lands(), Tone: toneWarning})
		}
	}
	if isFinal(step) {
		end := a.decisionEnd(ws, b, c)
		approve, out.Lines = a.endLines(ws, b, c)
		out.Shown = end.Shown
		if now := endsOf(b, c); now != d.Ends {
			text := textEndsChanged
			if now != endsPR {
				text = textEndsLands
			}
			out.Lines = append([]agentsapi.DecisionLine{{Text: text, Tone: toneWarning}}, out.Lines...)
		}
	}
	out.Ways = talkWays(approve, out.Next)
	if d.Note == "" {
		out.Ways = out.Ways[len(out.Ways)-1:]
	}
	return out
}

func (a *app) talkOver(ws string, b Board, c Card, r Request) string {
	no, v := "#"+cardNo(c), r.Verdict
	if r.undecided() {
		return no + " left this gate. The discussion is closed."
	}
	who := a.whoDid(ws, v.By)
	if !isHuman(v.By) {
		who = upperFirst(who)
	}
	line := who + " sent " + no + " back to " + titleOfStep(b, cmp.Or(v.To, r.Step))
	if v.Kind == verdictApprove {
		line = who + " approved " + no
	}
	at := " at " + v.At.In(time.Local).Format(clockLayout)
	if r.Discuss.Here {
		return line + at
	}
	return line + " on the card" + at + ". The discussion is closed."
}

func (a *app) talkOfCaller(ctx context.Context, cmd pluginsdk.CommandRun) (string, bool) {
	if a.runOf == nil || cmd.Caller == "" {
		return "", false
	}
	run, _ := a.runOf(ctx, cmd.WorkspaceID, cmd.Caller)
	_, ok := a.exec.Talk(run)
	return run, ok
}

func (a *app) requestOfTalk(ws, run string) (Request, bool) {
	for _, r := range a.store.allRequests(ws) {
		if r.Discuss != nil && r.Discuss.Run == run {
			return r, true
		}
	}
	return Request{}, false
}

func discussResultCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args discussResultArgs) (any, error) {
	run, ok := a.talkOfCaller(ctx, cmd)
	if !ok {
		return nil, errTalkOnly
	}
	ws := cmd.WorkspaceID
	r, ok := a.requestOfTalk(ws, run)
	if !ok {
		return nil, errTalkClosed
	}
	if err := a.tl.load(ctx, ws, r.Card); err != nil {
		return nil, err
	}
	been := stepsBeen(a.tl.list(ws, r.Card, 0, a.tl.count(ws, r.Card)))
	var out discussResultReply
	_, _, err := a.store.mutateGate(ctx, ws, r.Card, func(c *Card, put func(Request) Request) error {
		cur, _ := a.store.request(ws, r.ID)
		if !cur.discussed() || cur.Discuss.Run != run || cur.Discuss.Ending {
			return errTalkClosed
		}
		b, _ := a.store.board(ws, c.Board)
		if err := checkNote(args.Note, args.Next, func(step string) bool { return cur.backAt(step) && mayReturn(b, cur.Step, step, true, been) }); err != nil {
			return err
		}
		d := cur.Discuss
		d.Note, d.Next, d.Rev, d.NoteAt = strings.TrimSpace(args.Note), args.Next, d.Rev+1, a.now()
		out = discussResultReply{Rev: d.Rev, Next: talkNoteSaved}
		put(cur)
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.settleTalks(ctx, ws)
	return out, nil
}

func discussionAnswerCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args discussionAnswerArgs) (any, error) {
	if !isRelayedUser(cmd, args.Request) {
		return nil, errUserTalk
	}
	ws := cmd.WorkspaceID
	kind, ok := map[string]string{agentsapi.WayApprove: verdictApprove, backlogapi.WayReturn: verdictSendBack, agentsapi.WayEndTalk: ""}[args.Way]
	switch {
	case !ok:
		return nil, errTalkWay
	case len([]rune(args.Notes)) > maxText:
		return nil, errNotesLong
	}
	pick := func(c Card) (Request, error) {
		r, err := a.store.gateByID(ws, c, args.Request)
		switch {
		case errors.Is(err, errRequestDecided):
			return Request{}, a.decidedWords(ws, c.ID, args.Request)
		case err != nil:
			return Request{}, err
		case !r.discussed():
			return Request{}, errTalkClosed
		}
		b, _ := a.store.board(ws, c.Board)
		if err := a.mayAnswer(ctx, ws, b, r); err != nil {
			return Request{}, err
		}
		d := r.Discuss
		if now, _ := a.exec.Talk(d.Run); now.Session != args.Session {
			return Request{}, errTalkClosed
		}
		if kind == "" {
			d.Ending = true
			return r, nil
		}
		switch {
		case d.Rev == 0:
			return Request{}, errTalkNoNote
		case args.Rev != d.Rev:
			return Request{}, d.moved()
		case kind == verdictApprove && onFinal(b, c) && args.Shown != a.endOf(ws, b, c).mark():
			return Request{}, errTalkEnds
		case kind == verdictApprove && r.Cut != nil && args.Shown != r.cutNow(c, b).Cut.targetMark():
			return Request{}, errGateChanged
		}
		d.Used, d.Here = true, true
		return r, nil
	}
	if kind == "" {
		return a.askEndTalk(ctx, ws, args.Card, pick)
	}
	reply, err := a.settle(ctx, ws, args.Card, actOf(cmd), pick, func(r Request) Verdict {
		return Verdict{Kind: kind, To: args.Step, Notes: cmp.Or(strings.TrimSpace(args.Notes), r.Discuss.Note), By: actorOf(ctx), At: a.now()}
	})
	if err != nil {
		return nil, err
	}
	a.settleTalks(ctx, ws)
	return reply, nil
}

func (a *app) askEndTalk(ctx context.Context, ws, card string, pick func(Card) (Request, error)) (any, error) {
	var out Request
	_, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		r, err := pick(*c)
		if err != nil {
			return err
		}
		out = put(r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.settleTalks(ctx, ws)
	return a.standing(ws, card, out.ID)
}

func (a *app) settleTalks(ctx context.Context, ws string) {
	ctx = pluginsdk.AsPlugin(ctx, "the discussions of all cards are settled together")
	a.talkMu.Lock()
	defer a.talkMu.Unlock()
	for _, r := range a.store.requestsWhere(ws, func(r Request) bool { return r.Discuss != nil && !r.Discuss.Over }) {
		if err := a.settleTalk(ctx, ws, r); ignoreNoChange(err) != nil {
			fmt.Fprintf(os.Stderr, "factory: settle the discussion of card %s: %v\n", r.Card, err)
		}
	}
}

func (a *app) settleTalk(ctx context.Context, ws string, r Request) error {
	run := r.Discuss.Run
	_, starting := a.talks.Load(run)
	now, _ := a.exec.Talk(run)
	c, ok := a.store.card(ws, r.Card)
	if !ok {
		return a.exec.Stop(ctx, run)
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	switch talkAct(r, now, starting, talkOpenable(c, r) && a.store.cardOpen(ws, c.ID)) {
	case talkGone:
		a.dropTalk(ctx, ws, r)
	case talkClose:
		if err := a.exec.Stop(ctx, run); err != nil {
			return err
		}
		return a.endTalk(ctx, ws, c, r, now)
	case talkEnd:
		return a.endTalk(ctx, ws, c, r, now)
	case talkStop:
		return a.closeTalk(ctx, ws, b, c, r, now)
	case talkKeep:
		return a.sendTalk(ctx, run, a.talkCopy(ws, b, c, r))
	}
	return nil
}

func (a *app) sendTalk(ctx context.Context, run string, talk agentsapi.CardDiscussion) error {
	raw, err := json.Marshal(talk)
	if err != nil || a.talkSent[run] == string(raw) {
		return err
	}
	if err := a.exec.SetTalk(ctx, run, talk); err != nil {
		return err
	}
	if a.talkSent == nil {
		a.talkSent = map[string]string{}
	}
	a.talkSent[run] = string(raw)
	return nil
}

func (a *app) dropTalk(ctx context.Context, ws string, r Request) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if err := a.freeGate(ctx, ws, r, func(*Request) {}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: free the gate of card %s: %v\n", r.Card, err)
	}
	if err := a.exec.Stop(ctx, r.Discuss.Run); err != nil {
		fmt.Fprintf(os.Stderr, "factory: stop run %s: %v\n", r.Discuss.Run, err)
	}
}

func (a *app) freeGate(ctx context.Context, ws string, r Request, prep func(*Request)) error {
	_, _, err := a.store.mutateGate(ctx, ws, r.Card, func(_ *Card, put func(Request) Request) error {
		cur, ok := a.store.request(ws, r.ID)
		if !ok || !cur.discussed() || cur.Discuss.Run != r.Discuss.Run {
			return errNoChange
		}
		cur.Discuss = nil
		prep(&cur)
		resumeTimer(&cur, a.now())
		put(cur)
		return nil
	})
	return ignoreNoChange(err)
}

func (a *app) endTalk(ctx context.Context, ws string, c Card, r Request, now TalkNow) error {
	if err := a.postTalk(ctx, ws, c, r, now, talkNotDecided); err != nil {
		return err
	}
	if err := a.freeGate(ctx, ws, r, endHold); err != nil {
		return err
	}
	delete(a.talkSent, r.Discuss.Run)
	mark := Entry{Kind: entryMark, By: userLocal, Step: r.Step, Text: markTalkOver, Run: r.Discuss.Run}
	if r.Discuss.Ending {
		mark.Text = markTalkEnded
	}
	_, err := a.record(ctx, ws, c, []Entry{mark})
	return err
}

func (a *app) closeTalk(ctx context.Context, ws string, b Board, c Card, r Request, now TalkNow) error {
	run := r.Discuss.Run
	if !r.Discuss.Used {
		lead := talkNotSent
		if r.undecided() {
			lead = talkNotDecided
		}
		if err := a.postTalk(ctx, ws, c, r, now, lead); err != nil {
			return err
		}
	}
	if now.Started && !now.Ended {
		step, ok := stepOf(b, r.Step)
		if !ok {
			step.ID = r.Step
		}
		over := agentsapi.CardDiscussion{Card: cardRef(c, b, step), Request: r.ID, Over: a.talkOver(ws, b, c, r)}
		if err := a.exec.SetTalk(ctx, run, over); err != nil {
			fmt.Fprintf(os.Stderr, "factory: tell the discussion of card #%s that it is over: %v\n", cardNo(c), err)
		}
	}
	if err := a.exec.Stop(ctx, run); err != nil {
		return err
	}
	delete(a.talkSent, run)
	_, _, err := a.store.mutateGate(ctx, ws, r.Card, func(_ *Card, put func(Request) Request) error {
		cur, ok := a.store.request(ws, r.ID)
		if !ok || cur.Discuss == nil || cur.Discuss.Run != run || cur.Discuss.Over {
			return errNoChange
		}
		cur.Discuss.Over = true
		put(cur)
		return nil
	})
	return err
}

func (a *app) postTalk(ctx context.Context, ws string, c Card, r Request, now TalkNow, lead string) error {
	d := r.Discuss
	if d.Note == "" {
		return nil
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return err
	}
	if slices.ContainsFunc(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), func(e Entry) bool { return e.Kind == entryPost && e.Run == d.Run }) {
		return nil
	}
	_, err := a.tl.append(ctx, ws, c.ID, Entry{Kind: entryPost, By: Address(addrSession + ":" + cmp.Or(now.Session, sessionAgent)), From: talkTitle(c), Step: r.Step, Text: lead + d.Note, Run: d.Run, Aside: true})
	return err
}

func (a *app) decisionDiscuss(c Card, r Request) *agentsapi.DecisionDiscuss {
	switch {
	case !talkOpenable(c, r):
		return nil
	case !r.discussed():
		return &agentsapi.DecisionDiscuss{Can: true}
	}
	d := r.Discuss
	now, _ := a.exec.Talk(d.Run)
	return &agentsapi.DecisionDiscuss{Open: true, Session: now.Session, At: d.At, Line: talkWords(d.Agent, d.state(now)), Note: d.Note, Next: d.Next, Rev: d.Rev}
}

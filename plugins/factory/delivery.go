package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/texts"
)

var (
	errUserOnlyAsk  = errors.New("only the user asks an agent about a post")
	errAskNoPost    = errors.New("invalid_params: post is not a post of the user on this card")
	errAskNoRun     = errors.New("invalid_params: run is not a session of this card that can answer")
	errAskCardEnded = errors.New("this card is closed: nobody works on it")
)

type threadAskArgs struct {
	Card    string `json:"card"`
	Post    string `json:"post"`
	Run     string `json:"run"`
	Request string `json:"request,omitempty"`
}

func threadAskCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args threadAskArgs) (any, error) {
	if !isRelayedUser(cmd, args.Request) {
		return nil, errUserOnlyAsk
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	switch {
	case !ok:
		return nil, errCardNotFound
	case closed(c.State):
		return nil, errAskCardEnded
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return nil, err
	}
	post, ok := a.postOf(ws, c.ID, args.Post)
	if !ok || !isHuman(post.By) {
		return nil, errAskNoPost
	}
	act := actOf(cmd)
	if c.acts.state(act) != "" {
		return newPostReply(post), nil
	}
	r, atGate := a.userGate(ws, c)
	if args.Request != "" {
		asked, err := a.store.gateByID(ws, c, args.Request)
		if err != nil {
			return nil, err
		}
		r, atGate = asked, isHuman(asked.To)
	}
	to, err := a.askTarget(ws, c, args.Run)
	if err != nil {
		return nil, err
	}
	reply := newPostReply(post)
	wakes, err := a.askOnce(ctx, ws, c, post, cmp.Or(act, id.New(actPrefix)), to, r.ID, atGate)
	if err != nil {
		return nil, err
	}
	a.actDone(ctx, ws, c.ID, act)
	return reply, a.tryWakes(ctx, ws, wakes, reply)
}

func (a *app) askOnce(ctx context.Context, ws string, c Card, post Entry, act string, to wakeTarget, request string, atGate bool) ([]heldWake, error) {
	defer a.postingOn(c.ID)()
	if slices.ContainsFunc(a.store.wakeList(ws), func(w heldWake) bool { return w.Post == post.ID && w.Run == to.run }) {
		return nil, nil
	}
	d, ok := a.store.delivery(ws, c.ID, post.ID)
	if !ok {
		d = delivery{Post: post.ID, Card: c.ID, Step: post.Step, At: post.At}
	}
	d.Request = ""
	if atGate {
		d.Request = request
	}
	return a.askAgents(ctx, ws, c, post, act, d, []wakeTarget{to}, atGate)
}

func (a *app) postByUser(ctx context.Context, ws string, c Card, b Board, post string, args threadPostArgs) (any, error) {
	if args.Quiet {
		entry, err := a.quietPost(ctx, ws, c, Entry{ID: post, Text: args.Text})
		if err != nil {
			return nil, err
		}
		return newPostReply(entry), nil
	}
	r, atGate := a.userGate(ws, c)
	to, asks, err := a.addressee(ctx, ws, b, args.Text, actorOf(ctx), nil)
	switch {
	case err != nil:
		return nil, err
	case asks:
		step := c.Step
		if atGate {
			step = r.Step
		}
		return a.askPerson(ctx, ws, c, Entry{ID: post, By: actorOf(ctx), Step: step, Text: args.Text}, to, "")
	case atGate:
		return a.postAtGate(ctx, ws, c, b, r, Entry{ID: post, Text: args.Text}, "", false)
	}
	targets := a.store.mentions(ws, c, b, args.Text, actorOf(ctx))
	reply, err := a.postAndWake(ctx, ws, c, Entry{ID: post, Step: c.Step, Text: args.Text}, targets, "", false)
	if err != nil {
		return nil, err
	}
	if reply.Entry.NoWake == "" {
		reply.Queued = a.queueFor(ctx, ws, c.ID, targets, actorOf(ctx))
	}
	return reply, nil
}

func (a *app) quietPost(ctx context.Context, ws string, c Card, post Entry) (Entry, error) {
	_, post.Aside = a.userGate(ws, c)
	post.Step = c.Step
	reply, err := a.postAndWake(ctx, ws, c, post, nil, "", false)
	if err != nil {
		return Entry{}, err
	}
	return reply.Entry, nil
}

func (a *app) postAtGate(ctx context.Context, ws string, c Card, b Board, r Request, post Entry, run string, pause bool) (*threadPostReply, error) {
	noKey := mayWake(ctx, "") != nil
	targets := slices.DeleteFunc(a.store.mentions(ws, c, b, post.Text, actorOf(ctx)), func(t wakeTarget) bool { return t.run == "" && !noKey })
	if run != "" {
		to, err := a.askTarget(ws, c, run)
		if err != nil {
			return nil, err
		}
		targets = []wakeTarget{to}
	}
	if len(targets) == 0 && (pause || !noKey) {
		if t, ok := a.senderOf(ws, c, r); ok {
			targets = append(targets, t)
		}
	}
	request := ""
	if isHuman(r.To) {
		request = r.ID
	}
	post.Step, post.Aside = r.Step, true
	return a.postAndWake(ctx, ws, c, post, targets, request, pause)
}

func (a *app) postAndWake(ctx context.Context, ws string, c Card, post Entry, targets []wakeTarget, request string, pause bool) (*threadPostReply, error) {
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return nil, err
	}
	reply, wakes, err := a.postOnce(ctx, ws, c, post, targets, request, pause)
	if err != nil {
		return nil, err
	}
	return reply, a.tryWakes(ctx, ws, wakes, reply)
}

func (a *app) postOnce(ctx context.Context, ws string, c Card, post Entry, targets []wakeTarget, request string, pause bool) (*threadPostReply, []heldWake, error) {
	defer a.postingOn(c.ID)()
	post.Kind, post.By = entryPost, actorOf(ctx)
	if old, ok := a.postedTwice(ws, c.ID, request, post); ok {
		return newPostReply(old), nil, nil
	}
	if now, ok := a.store.card(ws, c.ID); ok {
		if err := mayChange(ctx, now.Board, contract.RightBoardAct); err != nil {
			return nil, nil, err
		}
	}
	if len(targets) > 0 {
		if err := mayWake(ctx, "Waking "+a.targetNames(ws, c, targets)); err != nil {
			post.NoWake, targets, pause = "Posted. "+err.Error(), nil, false
		}
	}
	entry, err := a.tl.append(ctx, ws, c.ID, post)
	if err != nil {
		return nil, nil, err
	}
	d, again := a.store.delivery(ws, c.ID, entry.ID)
	if again {
		targets = d.waiting()
	} else {
		d = delivery{Post: entry.ID, Card: c.ID, Step: entry.Step, Request: request, At: entry.At}
	}
	wakes, err := a.askAgents(ctx, ws, c, entry, "", d, targets, pause)
	return newPostReply(entry), wakes, err
}

func (a *app) askAgents(ctx context.Context, ws string, c Card, post Entry, act string, d delivery, targets []wakeTarget, pause bool) ([]heldWake, error) {
	for _, t := range targets {
		if t.run != "" {
			d.ask(t, a.now())
		}
	}
	if err := a.store.putDelivery(ctx, ws, d); err != nil {
		return nil, err
	}
	wakes, err := a.holdWakes(ctx, ws, c, poster{by: actorOf(ctx), tracked: true}, post, act, targets)
	if err != nil {
		return nil, err
	}
	if d.Request != "" && (pause || len(wakes) > 0) {
		a.waitForReply(ctx, ws, c.ID, d.Request, d.Post)
	}
	return wakes, nil
}

// targetNames names who a post was for as the thread writes it: by the role on this board, or by the agent.
func (a *app) targetNames(ws string, c Card, targets []wakeTarget) string {
	b, _ := a.store.board(ws, c.Board)
	names := make([]string, 0, len(targets))
	for _, t := range targets {
		s, _ := stepOf(b, t.step)
		r, _ := roleOf(b, s.Role)
		names = append(names, "@"+cmp.Or(r.Title, a.whoName(ws, t.agent), "an agent"))
	}
	return texts.And(slices.Compact(names))
}

func (a *app) holdWakes(ctx context.Context, ws string, c Card, p poster, post Entry, act string, targets []wakeTarget) ([]heldWake, error) {
	var out []heldWake
	for _, t := range targets {
		if t.run == "" {
			continue
		}
		key := wakeID(post.ID, t.run, act)
		if held, ok := a.store.wake(ws, key); ok {
			out = append(out, held)
			continue
		}
		w := heldWake{ID: key, Card: c.ID, Run: t.run, Agent: t.agent, Text: wakeText(c, p, post.Text), At: a.now(), Mention: true, From: p.run}
		if p.tracked {
			w.Post = post.ID
		}
		if err := a.store.putWake(ctx, ws, w); err != nil {
			return out, err
		}
		out = append(out, w)
	}
	return out, nil
}

func (a *app) tryWakes(ctx context.Context, ws string, wakes []heldWake, reply *threadPostReply) error {
	for _, w := range wakes {
		delivered, err := a.tryWake(ctx, ws, w)
		switch {
		case err != nil:
			return err
		case delivered:
			reply.Woke = append(reply.Woke, w.Agent)
		default:
			reply.Held = append(reply.Held, w.Agent)
		}
	}
	return nil
}

func (a *app) tryWake(ctx context.Context, ws string, w heldWake) (bool, error) {
	if _, busy := a.waking.LoadOrStore(w.ID, true); busy {
		return false, nil
	}
	defer a.waking.Delete(w.ID)
	if now, ok := a.store.wake(ws, w.ID); !ok || now.Sent != nil {
		return true, nil
	}
	return a.deliverOrHold(ctx, ws, w)
}

func (a *app) queueFor(ctx context.Context, ws, card string, targets []wakeTarget, by Address) string {
	queued := ""
	for _, t := range targets {
		if t.run != "" {
			continue
		}
		if _, _, err := a.advance(ctx, ws, card, t.step, by, mentionWhy); err != nil {
			fmt.Fprintf(os.Stderr, "factory: queue card %s for %s: %v\n", card, t.step, err)
			continue
		}
		queued = t.step
	}
	return queued
}

func (a *app) postingOn(card string) func() {
	l, _ := a.posting.LoadOrStore(card, &sync.Mutex{})
	lock := l.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

func (a *app) postedTwice(ws, card, request string, post Entry) (Entry, bool) {
	if !post.Aside {
		return Entry{}, false
	}
	for _, d := range a.store.deliveriesOf(ws, card) {
		if d.Request != request || a.now().Sub(d.At) >= postTwice {
			continue
		}
		if e, ok := a.postOf(ws, card, d.Post); ok && e.Text == post.Text && e.By == post.By {
			return e, true
		}
	}
	return Entry{}, false
}

func (a *app) postOf(ws, card, post string) (Entry, bool) {
	entries := a.tl.list(ws, card, 0, a.tl.count(ws, card))
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == post && e.Kind == entryPost })
	if i < 0 {
		return Entry{}, false
	}
	return entries[i], true
}

func (a *app) userGate(ws string, c Card) (Request, bool) {
	r, ok := a.store.waitingGate(ws, c)
	return r, ok && isHuman(r.To)
}

func (a *app) askable(ws string, c Card) []pastRun {
	at := c.atWork()
	return slices.DeleteFunc(append(a.store.openRuns(ws, c.ID), a.store.endedRuns(ws, c)...), func(p pastRun) bool { return at.seat(p.Seat) != nil })
}

func (a *app) askTarget(ws string, c Card, run string) (wakeTarget, error) {
	runs := a.askable(ws, c)
	i := slices.IndexFunc(runs, func(p pastRun) bool { return p.Run == run })
	if i < 0 {
		return wakeTarget{}, errAskNoRun
	}
	return runs[i].target(), nil
}

func (a *app) senderOf(ws string, c Card, r Request) (wakeTarget, bool) {
	runs := a.askable(ws, c)
	if c.StepEndedRun != "" {
		run, ok := endedRun(c, runs)
		return run.target(), ok
	}
	i := slices.IndexFunc(runs, func(p pastRun) bool { return p.Agent == r.From && !isHuman(r.From) })
	if i < 0 {
		return wakeTarget{}, false
	}
	return runs[i].target(), true
}

func (a *app) waitForReply(ctx context.Context, ws, card, request, post string) {
	now := a.now()
	_, _, err := a.store.mutateGate(ctx, ws, card, func(_ *Card, put func(Request) Request) error {
		r, ok := a.store.request(ws, request)
		if !ok || r.Verdict != nil || !isHuman(r.To) {
			return errNoChange
		}
		if r.Deadline != nil {
			r.PausedLeft = max(0, r.Deadline.Sub(now))
			r.Deadline, r.Paused = nil, true
		}
		if !slices.Contains(r.WaitsOn, post) {
			r.WaitsOn = append(r.WaitsOn, post)
		}
		put(r)
		return nil
	})
	if ignoreNoChange(err) != nil {
		fmt.Fprintf(os.Stderr, "factory: stop the gate timer of card %s: %v\n", card, err)
	}
}

func (a *app) timersGoOn(ctx context.Context, ws, card string, anyPost bool) {
	now := a.now()
	ready := func() []Request {
		deliveries, held := a.store.deliveriesOf(ws, card), a.store.wakeList(ws)
		waits := func(post, run string) bool {
			return slices.ContainsFunc(held, func(w heldWake) bool { return w.Post == post && w.Run == run })
		}
		return slices.DeleteFunc(a.store.requestsOf(ws, card), func(r Request) bool {
			return r.Kind != requestGate || r.Verdict != nil || !r.Paused || len(r.WaitsOn) == 0 && (!anyPost || r.discussed()) || !timerGoesOn(r, deliveries, waits)
		})
	}
	if len(ready()) == 0 {
		return
	}
	_, _, err := a.store.mutateGate(ctx, ws, card, func(_ *Card, put func(Request) Request) error {
		again := ready()
		for _, r := range again {
			r.WaitsOn = nil
			resumeTimer(&r, now)
			put(r)
		}
		if len(again) == 0 {
			return errNoChange
		}
		return nil
	})
	if ignoreNoChange(err) != nil {
		fmt.Fprintf(os.Stderr, "factory: resume the gate timer of card %s: %v\n", card, err)
	}
}

func (a *app) settleWake(ctx context.Context, ws string, w heldWake, outcome, why string, got bool) {
	if w.Post != "" {
		err := a.store.mutateDelivery(ctx, ws, w.Card, w.Post, func(d *delivery) { d.settle(w.Run, outcome, why, got, a.now()) })
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: keep the outcome of a post on card %s: %v\n", w.Card, err)
			return
		}
	}
	a.dropWake(ctx, ws, w)
	if w.Post != "" {
		a.timersGoOn(ctx, ws, w.Card, false)
	}
}

func (a *app) wasSent(w heldWake) bool {
	now, _ := a.sending.Load(w.ID)
	return now == true || w.Sent != nil
}

func (a *app) notHanded(ctx context.Context, ws string, w heldWake, why string) {
	err := a.store.mutateDelivery(ctx, ws, w.Card, w.Post, func(d *delivery) {
		if to := d.to(w.Run); to != nil && to.Outcome == gotHanded {
			to.Outcome, to.Why, to.Got, to.At = gotFailed, why, false, a.now()
		}
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: keep the outcome of a post on card %s: %v\n", w.Card, err)
	}
}

func (a *app) closeWake(ctx context.Context, ws string, w heldWake) {
	sending, taken := a.sending.LoadOrStore(w.ID, false)
	if !taken {
		defer a.sending.Delete(w.ID)
	}
	w, ok := a.store.wake(ws, w.ID)
	if !ok {
		return
	}
	if taken && sending == true || w.Sent != nil {
		a.settleWake(ctx, ws, w, gotHanded, "", true)
		return
	}
	a.settleWake(ctx, ws, w, "", "", false)
}

func (a *app) closedAsk(ctx context.Context, ws string, w heldWake) bool {
	d, ok := a.store.delivery(ws, w.Card, w.Post)
	if !ok {
		return false
	}
	if to := d.to(w.Run); to == nil || to.Outcome != "" {
		a.dropWake(ctx, ws, w)
		return true
	}
	r, ok := a.store.request(ws, d.Request)
	if !ok || r.Verdict == nil {
		return false
	}
	a.closeWake(ctx, ws, w)
	return true
}

func (a *app) closeAsks(ctx context.Context, ws, card string) {
	for _, w := range a.store.wakeList(ws) {
		if w.Card == card && w.Post != "" {
			a.closedAsk(ctx, ws, w)
		}
	}
}

func (a *app) endedAsk(ctx context.Context, ws, card, run string) {
	for _, w := range a.store.wakeList(ws) {
		if w.Card == card && w.Run == run && a.wasSent(w) {
			a.closeWake(ctx, ws, w)
		}
	}
}

func (a *app) answeredBy(ctx context.Context, ws, card, run string) {
	if run != "" {
		for _, w := range a.store.wakeList(ws) {
			if w.Card == card && w.Run == run && a.wasSent(w) {
				a.settleWake(ctx, ws, w, gotReplied, "", true)
			}
		}
		for _, d := range a.store.deliveriesOf(ws, card) {
			if to := d.to(run); to == nil || !to.Got || to.Outcome != gotHanded && to.Outcome != gotFailed {
				continue
			}
			err := a.store.mutateDelivery(ctx, ws, card, d.Post, func(d *delivery) { d.settle(run, gotReplied, "", true, a.now()) })
			if err != nil {
				fmt.Fprintf(os.Stderr, "factory: keep the reply on card %s: %v\n", card, err)
			}
		}
	}
	a.timersGoOn(ctx, ws, card, true)
}

func (a *app) markTold(ctx context.Context, ws string, cl claim, told comments) {
	mark := func(posts []Entry, set func(*delivery)) {
		for _, e := range posts {
			if err := a.store.mutateDelivery(ctx, ws, cl.Card, e.ID, set); err != nil {
				fmt.Fprintf(os.Stderr, "factory: keep who got a post on card %s: %v\n", cl.Card, err)
			}
		}
	}
	mark(told.In, func(d *delivery) { d.Included = cl.Step })
	mark(told.Left, func(d *delivery) { d.Pointed = cl.Step })
}

func (st *workspaceState) keepDelivery(d delivery) {
	if st.sent[d.Card] == nil {
		st.sent[d.Card] = map[string]delivery{}
	}
	st.sent[d.Card][d.Post] = d
}

func (s *store) delivery(ws, card, post string) (delivery, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return delivery{}, false
	}
	d, ok := st.sent[card][post]
	return d.clone(), ok
}

func (s *store) deliveriesOf(ws, card string) map[string]delivery {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := maps.Clone(st.sent[card])
	for post, d := range out {
		out[post] = d.clone()
	}
	return out
}

func (s *store) putDelivery(ctx context.Context, ws string, d delivery) error {
	if err := s.ensure(ctx, ws); err != nil {
		return err
	}
	defer s.lock(ws)()
	return s.putDeliveryLocked(ctx, ws, d)
}

func (s *store) mutateDelivery(ctx context.Context, ws, card, post string, fn func(*delivery)) error {
	defer s.lock(ws)()
	d, ok := s.delivery(ws, card, post)
	if !ok {
		return nil
	}
	fn(&d)
	return s.putDeliveryLocked(ctx, ws, d)
}

func (s *store) putDeliveryLocked(ctx context.Context, ws string, d delivery) error {
	if err := s.h.StorageSet(ctx, deliveryPrefix(ws, d.Card)+d.Post, d); err != nil {
		return err
	}
	s.mu.Lock()
	s.state[ws].keepDelivery(d.clone())
	s.mu.Unlock()
	s.touched(ws, d.Card, "")
	return nil
}

func deliveryPrefix(ws, card string) string {
	prefix := "delivery/" + ws + "/"
	if card == "" {
		return prefix
	}
	return prefix + card + "/"
}

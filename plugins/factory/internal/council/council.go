package council

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"clubmate/pkg/id"
)

const (
	keepTimeout = 25 * time.Second
	mostPasses  = 3

	startPrefix = "seat/"
	mendPrefix  = "talkmend/"
	roundPrefix = "talkround/"
)

var (
	ErrNoChange  = errors.New("no change")
	ErrOver      = errors.New("this discussion is over, stop here")
	ErrNotOpen   = errors.New("this round is not open")
	ErrNotAsked  = errors.New("this round has not asked you yet, wait for its prompt")
	ErrNotSeated = errors.New("only an agent that sits in this discussion speaks in it")
	ErrTwice     = errors.New("your answer is in already")
	ErrHidden    = errors.New("the answers of this round are hidden until all are in")
	ErrGone      = errors.New("its session is gone")
	ErrNotNow    = errors.New("not now")
)

type Runner struct {
	owner  Owner
	texts  Texts
	now    func() time.Time
	launch Launch
	mu     sync.Mutex
	mended map[string]int
}

type Heard struct {
	Round int `json:"round"`
	Waits int `json:"waits"`
}

func New(owner Owner, h Storage, now func() time.Time, launch Launch) *Runner {
	return &Runner{owner: owner, texts: NewTexts(h), now: now, launch: launch, mended: map[string]int{}}
}

func StartKey(run string) string { return startPrefix + run }

func (r *Runner) Tick(ctx context.Context, ref Ref, rule LimitRule) error {
	c, ok := r.owner.Read(ref)
	if !ok || !c.Open() {
		return nil
	}
	switch {
	case c.Talk != nil && !r.isMended(c):
		r.launch(ref.Workspace, mendPrefix+c.ID, func(ctx context.Context) error { return r.mend(ctx, ref) })
		return nil
	case c.roundOver():
		r.launch(ref.Workspace, roundPrefix+c.ID, func(ctx context.Context) error { return r.closeRound(ctx, ref) })
		return nil
	}
	for range mostPasses {
		next, landed := c.Clone(), false
		if !r.pass(ref, &next, rule) {
			break
		}
		if err := r.edit(ctx, ref, func(cur *Council) error {
			if landed = reflect.DeepEqual(*cur, c); !landed {
				return ErrNoChange
			}
			*cur = next
			return nil
		}); err != nil {
			return err
		}
		if c, ok = r.owner.Read(ref); !ok {
			return nil
		}
		if landed {
			break
		}
	}
	for _, s := range c.Seats {
		if s.State == SeatWorking && !s.Started {
			r.start(ref, s.Run)
		}
	}
	return nil
}

func (r *Runner) Event(ctx context.Context, ref Ref, run string, ev SeatEvent) error {
	c, ok := r.owner.Read(ref)
	if s := c.ByRun(run); !ok || s == nil || s.State != SeatWorking {
		return nil
	}
	if c.Talk == nil || r.isMended(c) {
		return r.event(ctx, ref, run, ev)
	}
	r.launch(ref.Workspace, mendPrefix+run+"/"+ev.Kind, func(ctx context.Context) error {
		if err := r.mend(ctx, ref); err != nil {
			return err
		}
		return r.event(ctx, ref, run, ev)
	})
	return nil
}

func (r *Runner) Take(ctx context.Context, ref Ref, role string, who func(s Seat) (Work, error)) error {
	run := ""
	err := r.edit(ctx, ref, func(c *Council) error {
		s := c.Find(role)
		if s == nil || s.State != SeatWaiting {
			return ErrNoChange
		}
		w, err := who(s.Clone())
		if err != nil {
			return err
		}
		s.Take(w, r.now())
		run = s.Run
		return nil
	})
	if err != nil || run == "" {
		return err
	}
	r.start(ref, run)
	return nil
}

func (r *Runner) Hold(ctx context.Context, ref Ref, role string, h Hold) error {
	c, ok := r.owner.Read(ref)
	if s := c.Find(role); !ok || s == nil || !s.Hold(h) {
		return nil
	}
	return r.edit(ctx, ref, func(c *Council) error {
		if s := c.Find(role); s == nil || !s.Hold(h) {
			return ErrNoChange
		}
		return nil
	})
}

func (r *Runner) Started(ctx context.Context, ref Ref, run string) error {
	return r.edit(ctx, ref, func(c *Council) error {
		s := c.ByRun(run)
		if s == nil || s.Started {
			return ErrNoChange
		}
		s.Started, s.Fails = true, 0
		return nil
	})
}

func (r *Runner) NotStarted(ctx context.Context, ref Ref, run string, cause error) error {
	return r.edit(ctx, ref, func(c *Council) error {
		s := c.ByRun(run)
		if s == nil || s.State != SeatWorking || s.Started {
			return ErrNoChange
		}
		*s = s.NotStarted(errors.Is(cause, ErrGone), cause.Error())
		return nil
	})
}

func (r *Runner) Answer(ctx context.Context, ref Ref, run string, round int, a Answer) (Heard, error) {
	var out Heard
	stored := false
	a.At = r.now()
	err := r.owner.Edit(ctx, ref, func(c *Council) error {
		if err := c.hears(run, round); err != nil {
			return err
		}
		if err := c.checkAnswer(run, &a); err != nil {
			return err
		}
		if err := c.speaks(run, a.Turn); err != nil {
			return err
		}
		if err := r.texts.Put(ctx, ref.Workspace, c.ID, round, c.ByRun(run).Role, a); err != nil {
			return err
		}
		stored = true
		out = Heard{Round: round, Waits: c.Count(SeatWaiting) + c.Count(SeatWorking)}
		c.closeAlone()
		return nil
	})
	if err != nil && stored {
		r.setMended(ref.Council, 0)
	}
	return out, err
}

func (r *Runner) Answers(ctx context.Context, ref Ref, round int) (map[string]Answer, error) {
	c, ok := r.owner.Read(ref)
	switch {
	case !ok || c.Talk == nil:
		return nil, ErrOver
	case round > c.Talk.lastClosed():
		return nil, ErrHidden
	}
	return r.texts.Round(ctx, ref.Workspace, c, round)
}

func (r *Runner) SetTopics(ctx context.Context, ref Ref, topics []Topic) error {
	c, ok := r.owner.Read(ref)
	if !ok || c.Talk == nil || c.Talk.Phase != PhaseTopics {
		return nil
	}
	said, err := r.texts.Round(ctx, ref.Workspace, c, 0)
	if err != nil {
		return err
	}
	return r.edit(ctx, ref, func(c *Council) error {
		if c.Talk == nil || c.Talk.Phase != PhaseTopics {
			return ErrNoChange
		}
		c.Talk.Topics = c.withProposals(topics, said)
		c.nextPhase(nil, r.now())
		return nil
	})
}

func (r *Runner) pass(ref Ref, c *Council, rule LimitRule) bool {
	now := r.now()
	changed := c.expire(rule, now)
	for i := range c.Seats {
		s := &c.Seats[i]
		if s.State == SeatWorking && s.Started && s.LimitedAt(now) && r.owner.Move(ref, *c, s.Clone()) {
			s.move()
			changed = true
		}
		if s.State != SeatWaiting || c.Talk == nil {
			continue
		}
		room := r.owner.Free(ref, *c, s.Clone())
		if !room.Free {
			changed = s.Hold(room.Hold) || changed
			continue
		}
		s.Take(workOf(*s, room.Work), now)
		changed = true
	}
	return c.closeAlone() || changed
}

func workOf(s Seat, w Work) Work {
	if s.Run != "" && s.Agent == w.Agent && s.Runtime == w.Runtime {
		w.Run, w.Reuse, w.BoardTexts = s.Run, true, s.BoardTexts
		return w
	}
	w.Run, w.Reuse = id.New("fs"), false
	return w
}

func (r *Runner) start(ref Ref, run string) {
	r.launch(ref.Workspace, StartKey(run), func(ctx context.Context) error {
		s, ok := r.working(ref, run)
		if !ok || s.Started {
			return nil
		}
		failed := r.owner.Start(ctx, ref, s)
		if failed != nil && errors.Is(ctx.Err(), context.Canceled) {
			return failed
		}
		keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepTimeout)
		defer cancel()
		if failed != nil {
			return errors.Join(failed, r.NotStarted(keep, ref, run, failed))
		}
		return r.Started(keep, ref, run)
	})
}

func (r *Runner) event(ctx context.Context, ref Ref, run string, ev SeatEvent) error {
	ask := ""
	if err := r.change(ctx, ref, run, func(s Seat) Seat {
		s, ask = s.Next(ev)
		return s
	}); err != nil || ask == "" {
		return err
	}
	r.launch(ref.Workspace, StartKey(run)+"/"+ask, func(ctx context.Context) error { return r.remind(ctx, ref, run, ask) })
	return nil
}

func (r *Runner) remind(ctx context.Context, ref Ref, run, ask string) error {
	s, ok := r.working(ref, run)
	if !ok {
		return nil
	}
	failed := r.owner.Remind(ctx, ref, s, ask)
	if errors.Is(failed, ErrNotNow) || failed != nil && errors.Is(ctx.Err(), context.Canceled) {
		return failed
	}
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepTimeout)
	defer cancel()
	return errors.Join(failed, r.change(keep, ref, run, func(s Seat) Seat {
		if failed == nil {
			return s.Asked(ask)
		}
		s, _ = s.Next(SeatEvent{Kind: EventGone, Why: failed.Error()})
		return s
	}))
}

func (r *Runner) mend(ctx context.Context, ref Ref) error {
	c, ok := r.owner.Read(ref)
	if !ok || c.Talk == nil {
		return nil
	}
	round := c.Talk.Round
	for _, s := range c.Seats {
		if s.State != SeatWorking {
			continue
		}
		a, said, err := r.texts.Get(ctx, ref.Workspace, c.ID, round, s.Role)
		if err != nil {
			return err
		}
		if !said {
			continue
		}
		if err := r.edit(ctx, ref, func(c *Council) error {
			if cur := c.ByRun(s.Run); cur == nil || cur.State != SeatWorking || c.Talk.Round != round {
				return ErrNoChange
			}
			return c.speaks(s.Run, a.Turn)
		}); err != nil {
			return err
		}
	}
	r.setMended(c.ID, round+1)
	return nil
}

func (r *Runner) closeRound(ctx context.Context, ref Ref) error {
	c, ok := r.owner.Read(ref)
	if !ok || !c.roundOver() {
		return nil
	}
	var says []Say
	for round := 1; round <= c.Talk.Round; round++ {
		said, err := r.texts.Round(ctx, ref.Workspace, c, round)
		if err != nil {
			return err
		}
		says = append(says, c.SaysOf(said, round)...)
	}
	return r.edit(ctx, ref, func(cur *Council) error {
		if !cur.roundOver() || cur.Talk.Round != c.Talk.Round || cur.Count(SeatIn) != c.Count(SeatIn) {
			return ErrNoChange
		}
		cur.addProposals(says)
		cur.nextPhase(says, r.now())
		return nil
	})
}

func (r *Runner) working(ref Ref, run string) (Seat, bool) {
	c, ok := r.owner.Read(ref)
	s := c.ByRun(run)
	if !ok || s == nil || s.State != SeatWorking {
		return Seat{}, false
	}
	return s.Clone(), true
}

func (r *Runner) change(ctx context.Context, ref Ref, run string, fn func(s Seat) Seat) error {
	return r.edit(ctx, ref, func(c *Council) error {
		s := c.ByRun(run)
		if s == nil || s.State != SeatWorking {
			return ErrNoChange
		}
		next := fn(s.Clone())
		if reflect.DeepEqual(next, *s) {
			return ErrNoChange
		}
		*s = next
		return nil
	})
}

func (r *Runner) edit(ctx context.Context, ref Ref, fn func(c *Council) error) error {
	err := r.owner.Edit(ctx, ref, func(c *Council) error {
		if err := fn(c); err != nil {
			return err
		}
		c.closeAlone()
		return nil
	})
	if errors.Is(err, ErrNoChange) || errors.Is(err, ErrOver) {
		return nil
	}
	return err
}

func (r *Runner) isMended(c Council) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	round := c.Talk.Round + 1
	if c.Count(SeatWorking) == 0 {
		r.mended[c.ID] = round
	}
	return r.mended[c.ID] == round
}

func (r *Runner) setMended(council string, round int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mended[council] = round
}

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	dayVoiceRemind = "[Clubmate factory] Your turn ended and your answer for the daily retro is not in. Give it now with factory_council_answer {council: %q, round: %d, …}, as the prompt of this round says."
	dayVoiceGoOn   = "[Clubmate factory] Your work for the daily retro stopped in the middle. Go on from where you were and end with factory_council_answer {council: %q, round: %d, …}, as the prompt of this round says."

	whyDaySilent  = "it ended its turn without an answer"
	whyDayStalled = "it stopped in the middle and did not go on"
	whyDayGone    = "the agent was deleted"
)

var dayVoiceTexts = map[string]string{councils.AskRemind: dayVoiceRemind, councils.AskGoOn: dayVoiceGoOn}

type dayCouncil struct{ a *app }

var _ councils.Owner = dayCouncil{}

func dayRef(ws string, d dayretro.Day) councils.Ref {
	return councils.Ref{Workspace: ws, ID: d.ID, Council: d.Council.ID}
}

func (o dayCouncil) Read(ref councils.Ref) (councils.Council, bool) { return o.a.days.Council(ref) }

func (o dayCouncil) Edit(ctx context.Context, ref councils.Ref, fn func(c *councils.Council) error) error {
	return o.a.days.EditCouncil(ctx, ref, fn)
}

func (o dayCouncil) Move(councils.Ref, councils.Council, seat) bool { return false }

func (o dayCouncil) Free(ref councils.Ref, c councils.Council, s seat) councils.Room {
	a, ws := o.a, ref.Workspace
	d, _ := a.days.Day(ws, ref.ID)
	ag, ok := a.store.agent(ws, s.Role)
	if !ok {
		return councils.Room{Hold: councils.Hold{Missing: true, Why: whyDayGone}}
	}
	b, ok := a.dayBoard(ownContext("the day council looks for a free agent"), ws, d.Cards)
	if !ok {
		return councils.Room{}
	}
	infos, _ := a.exec.RuntimesNow(ws, b.Repo)
	r := a.route(ag, infos)
	if why := refusedQuiet(infos, r.Runtime); why != "" {
		return councils.Room{Hold: councils.Hold{Missing: true, Why: why}}
	}
	switch r.Kind {
	case routeHard:
		return councils.Room{Hold: councils.Hold{Missing: true, Why: r.Runtime + ": " + r.Why}}
	case routeSignIn:
		return councils.Room{Hold: councils.Hold{Limited: true, Why: fmt.Sprintf(waitsForSignIn, r.Runtime)}}
	case routeLimited:
		return councils.Room{Hold: councils.Hold{Limited: true, Back: r.Until, Limit: r.Limit}}
	}
	if !dayretro.HasPlace(c, a.now()) {
		return councils.Room{}
	}
	return councils.Room{Free: true, Work: councils.Work{Card: d.ID, Step: d.Stage, Agent: ag.address(), Runtime: r.Runtime, Model: r.Model, Effort: r.Effort}}
}

func (o dayCouncil) Start(ctx context.Context, ref councils.Ref, s seat) error {
	return seatStart(o.start(ctx, ref, s))
}

func (o dayCouncil) Remind(ctx context.Context, ref councils.Ref, s seat, ask string) error {
	a := o.a
	if len(a.dayBoards(ctx, ref.Workspace)) == 0 {
		return fmt.Errorf("%w: %w", councils.ErrNotNow, errNoDayBoard)
	}
	c, ok := o.Read(ref)
	if !ok {
		return councils.ErrNotNow
	}
	if err := a.exec.Deliver(ctx, Delivery{Card: ref.ID, Run: s.Run, Text: fmt.Sprintf(dayVoiceTexts[ask], ref.Council, c.Talk.Round), Wake: true}); err != nil {
		return errors.New(clip(strings.TrimSpace(err.Error()), maxSkipWhy))
	}
	return nil
}

func (o dayCouncil) start(ctx context.Context, ref councils.Ref, s seat) error {
	a, ws := o.a, ref.Workspace
	d, ok := a.days.Day(ws, ref.ID)
	if !ok {
		return dayretro.ErrNoDay
	}
	ag, ok := a.store.agent(ws, s.Role)
	if !ok {
		return errAgentNotFound
	}
	facts, err := a.dayFacts(ctx, ws, d)
	if err != nil {
		return err
	}
	b, ok := a.seatBoard(ctx, ws, d, ag, facts)
	if !ok {
		return errNoDayBoard
	}
	prompt, err := a.dayVoicePrompt(ctx, ws, d, s, facts)
	if err != nil {
		return err
	}
	if !s.Reuse {
		return a.startDaySession(ctx, ws, d, b, s.Work, prompt)
	}
	if err := a.exec.Reopen(ctx, s.Run); err != nil {
		return fmt.Errorf("reopen its session: %w", err)
	}
	return a.exec.Deliver(ctx, Delivery{Card: d.ID, Run: s.Run, Text: prompt, Wake: true})
}

func (a *app) seatBoard(ctx context.Context, ws string, d dayretro.Day, ag Agent, facts dayretro.Facts) (Board, bool) {
	home := dayretro.HomeBoard(ag.ID, facts.Cards, func(card string) string {
		c, _ := a.store.card(ws, card)
		return liveBoard(c.Board)
	})
	for _, b := range a.dayBoards(ctx, ws) {
		if b.ID == home {
			return b, true
		}
	}
	return a.dayBoard(ctx, ws, d.Cards)
}

func (a *app) openSeats(ctx context.Context, ws string, d dayretro.Day) error {
	facts, err := a.dayFacts(ctx, ws, d)
	if err != nil {
		return err
	}
	var parts []string
	for _, id := range d.Cards {
		for _, part := range a.store.partsOf(ws, id) {
			parts = append(parts, cardNo(part))
		}
	}
	agents := a.store.agents(ws)
	speakers := make([]dayretro.Speaker, 0, len(agents))
	for _, ag := range agents {
		speakers = append(speakers, dayretro.Speaker{ID: ag.ID, Name: ag.Name})
	}
	_, err = a.days.Seat(ctx, ws, d.ID, dayretro.NewCouncil(facts, parts, a.dayTeam(ctx, ws), speakers))
	return err
}

func (a *app) closeSeats(ctx context.Context, d dayretro.Day) {
	if d.Council == nil {
		return
	}
	for _, run := range a.exec.RunsOf(d.ID) {
		var err error
		switch s := d.Council.ByRun(run); {
		case slices.ContainsFunc(slices.Collect(maps.Values(d.Runs)), func(job seat) bool { return job.Run == run }):
		case s == nil || s.State == seatMissing:
			err = a.exec.Stop(ctx, run)
		default:
			_, err = a.exec.CloseDone(ctx, run)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: close the session of run %s in the daily retro: %v\n", run, err)
		}
	}
}

func (a *app) daySeatEvent(ctx context.Context, ev ExecEvent, d dayretro.Day, s seat) {
	said, ok := daySeatSaid(ev)
	switch {
	case !ok:
		return
	case s.State != seatWorking:
		if said.Kind == councils.EventTurnEnded && !d.Talks() {
			a.closeDayRun(ev.Workspace, ev.Run)
		}
		return
	}
	silent := whyDaySilent
	if said.Kind == councils.EventStill {
		silent = whyDayStalled
	}
	said.Why = cmp.Or(said.Why, silent)
	if err := a.dayTalk.Event(ctx, dayRef(ev.Workspace, d), ev.Run, said); err != nil {
		fmt.Fprintf(os.Stderr, "factory: event %s of run %s of the daily retro: %v\n", ev.Kind, ev.Run, err)
	}
}

func (a *app) tellDay(ws string) {
	d, ok := a.days.OpenDay(ws)
	if !ok {
		return
	}
	runs := map[string]bool{}
	for _, s := range d.Seats() {
		if s.Started {
			runs[s.Run] = true
		}
	}
	a.tell(runs)
}

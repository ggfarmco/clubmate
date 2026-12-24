package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/internal/agentsapi"
)

const (
	dayAtEnv       = "CLUBMATE_FACTORY_DAY_AT"
	dayRunFindings = 15 * time.Second
	dayIdeaTries   = 10
)

var (
	errNotDayRun   = errors.New("only the session of this daily retro gives its answer")
	errUserOnlyDay = errors.New("only the user starts the daily retro")
	errNoDayCards  = errors.New("no finished card waits for a daily retro")
)

type dayBacklog struct{ h hostCalls }

var _ dayretro.Backlog = dayBacklog{}

type dayArgs struct {
	Day    string              `json:"day"`
	Topics []dayretro.Topic    `json:"topics"`
	Items  []dayretro.TidyItem `json:"items"`
	Finish bool                `json:"finish"`
}

type dayRunArgs struct {
	Cards []string `json:"cards"`
}

type dayRunReply struct {
	Day     string             `json:"day"`
	Started bool               `json:"started"`
	Cards   []string           `json:"cards"`
	Left    []dayretro.LeftOut `json:"left,omitempty"`
}

type dayTopicsReply struct {
	Day       string `json:"day"`
	Discussed int    `json:"discussed"`
	Listed    int    `json:"listed"`
	Note      string `json:"note"`
}

func dayCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args dayArgs) (any, error) {
	ws := cmd.WorkspaceID
	if err := a.days.Load(ctx, ws); err != nil {
		return nil, err
	}
	run, _ := a.runOfCaller(ctx, cmd)
	d, job, ok := a.days.JobOfRun(ws, run)
	if !ok || d.ID != args.Day {
		return nil, errNotDayRun
	}
	if job == dayretro.JobTidy {
		return a.dayItems(ctx, ws, d, run, args)
	}
	return a.dayTopics(ctx, ws, d, run, args)
}

func dayRunCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args dayRunArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyDay
	}
	ws := cmd.WorkspaceID
	if err := errors.Join(a.store.ensure(ctx, ws), a.days.Load(ctx, ws)); err != nil {
		return nil, err
	}
	if d, ok := a.days.OpenDay(ws); ok {
		return dayRunReply{Day: d.ID, Cards: orEmpty(d.Cards)}, nil
	}
	cards, left, err := a.dayRunCards(ctx, ws, args.Cards)
	if err != nil {
		return nil, err
	}
	reading, cancel := context.WithTimeout(ctx, dayRunFindings)
	a.takeFindings(reading, ws, cards)
	cancel()
	d, started, err := a.days.Open(ctx, ws, cards, true)
	if err != nil {
		return nil, err
	}
	a.poke(ws)
	return dayRunReply{Day: d.ID, Started: started, Cards: orEmpty(d.Cards), Left: left}, nil
}

func (a *app) dayPass(ctx context.Context, ws string) {
	if err := a.days.Load(ctx, ws); err != nil {
		fmt.Fprintf(os.Stderr, "factory: read the daily retros of %s: %v\n", ws, err)
		return
	}
	a.dayStart(ws)
	a.retryFindings(ws)
	if d, ok := a.days.OpenDay(ws); ok {
		a.dayStage(ctx, ws, d)
		a.dayJobPass(ctx, ws, d)
	}
	if a.days.HasOld(ws) {
		a.launchAsync(ws, "dayold/"+ws, func(ctx context.Context) error { return a.days.DropOld(ctx, ws) }, func(error, int) {})
	}
}

func (a *app) dayEvent(ctx context.Context, ev ExecEvent) {
	if err := a.days.Load(ctx, ev.Workspace); err != nil {
		fmt.Fprintf(os.Stderr, "factory: event %s of a daily retro: %v\n", ev.Kind, err)
		return
	}
	if ev.Kind == execFailed {
		a.stopDayRun(ev.Workspace, ev.Run)
	}
	if _, _, ok := a.days.JobOfRun(ev.Workspace, ev.Run); ok {
		a.dayJobEvent(ctx, ev)
	} else if d, s, ok := a.days.SeatOfRun(ev.Workspace, ev.Run); ok {
		a.daySeatEvent(ctx, ev, d, s)
	}
	a.dayPass(ctx, ev.Workspace)
}

func (a *app) dayStart(ws string) {
	now, first := a.now(), a.days.From(ws).IsZero()
	if _, open := a.days.OpenDay(ws); open && !first {
		return
	}
	if !first && !dayretro.Due(now, dayStartsAt(), a.days.Checked(ws), nil) || len(a.store.boards(ws)) == 0 {
		return
	}
	a.launchAsync(ws, "daystart/"+ws, func(ctx context.Context) error {
		if first {
			return a.firstDay(ctx, ws, now)
		}
		return a.checkDay(ctx, ws, now)
	}, func(error, int) {})
}

func (a *app) firstDay(ctx context.Context, ws string, now time.Time) error {
	if dayretro.Past(now, dayStartsAt()) {
		if err := a.days.SetChecked(ctx, ws, dayDate(now)); err != nil {
			return err
		}
	}
	return a.days.SetFrom(ctx, ws, now)
}

func (a *app) checkDay(ctx context.Context, ws string, now time.Time) error {
	if _, open := a.days.OpenDay(ws); open {
		return nil
	}
	if dayretro.Due(now, dayStartsAt(), a.days.Checked(ws), a.days.Days(ws)) {
		if err := a.openDay(ctx, ws); err != nil {
			return fmt.Errorf("start the daily retro: %w", err)
		}
	}
	return a.days.SetChecked(ctx, ws, dayDate(now))
}

func (a *app) openDay(ctx context.Context, ws string) error {
	boards, all := a.dayBoards(ctx, ws), a.days.Days(ws)
	if len(boards) == 0 {
		return nil
	}
	cards := dayretro.TakenAtNight(a.doneCards(ws, boards), all, a.days.From(ws))
	if len(cards) == 0 {
		crew := a.dayCrew(ctx, ws)
		notes, err := dayNotes{a}.Read(ctx, ws, crew.Agents)
		if err != nil || !dayretro.TidyNeeded(crew, notes, all, false) {
			return err
		}
	}
	a.takeFindings(ctx, ws, cards)
	_, _, err := a.days.Open(ctx, ws, cards, false)
	return err
}

func (a *app) dayRunCards(ctx context.Context, ws string, names []string) ([]string, []dayretro.LeftOut, error) {
	done, all := a.doneCards(ws, a.dayBoards(ctx, ws)), a.days.Days(ws)
	if len(names) == 0 {
		cards := dayretro.TakenAtNight(done, all, a.days.From(ws))
		if len(cards) == 0 {
			return nil, nil, errNoDayCards
		}
		return cards, nil, nil
	}
	cards, left := dayretro.TakenByName(done, all, names)
	var bad []string
	for _, l := range left {
		if l.Why != dayretro.WhyTaken {
			bad = append(bad, l.Card+": "+l.Why)
		}
	}
	switch {
	case len(bad) > 0:
		return nil, nil, fmt.Errorf("invalid_params: %s", strings.Join(bad, "; "))
	case len(cards) == 0:
		return nil, nil, dayretro.ErrTaken
	}
	return cards, left, nil
}

func (a *app) takeFindings(ctx context.Context, ws string, ids []string) {
	var cards []Card
	for _, id := range ids {
		if c, ok := a.store.card(ws, id); ok {
			cards = append(append(cards, c), a.store.partsOf(ws, id)...)
		}
	}
	err := a.readFindings(ctx, ws, cards)
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "factory: %v\n", err)
	for _, c := range cards {
		a.keepFindings(ws, c)
	}
}

func (a *app) dayStage(ctx context.Context, ws string, d dayretro.Day) {
	step, key := d.Step(), dayKey(d.ID)
	switch step {
	case "":
		return
	case dayretro.StepTalk, dayretro.StepSeats:
		if len(a.dayBoards(ctx, ws)) == 0 {
			return
		}
	}
	if step == dayretro.StepTalk {
		if err := a.dayTalk.Tick(ctx, dayRef(ws, d), dayretro.TalkLimit(*d.Council)); err != nil {
			fmt.Fprintf(os.Stderr, "factory: agents of the daily retro %s: %v\n", d.ID, err)
		}
		if next, ok := a.days.Day(ws, d.ID); ok && next.Step() != step {
			a.poke(ws)
		}
		return
	}
	giveUp := a.failsOf(key) >= dayIdeaTries
	a.launchAsync(ws, key, func(ctx context.Context) error {
		if err := a.dayStep(ctx, ws, d, step, giveUp); err != nil {
			return fmt.Errorf("daily retro, %s: %w", step, err)
		}
		return nil
	}, func(error, int) {})
}

func (a *app) dayStep(ctx context.Context, ws string, d dayretro.Day, step string, giveUp bool) error {
	var err error
	switch step {
	case dayretro.StepSeats:
		a.takeFindings(ctx, ws, d.Cards)
		err = a.openSeats(ctx, ws, d)
	case dayretro.StepEndAlone:
		var facts dayretro.Facts
		if facts, err = a.dayFacts(ctx, ws, d); err == nil {
			_, err = a.days.EndAlone(ctx, ws, d.ID, facts)
		}
		if err == nil {
			a.closeSeats(ctx, d)
		}
	case dayretro.StepByPoint:
		var facts dayretro.Facts
		if facts, err = a.dayFacts(ctx, ws, d); err == nil {
			_, err = a.days.ListByPoint(ctx, ws, d.ID, facts)
		}
	case dayretro.StepTopics:
		err = a.dayTalk.SetTopics(ctx, dayRef(ws, d), d.TalkTopics())
	case dayretro.StepEndTalk:
		if _, err = a.days.EndTalk(ctx, ws, d.ID); err == nil {
			a.closeSeats(ctx, d)
		}
	case dayretro.StepWrite:
		numbers := map[string]string{}
		for _, id := range d.Cards {
			if c, ok := a.store.card(ws, id); ok {
				numbers[id] = cardNo(c)
			}
		}
		_, err = a.days.Write(ctx, ws, d.ID, dayretro.Writing{Team: a.dayTeam(ctx, ws), Numbers: numbers, GiveUp: giveUp}, dayNotes{a}, dayBacklog{a.host})
	}
	return err
}

func (a *app) dayTopics(ctx context.Context, ws string, d dayretro.Day, run string, args dayArgs) (any, error) {
	facts, err := a.dayFacts(ctx, ws, d)
	if err != nil {
		return nil, err
	}
	d, err = a.days.EndList(ctx, ws, run, facts, args.Topics)
	if err != nil {
		return nil, err
	}
	a.poke(ws)
	listed := 0
	for _, t := range d.Topics {
		if t.Listed {
			listed++
		}
	}
	return dayTopicsReply{Day: d.ID, Discussed: len(d.Topics) - listed, Listed: listed, Note: "The list is stored. End your turn."}, nil
}

func (a *app) dayPrice(ws string, d dayretro.Day) map[string]float64 {
	var pieces []agentsapi.SpendPiece
	for _, s := range a.store.spending(ws, d.ID).Sessions {
		pieces = append(pieces, s.Pieces...)
	}
	return dayretro.PriceByStage(d, pieces)
}

func (a *app) agentIDs(ws string) []string {
	agents := a.store.agents(ws)
	ids := make([]string, 0, len(agents))
	for _, ag := range agents {
		ids = append(ids, ag.ID)
	}
	return ids
}

func (a *app) failsOf(key string) int {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	return a.pl.fails[key]
}

func (b dayBacklog) Find(ctx context.Context, ws, mark string) (int, error) {
	var got struct {
		Tasks []struct {
			ID int `json:"id"`
		} `json:"tasks"`
	}
	ctx, cancel := context.WithTimeout(ctx, backlogTimeout)
	defer cancel()
	if err := b.h.RunCommand(ctx, cmdid.BacklogList, ws, map[string]any{"query": mark, "slim": true}, &got); err != nil || len(got.Tasks) == 0 {
		return 0, err
	}
	return got.Tasks[0].ID, nil
}

func (b dayBacklog) Add(ctx context.Context, ws, title, text string) (int, error) {
	var task struct {
		ID int `json:"id"`
	}
	ctx, cancel := context.WithTimeout(ctx, backlogTimeout)
	defer cancel()
	err := b.h.RunCommand(ctx, cmdid.BacklogAdd, ws, map[string]any{"title": title, "description": text, "status": "idea"}, &task)
	return task.ID, err
}

func dayStartsAt() time.Duration { return dayretro.ParseStart(os.Getenv(dayAtEnv)) }

func dayDate(now time.Time) string { return now.Local().Format(dayretro.DateLayout) }

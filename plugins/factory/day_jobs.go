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

	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	// tidyModel tidies the lessons when the runtime has it; another runtime uses its own default.
	tidyModel = "opus"

	dayRemindText = "[Clubmate factory] You ended your turn, but the daily retro has no answer from you yet. Finish the work and give it with factory_day, day %s."
	dayTitleText  = "Daily retro · "
	dayTitleDate  = "Jan 2"
	dayGoOnText   = "[Clubmate factory] Your work for the daily retro stopped in the middle. Go on from where you were and end with factory_day, day %s."
)

var errNoDayBoard = errors.New("no board runs on this Mac: turn one on first")

var dayAskTexts = map[string]string{councils.AskRemind: dayRemindText, councils.AskGoOn: dayGoOnText}

type daySessions struct{ a *app }

var _ dayretro.Sessions = daySessions{}

func (s daySessions) Start(ctx context.Context, ws string, d dayretro.Day, job string, seat councils.Seat) error {
	b, ok := s.a.dayBoard(ctx, ws, d.Cards)
	if !ok {
		return errNoDayBoard
	}
	prompt, err := s.a.dayJobText(ctx, ws, d, job)
	if err != nil {
		return err
	}
	return s.a.startDaySession(ctx, ws, d, b, seat.Work, prompt)
}

func (s daySessions) Remind(ctx context.Context, _ string, d dayretro.Day, _ string, seat councils.Seat, ask string) error {
	return s.a.exec.Deliver(ctx, Delivery{Card: d.ID, Run: seat.Run, Text: fmt.Sprintf(dayAskTexts[ask], d.ID), Wake: true})
}

func (a *app) dayJobText(ctx context.Context, ws string, d dayretro.Day, job string) (string, error) {
	if job == dayretro.JobTidy {
		return a.tidyPrompt(ctx, ws, d)
	}
	return a.dayListPrompt(ctx, ws, d)
}

func (a *app) startDaySession(ctx context.Context, ws string, d dayretro.Day, b Board, work councils.Work, prompt string) error {
	title := daySessionTitle(d)
	start := StepStart{
		Workspace: ws, Card: d.ID, Title: title, Step: work.Step, Kind: kindReview, Size: sizeOther, Handoff: handoffOff,
		Ref:    CardRef{ID: d.ID, Board: liveBoard(b.ID), BoardTitle: b.Title, Title: title, Quiet: true},
		Prompt: prompt, Base: b.Base, Repo: b.Repo, Worktree: a.dayPlace(ctx, ws, b), Run: work.Run,
		Runtime: cmp.Or(work.Runtime, legacyRuntime), Model: work.Model, Effort: work.Effort,
	}
	_, err := a.exec.StartStep(ctx, start)
	return err
}

func (a *app) dayPlace(ctx context.Context, ws string, b Board) string {
	if b.Base == "" {
		return b.Repo
	}
	place, err := a.exec.OpenBase(ctx, ws, b.Repo, b.Base)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: the daily retro runs in the main checkout: %v\n", err)
		return b.Repo
	}
	return place.Path
}

func (a *app) dayBoard(ctx context.Context, ws string, cards []string) (Board, bool) {
	boards := a.dayBoards(ctx, ws)
	if len(boards) == 0 {
		return Board{}, false
	}
	count := map[string]int{}
	for _, id := range cards {
		if c, ok := a.store.card(ws, id); ok {
			count[liveBoard(c.Board)]++
		}
	}
	return slices.MaxFunc(boards, func(x, y Board) int { return cmp.Compare(count[x.ID], count[y.ID]) }), true
}

func (a *app) dayJobPass(ctx context.Context, ws string, d dayretro.Day) {
	if d.Stage == dayretro.StageTidy && a.tidyPass(ctx, ws, d) {
		return
	}
	job, starts := d.StartsJob()
	if !starts {
		return
	}
	b, ok := a.dayBoard(ctx, ws, d.Cards)
	if !ok {
		return
	}
	infos, known := a.exec.RuntimesNow(ws, b.Repo)
	if !known || len(infos) == 0 {
		return
	}
	who := dayJobWork(job, infos)
	if room := a.exec.Capacity(who.Runtime, who.Model); !room.Free && d.Runs[job].State != seatWorking {
		if err := a.days.HoldJob(ctx, ws, d.ID, job, room.LimitUntil, room.Limit); err != nil {
			fmt.Fprintf(os.Stderr, "factory: hold the %s of day %s: %v\n", job, d.ID, err)
		}
		return
	}
	a.launchAsync(ws, dayKey(d.ID), func(ctx context.Context) error {
		return a.days.StartJob(ctx, ws, d.ID, job, who, daySessions{a})
	}, func(error, int) {})
}

func (a *app) dayJobEvent(ctx context.Context, ev ExecEvent) {
	said, ok := daySeatSaid(ev)
	if !ok {
		return
	}
	ask, err := a.days.JobEvent(ctx, ev.Workspace, ev.Run, said)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: event %s of run %s of a daily retro: %v\n", ev.Kind, ev.Run, err)
		return
	}
	if ask == "" {
		a.closeDayJob(ev, said)
		return
	}
	a.launchAsync(ev.Workspace, daySeatKey(ev.Run)+"/"+ask, func(ctx context.Context) error {
		return a.days.RemindJob(ctx, ev.Workspace, ev.Run, ask, daySessions{a})
	}, func(error, int) {})
}

func (a *app) closeDayJob(ev ExecEvent, said councils.SeatEvent) {
	d, job, ok := a.days.JobOfRun(ev.Workspace, ev.Run)
	if !ok || said.Kind != councils.EventTurnEnded || d.Runs[job].State == seatWorking {
		return
	}
	a.closeDayRun(ev.Workspace, ev.Run)
}

func (a *app) closeDayRun(ws, run string) {
	a.launchAsync(ws, "dayclose/"+run, func(ctx context.Context) error {
		_, err := a.exec.CloseDone(ctx, run)
		return err
	}, func(error, int) {})
}

func (a *app) stopDayRun(ws, run string) {
	a.launchAsync(ws, "daystop/"+run, func(ctx context.Context) error { return a.exec.Stop(ctx, run) }, func(error, int) {})
}

func daySeatSaid(ev ExecEvent) (councils.SeatEvent, bool) {
	switch ev.Kind {
	case execStarted:
		return councils.SeatEvent{Kind: councils.EventStarted}, true
	case execLimit:
		return councils.SeatEvent{Kind: councils.EventLimit, Back: ev.Until, Limit: ev.Limit}, true
	case execLimitOver:
		return councils.SeatEvent{Kind: councils.EventLimitOver}, true
	case execQuiet, execAsks:
		return councils.SeatEvent{Kind: councils.EventTurnEnded, Turn: ev.Turn}, true
	case execIdle:
		return councils.SeatEvent{Kind: councils.EventStill}, true
	case execEnded, execFailed:
		return seatGone(strings.TrimSpace(ev.Text)), true
	}
	return councils.SeatEvent{}, false
}

func dayJobWork(job string, infos []RuntimeInfo) councils.Work {
	runtime := ownRuntime(infos, quietNeed)
	w := councils.Work{Agent: runtimeAddress(runtime), Runtime: runtime}
	if job == dayretro.JobTidy && slices.Contains(runtimeInfo(infos, runtime).Models, tidyModel) {
		w.Model = tidyModel
	}
	return w
}

func daySessionTitle(d dayretro.Day) string {
	date, err := time.Parse(dayretro.DateLayout, d.Date)
	if err != nil {
		return dayTitleText + d.Date
	}
	return dayTitleText + date.Format(dayTitleDate)
}

func dayKey(day string) string { return "day/" + day }

func daySeatKey(run string) string { return "dayseat/" + run }

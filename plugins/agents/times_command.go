package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/turntimes"
)

const (
	timesDays     = 7
	timesDaysLong = 30

	callRanSlack = 2 * time.Second
	noteWaitMin  = time.Second
)

var (
	errTimesDays   = errors.New("days is 7 or 30")
	errTimesTurn   = errors.New("turn needs a session")
	errTimesTurnNo = errors.New("turn is 1 or more")
	errTimesMix    = errors.New("days, agent and model are for the whole workspace: leave them out with a session")

	errRanCaller = errors.New("only a tool hook of an agent session reports how long a call ran")
	errRanCall   = errors.New("no such call, or its time is known")
	errRanTime   = errors.New("ms is from 0 to the time the call was open")
)

type timesArgs struct {
	Session string `json:"session"`
	Turn    *int   `json:"turn"`
	Days    *int   `json:"days"`
	Agent   string `json:"agent"`
	Model   string `json:"model"`
}

type timesReply struct {
	turntimes.Report
	Session string        `json:"session,omitempty"`
	Turn    int           `json:"turn,omitempty"`
	Days    int           `json:"days,omitempty"`
	Agents  []string      `json:"agents,omitempty"`
	Models  []string      `json:"models,omitempty"`
	Pending bool          `json:"pending,omitempty"`
	Reading *timesReading `json:"reading,omitempty"`
}

type timesReading struct {
	Read int `json:"read"`
	Of   int `json:"of"`
}

type callRanArgs struct {
	Call string `json:"call"`
	MS   *int64 `json:"ms"`
}

type callRanNote struct {
	Call string `json:"call"`
	MS   int64  `json:"ms"`
}

func (a *app) timesCommand(ctx context.Context, cmd pluginsdk.CommandRun, args timesArgs) (any, error) {
	key, err := args.key(cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if key.Session != "" {
		if _, err := a.lookupFor(cmd, key.Session); err != nil {
			return nil, err
		}
	}
	rep, err := a.times.want(ctx, key)
	late := errors.Is(err, errTimesLate)
	if err != nil && !late {
		return nil, err
	}
	if key.Turn > 0 && !late && !slices.ContainsFunc(rep.TurnList, func(t turntimes.TurnRef) bool { return t.Turn == key.Turn }) {
		return nil, fmt.Errorf("no turn %d with a time in %s", key.Turn, key.Session)
	}
	out := timesReply{Report: rep, Session: key.Session, Turn: key.Turn, Days: key.Filter.Days, Agents: rep.Agents, Models: rep.Models, Pending: late}
	if read, of := a.times.progress(); of > 0 && key.Session == "" {
		out.Pending, out.Reading = true, &timesReading{Read: read, Of: of}
	}
	if cmd.Agent {
		out.Tools, out.Inner = withoutHidden(out.Tools, cmd.Caller), withoutHidden(out.Inner, cmd.Caller)
		out.Stops = out.Stops.WithoutHidden(cmd.Caller)
	}
	return out, nil
}

func (x timesArgs) key(workspace string) (reportKey, error) {
	key := reportKey{Workspace: workspace, Session: x.Session}
	if x.Session != "" {
		switch {
		case x.Days != nil || x.Agent != "" || x.Model != "":
			return key, errTimesMix
		case x.Turn == nil:
			return key, nil
		case *x.Turn < 1:
			return key, errTimesTurnNo
		}
		key.Turn = *x.Turn
		return key, nil
	}
	key.Filter = turntimes.Filter{Days: timesDays, Agent: x.Agent, Model: x.Model}
	switch {
	case x.Turn != nil:
		return key, errTimesTurn
	case x.Days == nil:
		return key, nil
	case *x.Days != timesDays && *x.Days != timesDaysLong:
		return key, errTimesDays
	}
	key.Filter.Days = *x.Days
	return key, nil
}

func withoutHidden(tools []turntimes.ToolStat, caller string) []turntimes.ToolStat {
	tools = slices.Clone(tools)
	for i, t := range tools {
		if l := t.Longest; l != nil && l.Hidden && l.Session != caller {
			tools[i].Longest = &turntimes.Longest{Ms: l.Ms, Estimated: l.Estimated}
		}
	}
	return tools
}

func (a *app) callRanCommand(_ context.Context, cmd pluginsdk.CommandRun, args callRanArgs) (any, error) {
	s := a.session(cmd.Caller)
	if cmd.Caller == "" || s == nil {
		return nil, errRanCaller
	}
	return nil, s.callRan(args, time.Now())
}

func (s *session) callRan(args callRanArgs, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	e := s.anyToolEntryLocked(args.Call)
	switch {
	case e == nil || e.Ran:
		return errRanCall
	case args.MS == nil || *args.MS < 0 || time.Duration(*args.MS) > (now.Sub(e.At)+callRanSlack)/time.Millisecond:
		return errRanTime
	}
	e.Ran = true
	s.noteLocked(turntimes.KindCallRan, callRanNote{Call: args.Call, MS: *args.MS})
	return nil
}

func (s *session) anyToolEntryLocked(call string) *entry {
	if e := s.toolEntryLocked("", call); e != nil {
		return e
	}
	for agent := range s.subagents {
		if e := s.toolEntryLocked(agent, call); e != nil {
			return e
		}
	}
	return nil
}

func (s *session) noteWait(call, what string, from, to time.Time) {
	if to.Sub(from) < noteWaitMin {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noteLocked(turntimes.KindCallWait, turntimes.CallWait{Call: call, For: what, From: from.UTC(), To: to.UTC()})
}

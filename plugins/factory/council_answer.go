package main

import (
	"context"
	"strings"

	"clubmate/pkg/pluginsdk"
	councils "clubmate/plugins/factory/internal/council"
)

type councilAnswerArgs struct {
	Council string         `json:"council"`
	Round   int            `json:"round"`
	Points  []councilPoint `json:"points"`
	None    string         `json:"none"`
	Says    []councilSay   `json:"says"`
}

type councilPoint struct {
	Title    string   `json:"title"`
	Text     string   `json:"text"`
	Refs     []string `json:"refs"`
	Proposal string   `json:"proposal"`
	Acts     []string `json:"acts"`
}

type councilSay struct {
	Topic    string   `json:"topic"`
	Stand    string   `json:"stand"`
	To       string   `json:"to"`
	Proposal int      `json:"proposal"`
	Text     string   `json:"text"`
	Fact     string   `json:"fact"`
	Acts     []string `json:"acts"`
}

func councilAnswerCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args councilAnswerArgs) (any, error) {
	run, ok := a.runOfCaller(ctx, cmd)
	if !ok {
		return nil, councils.ErrNotSeated
	}
	talk, ref, err := a.talkOfRun(ctx, cmd.WorkspaceID, run)
	switch {
	case err != nil:
		return nil, err
	case ref.Council != args.Council:
		return nil, councils.ErrNotSeated
	}
	said := args.answer()
	said.Turn = a.exec.Turn(run)
	heard, err := talk.Answer(ctx, ref, run, args.Round, said)
	if err != nil {
		return nil, err
	}
	a.poke(cmd.WorkspaceID)
	return heard, nil
}

func (a *app) talkOfRun(ctx context.Context, ws, run string) (*councils.Runner, councils.Ref, error) {
	if err := a.days.Load(ctx, ws); err != nil {
		return nil, councils.Ref{}, err
	}
	d, _, ok := a.days.SeatOfRun(ws, run)
	if !ok {
		return nil, councils.Ref{}, councils.ErrNotSeated
	}
	return a.dayTalk, dayRef(ws, d), nil
}

func (args councilAnswerArgs) answer() councils.Answer {
	out := councils.Answer{None: args.None}
	for _, p := range args.Points {
		point := councils.Point{Title: p.Title, Text: p.Text, Refs: p.Refs}
		if strings.TrimSpace(p.Proposal) != "" || len(p.Acts) > 0 {
			point.Proposal = &councils.Suggested{Text: p.Proposal, Acts: actsOf(p.Acts)}
		}
		out.Points = append(out.Points, point)
	}
	for _, s := range args.Says {
		out.Says = append(out.Says, councils.Say{Topic: s.Topic, Stand: s.Stand, To: s.To, Proposal: s.Proposal, Text: s.Text, Fact: s.Fact, Acts: actsOf(s.Acts)})
	}
	return out
}

func actsOf(list []string) []councils.Act {
	out := make([]councils.Act, 0, len(list))
	for _, line := range list {
		role, text, _ := strings.Cut(line, "|")
		out = append(out, councils.Act{Role: role, Text: text})
	}
	return out
}

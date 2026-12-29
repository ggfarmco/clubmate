package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
)

var (
	errUserOnlyCouncil = errors.New("only the user can change the experts of a step and who decides after it: propose them with factory_board_write")
	errCouncilRule     = errors.New("invalid_params: a committee needs rule: all or majority")
	errCouncilStale    = errors.New("the experts or the vote of this step changed: read them again")
)

type councilSettings struct {
	Experts   []string
	Committee *Committee
}

type councilSetArgs struct {
	Board           string   `json:"board"`
	Step            string   `json:"step"`
	Experts         []string `json:"experts"`
	Committee       []string `json:"committee"`
	Rule            string   `json:"rule"`
	ExpectExperts   []string `json:"expectExperts,omitempty"`
	ExpectCommittee []string `json:"expectCommittee,omitempty"`
	ExpectRule      *string  `json:"expectRule,omitempty"`
}

func newCouncilArgs(board, step string, next, base councilSettings) councilSetArgs {
	args := councilSetArgs{Board: board, Step: step, Experts: next.Experts, ExpectExperts: base.Experts, ExpectRule: new(string)}
	if m := next.Committee; m != nil {
		args.Committee, args.Rule = m.Roles, m.Rule
	}
	if m := base.Committee; m != nil {
		args.ExpectCommittee, args.ExpectRule = m.Roles, &m.Rule
	}
	return args
}

func settingsOf(experts, committee []string, rule string) (councilSettings, error) {
	out := councilSettings{Experts: experts}
	switch {
	case rule != "":
		out.Committee = &Committee{Roles: committee, Rule: rule}
	case len(committee) > 0:
		return councilSettings{}, errCouncilRule
	}
	return out.clean(), nil
}

func councilSetCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args councilSetArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyCouncil
	}
	next, err := settingsOf(args.Experts, args.Committee, args.Rule)
	if err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	b, err := a.store.mutateBoard(ctx, ws, args.Board, a.editorOf(ctx, cmd), func(b *Board) error {
		s := stepAt(b, args.Step)
		if s == nil {
			return fmt.Errorf("invalid_params: the board has no step %q", args.Step)
		}
		now := councilOf(*s)
		if args.ExpectRule != nil {
			seen, err := settingsOf(args.ExpectExperts, args.ExpectCommittee, *args.ExpectRule)
			if err != nil {
				return err
			}
			if !seen.equal(now) {
				return errCouncilStale
			}
		}
		if err := next.set(*b, s); err != nil {
			return err
		}
		if b.Pending != nil {
			next.follow(b.Pending, args.Step, now)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.pokeSettle(ws)
	return b, nil
}

func stepAt(b *Board, id string) *Step {
	i := slices.IndexFunc(b.Steps, func(s Step) bool { return s.ID == id })
	if i < 0 {
		return nil
	}
	return &b.Steps[i]
}

func councilOf(s Step) councilSettings {
	out := councilSettings{Experts: slices.Clone(s.Experts)}
	if s.Gate != nil {
		out.Committee = s.Gate.Committee.clone()
	}
	return out
}

func (c councilSettings) clean() councilSettings {
	trim := func(roles []string) []string {
		var out []string
		for _, r := range roles {
			out = append(out, strings.TrimSpace(r))
		}
		return out
	}
	out := councilSettings{Experts: trim(c.Experts)}
	if c.Committee != nil {
		out.Committee = &Committee{Roles: trim(c.Committee.Roles), Rule: c.Committee.Rule}
	}
	return out
}

func (c councilSettings) equal(o councilSettings) bool {
	return slices.Equal(c.Experts, o.Experts) && c.Committee.equal(o.Committee)
}

func (c councilSettings) set(b Board, s *Step) error {
	if c.Committee != nil && s.Gate == nil {
		return fmt.Errorf("invalid_params: step %s has no gate, so nobody decides after it", s.ID)
	}
	s.Experts = slices.Clone(c.Experts)
	if s.Gate != nil {
		s.Gate = s.Gate.clone()
		s.Gate.Committee = c.Committee.clone()
	}
	return checkCouncil(b, *s)
}

func checkCouncil(b Board, s Step) error {
	if err := checkExperts(b, s); err != nil || s.Gate == nil {
		return err
	}
	return checkCommittee(b, s)
}

func (c councilSettings) follow(p *Board, step string, was councilSettings) {
	s := stepAt(p, step)
	if s == nil {
		return
	}
	then := councilOf(*s)
	if slices.Equal(then.Experts, was.Experts) {
		then.Experts = c.Experts
	}
	if s.Gate != nil && then.Committee.equal(was.Committee) {
		then.Committee = c.Committee
	}
	kept := *s
	if then.set(*p, s) != nil {
		*s = kept
	}
}

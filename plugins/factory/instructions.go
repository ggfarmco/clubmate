package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"clubmate/pkg/pluginsdk"
)

var (
	errUserOnlyInstructions = errors.New("only the user sets the instructions at once: propose them with factory_board_write")
	errNoInstructions       = errors.New("invalid_params: give text, steps or both")
	errInstructionsStale    = errors.New("the instructions changed: read them again")
)

type stepText struct {
	Step string `json:"step"`
	Text string `json:"text"`
}

type roleTexts struct {
	Text  *string    `json:"text,omitempty"`
	Steps []stepText `json:"steps,omitempty"`
}

type instructionsSetArgs struct {
	Board string `json:"board"`
	Role  string `json:"role"`
	roleTexts
	ExpectText  *string    `json:"expectText,omitempty"`
	ExpectSteps []stepText `json:"expectSteps,omitempty"`
}

func instructionsSetCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args instructionsSetArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyInstructions
	}
	next, err := args.clean(args.Role)
	if err != nil {
		return nil, err
	}
	return a.store.mutateBoard(ctx, cmd.WorkspaceID, args.Board, a.editorOf(ctx, cmd), func(b *Board) error {
		was, err := textsOf(*b, args.Role, next)
		switch {
		case err != nil:
			return err
		case !(roleTexts{Text: args.ExpectText, Steps: args.ExpectSteps}).holds(was):
			return errInstructionsStale
		}
		if b.Pending != nil {
			next.set(b.Pending, args.Role, &was)
		}
		next.set(b, args.Role, nil)
		return nil
	})
}

func (t roleTexts) clean(role string) (roleTexts, error) {
	if t.Text == nil && len(t.Steps) == 0 {
		return roleTexts{}, errNoInstructions
	}
	var out roleTexts
	if t.Text != nil {
		text := instructionsOf(t.Text, "")
		if err := checkInstructions("role", role, text); err != nil {
			return roleTexts{}, err
		}
		out.Text = &text
	}
	for _, s := range t.Steps {
		if slices.ContainsFunc(out.Steps, func(o stepText) bool { return o.Step == s.Step }) {
			return roleTexts{}, fmt.Errorf("invalid_params: step %s is there twice", s.Step)
		}
		s.Text = instructionsOf(&s.Text, "")
		if err := checkInstructions("step", s.Step, s.Text); err != nil {
			return roleTexts{}, err
		}
		out.Steps = append(out.Steps, s)
	}
	return out, nil
}

func textsOf(b Board, role string, asked roleTexts) (roleTexts, error) {
	r, ok := roleOf(b, role)
	if !ok {
		return roleTexts{}, errRoleNotFound
	}
	out := roleTexts{Text: &r.Instructions}
	for _, s := range asked.Steps {
		step, ok := stepOf(b, s.Step)
		if !ok || step.Role != role {
			return roleTexts{}, fmt.Errorf("invalid_params: the role %s has no step %q", role, s.Step)
		}
		out.Steps = append(out.Steps, stepText{Step: step.ID, Text: step.Instructions})
	}
	return out, nil
}

func (t roleTexts) holds(now roleTexts) bool {
	if t.Text != nil && instructionsOf(t.Text, "") != *now.Text {
		return false
	}
	return !slices.ContainsFunc(t.Steps, func(s stepText) bool {
		text, ok := now.step(s.Step)
		return ok && text != instructionsOf(&s.Text, "")
	})
}

func (t roleTexts) step(id string) (string, bool) {
	i := slices.IndexFunc(t.Steps, func(s stepText) bool { return s.Step == id })
	if i < 0 {
		return "", false
	}
	return t.Steps[i].Text, true
}

func (t roleTexts) set(b *Board, role string, only *roleTexts) {
	for i, r := range b.Roles {
		if r.ID == role && t.Text != nil && (only == nil || r.Instructions == *only.Text) {
			b.Roles[i].Instructions = *t.Text
		}
	}
	for i, s := range b.Steps {
		text, ok := t.step(s.ID)
		if !ok {
			continue
		}
		if only != nil {
			if was, _ := only.step(s.ID); s.Instructions != was {
				continue
			}
		}
		b.Steps[i].Instructions = text
	}
}

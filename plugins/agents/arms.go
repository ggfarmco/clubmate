package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
)

const (
	modelAuto    = "auto"
	armByAuto    = "auto"
	armByCaller  = "caller"
	armByDefault = "default"
	armBySettled = "settled"
	stratumBlank = "unknown"
)

var (
	expKinds = []string{"feature", "fix", "refactor", "docs", "test", "ui-check", "review", "spike"}
	expSizes = []string{"S", "M", "L"}

	errExpKind = fmt.Errorf("kind is one of %s", strings.Join(expKinds, ", "))
	errExpSize = fmt.Errorf("size is one of %s", strings.Join(expSizes, ", "))
	errArms    = errors.New("arms are model names other than auto, at least one, no duplicates")
)

type armsArgs struct {
	Arms []string `json:"arms"`
}

type armsResult struct {
	Arms []string `json:"arms"`
}

func pickArm(sessionID string, arms []string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return arms[binary.BigEndian.Uint64(sum[:8])%uint64(len(arms))]
}

func validArms(arms []string) bool {
	if len(arms) == 0 {
		return false
	}
	for i, arm := range arms {
		if arm == "" || arm == modelAuto || strings.TrimSpace(arm) != arm || slices.Contains(arms[:i], arm) {
			return false
		}
	}
	return true
}

func armsKey(agentID string) string { return "arms/" + agentKeyPart(agentID) + "default" }

func (a *app) arms(ctx context.Context, ag agent.Agent) []string {
	var arms []string
	if found, err := a.host.StorageGet(ctx, armsKey(ag.ID()), &arms); err != nil || !found || !validArms(arms) {
		return defaultArms(ag)
	}
	return arms
}

func defaultArms(ag agent.Agent) []string {
	if armed, ok := ag.(agent.Armed); ok {
		return armed.Arms()
	}
	return nil
}

func (a *app) armsCommand(ctx context.Context, cmd pluginsdk.CommandRun, args armsArgs) (any, error) {
	armed := agentByID(agent.Default())
	if args.Arms == nil {
		return armsResult{Arms: a.arms(ctx, armed)}, nil
	}
	if !a.userWord(cmd) {
		return armsResult{}, errSettingUser
	}
	if !validArms(args.Arms) {
		return armsResult{}, errArms
	}
	return armsResult(args), a.host.StorageSet(ctx, armsKey(armed.ID()), args.Arms)
}

func (a *app) startExp(ctx context.Context, sessionID string, args newArgs, ag agent.Agent) (*expTag, string, error) {
	if args.Kind != "" && !slices.Contains(expKinds, args.Kind) {
		return nil, "", fmt.Errorf("%w: %q", errExpKind, args.Kind)
	}
	if args.Size != "" && !slices.Contains(expSizes, args.Size) {
		return nil, "", fmt.Errorf("%w: %q", errExpSize, args.Size)
	}
	tag := parseExp(args.Prompt)
	if tag == nil && args.Kind == "" && args.Size == "" && args.Model == "" {
		return nil, "", nil
	}
	if tag == nil {
		tag = &expTag{}
	}
	tag.Kind, tag.Size = cmp.Or(args.Kind, tag.Kind), cmp.Or(args.Size, tag.Size)
	model := args.Model
	switch model {
	case "":
	case modelAuto:
		if defaultArms(ag) == nil {
			model, tag.ArmBy = "", armByDefault
			break
		}
		if settled, ok := ag.(agent.Settled); ok && settled.Settled(tag.Kind) != "" {
			model = settled.Settled(tag.Kind)
			tag.Arm, tag.ArmBy = model, armBySettled
			break
		}
		model = pickArm(sessionID, a.arms(ctx, ag))
		tag.Arm, tag.ArmBy = model, armByAuto
	default:
		tag.Arm, tag.ArmBy = model, armByCaller
	}
	return tag, model, nil
}

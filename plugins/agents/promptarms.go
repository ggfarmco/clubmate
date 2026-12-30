package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/repairs"
)

const (
	promptArmsOffKey = "prompt-arms/off"

	promptUnitSession = "session"
	promptUnitTree    = "tree"
)

var (
	promptExperiments = []promptExperiment{
		{ID: "decide", Variants: []promptVariant{
			{Name: "base"},
			{Name: "decide", Text: "[Clubmate decide] For a choice that has a conventional default, pick the default, say in one line which one you picked, and go on. Ask the user only when the answer changes what you build."},
		}},
		{ID: "rca", Kinds: []string{"fix"}, Unit: promptUnitSession, Variants: []promptVariant{
			{Name: "base"},
			{Name: "rca", Text: "[Clubmate root cause] Do a root cause analysis before the fix: reproduce the fault on real data or a failing test, fix the cause, and name the other places that have the same fault. A deeper fix, not a bigger one."},
		}},
		{ID: "proof", Kinds: []string{"feature", "refactor"}, Unit: promptUnitSession, Variants: []promptVariant{
			{Name: "base"},
			{Name: "proof", Text: "[Clubmate acceptance] Before you report done, run an acceptance test on real input (the running app, real data, or a test that failed before) and give the evidence in one line. Your reading of the code is not evidence."},
		}},
		{ID: "goal", Top: true, Unit: promptUnitTree, Variants: []promptVariant{
			{Name: "base"},
			{Name: "goal", Text: "[Clubmate goal] This applies only to a task that changes files. Before you start, write one line: what must be true for the user after this task. If the task as written does not get there, say so in that line and go on; put the line in each child prompt."},
		}},
	}

	errPromptExperiment = errors.New("unknown prompt experiment")
	errPromptArmsArgs   = errors.New("pass experiment and on together, or neither")
)

type promptExperiment struct {
	ID       string          `json:"id"`
	Kinds    []string        `json:"kinds,omitempty"`
	Top      bool            `json:"top,omitempty"`
	Unit     string          `json:"unit,omitempty"`
	Variants []promptVariant `json:"variants"`
}

type promptArms map[string]string

type promptTreeSum struct {
	Experiment               string  `json:"experiment"`
	Variant                  string  `json:"variant"`
	Trees                    int     `json:"trees"`
	MainLandings             int     `json:"mainLandings"`
	MedianCostPerMainLanding float64 `json:"medianCostPerMainLanding"`
}

type promptVariant struct {
	Name string `json:"name"`
	Text string `json:"text,omitempty"`
}

type promptArmsArgs struct {
	Experiment string `json:"experiment"`
	On         *bool  `json:"on"`
}

type promptExperimentState struct {
	promptExperiment
	On bool `json:"on"`
}

type promptArmsResult struct {
	Experiments []promptExperimentState `json:"experiments"`
}

type promptSum struct {
	Experiment          string  `json:"experiment"`
	Variant             string  `json:"variant"`
	N                   int     `json:"n"`
	Landed              int     `json:"landed"`
	MedianCostToLanding float64 `json:"medianCostToLanding"`
	ChangesShare        float64 `json:"changesShare"`
	Matured             int     `json:"matured"`
	RepairedShare       float64 `json:"repairedShare"`
}

func (a *app) promptArmsOff(ctx context.Context) []string {
	var off []string
	if found, err := a.host.StorageGet(ctx, promptArmsOffKey, &off); err != nil || !found {
		return nil
	}
	return off
}

func (a *app) newPromptArms(ctx context.Context, sessionID, kind string, inherited promptArms, child bool) promptArms {
	off := a.promptArmsOff(ctx)
	out := promptArms{}
	for _, e := range promptExperiments {
		switch {
		case !e.covers(kind, child):
		case child && e.byTree():
			if v, ok := inherited[e.ID]; ok {
				out[e.ID] = v
			}
		case !slices.Contains(off, e.ID):
			out[e.ID] = pickPromptVariant(sessionID, e)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (e promptExperiment) covers(kind string, child bool) bool {
	return (len(e.Kinds) == 0 || slices.Contains(e.Kinds, kind)) && !(e.Top && child)
}

func (e promptExperiment) byTree() bool {
	return e.Unit != promptUnitSession
}

func pickPromptVariant(sessionID string, e promptExperiment) string {
	names := make([]string, len(e.Variants))
	for i, v := range e.Variants {
		names[i] = v.Name
	}
	return pickArm(sessionID+"\x00"+e.ID, names)
}

func (a *app) promptArmsBlock(ctx context.Context, arms promptArms) []harness.ContentBlock {
	if len(arms) == 0 {
		return nil
	}
	off := a.promptArmsOff(ctx)
	var texts []string
	for _, e := range promptExperiments {
		if slices.Contains(off, e.ID) {
			continue
		}
		i := slices.IndexFunc(e.Variants, func(v promptVariant) bool { return v.Name == arms[e.ID] })
		if i >= 0 && e.Variants[i].Text != "" {
			texts = append(texts, e.Variants[i].Text)
		}
	}
	if len(texts) == 0 {
		return nil
	}
	return []harness.ContentBlock{{Type: "text", Text: strings.Join(texts, "\n\n")}}
}

func (a *app) promptArmsCommand(ctx context.Context, cmd pluginsdk.CommandRun, args promptArmsArgs) (any, error) {
	if (args.Experiment == "") != (args.On == nil) {
		return promptArmsResult{}, errPromptArmsArgs
	}
	off := a.promptArmsOff(ctx)
	if args.On != nil {
		if !a.userWord(cmd) {
			return promptArmsResult{}, errSettingUser
		}
		if !slices.ContainsFunc(promptExperiments, func(e promptExperiment) bool { return e.ID == args.Experiment }) {
			return promptArmsResult{}, errPromptExperiment
		}
		off = slices.DeleteFunc(off, func(id string) bool { return id == args.Experiment })
		if !*args.On {
			off = append(off, args.Experiment)
		}
		if err := a.host.StorageSet(ctx, promptArmsOffKey, off); err != nil {
			return promptArmsResult{}, err
		}
	}
	out := promptArmsResult{Experiments: []promptExperimentState{}}
	for _, e := range promptExperiments {
		out.Experiments = append(out.Experiments, promptExperimentState{promptExperiment: e, On: !slices.Contains(off, e.ID)})
	}
	return out, nil
}

func summarizePromptArms(rows []outcomeRow, now time.Time) []promptSum {
	type cell struct {
		promptSum
		costs    []float64
		verdicts int
		changes  int
		matured  int
		repaired int
	}
	cells := map[[2]string]*cell{}
	for _, r := range rows {
		for exp, variant := range r.PromptArms {
			key := [2]string{exp, variant}
			c := cells[key]
			if c == nil {
				c = &cell{promptSum: promptSum{Experiment: key[0], Variant: key[1]}}
				cells[key] = c
			}
			c.N++
			if r.Landing == nil {
				continue
			}
			c.Landed++
			c.costs = append(c.costs, r.CostToLanding)
			c.verdicts += len(r.Landing.Verdicts)
			c.changes += r.Landing.Changes
			if now.Sub(r.Landing.At) < repairs.Window {
				continue
			}
			c.matured++
			if len(r.Landing.Repairs) > 0 {
				c.repaired++
			}
		}
	}
	out := []promptSum{}
	for _, c := range cells {
		s := c.promptSum
		if len(c.costs) > 0 {
			s.MedianCostToLanding = median(c.costs)
		}
		s.Matured = c.matured
		if c.matured > 0 {
			s.RepairedShare = float64(c.repaired) / float64(c.matured)
		}
		if c.verdicts > 0 {
			s.ChangesShare = float64(c.changes) / float64(c.verdicts)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(x, y promptSum) int {
		return cmp.Or(strings.Compare(x.Experiment, y.Experiment), strings.Compare(x.Variant, y.Variant))
	})
	return out
}

func summarizePromptTrees(trees []treeRow) []promptTreeSum {
	type cell struct {
		promptTreeSum
		costs []float64
	}
	cells := map[[2]string]*cell{}
	for _, t := range trees {
		for exp, variant := range t.PromptArms {
			if !slices.ContainsFunc(promptExperiments, func(e promptExperiment) bool { return e.ID == exp && e.byTree() }) {
				continue
			}
			key := [2]string{exp, variant}
			c := cells[key]
			if c == nil {
				c = &cell{promptTreeSum: promptTreeSum{Experiment: exp, Variant: variant}}
				cells[key] = c
			}
			c.Trees++
			c.MainLandings += t.MainLandings
			if t.MainLandings > 0 {
				c.costs = append(c.costs, t.CostPerMainLanding)
			}
		}
	}
	out := []promptTreeSum{}
	for _, c := range cells {
		s := c.promptTreeSum
		if len(c.costs) > 0 {
			s.MedianCostPerMainLanding = median(c.costs)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(x, y promptTreeSum) int {
		return cmp.Or(strings.Compare(x.Experiment, y.Experiment), strings.Compare(x.Variant, y.Variant))
	})
	return out
}

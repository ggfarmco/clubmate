package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/texts"
)

const (
	maxOftenLine = 300
	blockBudget  = 1500
	oftenBudget  = 400
	charsPerTok  = 4
	readHalfDays = 14
	blockHead    = "[Clubmate memory] What you know from earlier sessions."
	blockFoot    = "More facts: memory_search (in English) before you explore a subsystem and before you write a fact; read one with memory_get, save one with memory_write."
	viaAgents    = "agents"
	viaFactory   = "factory"
)

type blockArgs struct {
	In       string `json:"in"`
	Session  string `json:"session"`
	Worktree string `json:"worktree"`
}

type blockOut struct {
	Text   string   `json:"text"`
	IDs    []string `json:"ids"`
	Tokens int      `json:"tokens"`
}

func (a *app) blockCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !pluginCaller(cmd, viaAgents) {
		return nil, errPluginOnly
	}
	var args blockArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	if args.Session == "" {
		return nil, errors.New("session is empty")
	}
	if !a.on(args.In) {
		return blockOut{IDs: []string{}}, nil
	}
	repo := ""
	if args.Worktree != "" {
		var err error
		if repo, err = a.repoOf(ctx, args.Worktree); err != nil {
			return nil, err
		}
	}
	scopes := []string{scopeUser}
	if isGuest(cmd) {
		scopes = []string{}
	}
	if repo != "" {
		scopes = append(scopes, repoPrefix+repo)
	}
	facts, err := a.store.List(ctx, scopes)
	if err != nil {
		return nil, err
	}
	out := renderBlock(facts, a.now())
	if len(out.IDs) > 0 {
		logError("journal block", a.store.Journal(ctx, Entry{Workspace: args.In, Session: args.Session, Kind: "push", Channel: "block", IDs: out.IDs, Tokens: out.Tokens}))
	}
	return out, nil
}

func renderBlock(facts []Fact, now time.Time) blockOut {
	var rules, rest []Fact
	for _, f := range facts {
		if f.Type == "feedback" || f.Type == "user" || f.Pinned {
			rules = append(rules, f)
		} else if f.Type != "note" {
			rest = append(rest, f)
		}
	}
	out := blockOut{IDs: []string{}}
	if len(rules)+len(rest) == 0 {
		return out
	}
	slices.SortStableFunc(rules, func(x, y Fact) int { return cmp.Compare(x.Key, y.Key) })
	slices.SortStableFunc(rest, func(x, y Fact) int {
		if c := cmp.Compare(readWeight(y, now), readWeight(x, now)); c != 0 {
			return c
		}
		return y.Updated.Compare(x.Updated)
	})
	var b strings.Builder
	b.WriteString(blockHead + "\n")
	if len(rules) > 0 {
		b.WriteString("Rules:\n")
		for _, f := range rules {
			b.WriteString("- " + cmp.Or(f.Description, f.Title) + "\n")
			out.IDs = append(out.IDs, f.ID)
		}
	}
	left := max(blockBudget*charsPerTok-b.Len()-len(blockFoot), oftenBudget*charsPerTok)
	var often strings.Builder
	for _, f := range rest {
		line := "- " + f.Key + ": " + texts.OneLine(cmp.Or(f.Description, f.Title), maxOftenLine) + "\n"
		need := len(line)
		if often.Len() == 0 {
			need += len("Often used:\n")
		}
		if need > left {
			break
		}
		if often.Len() == 0 {
			often.WriteString("Often used:\n")
		}
		often.WriteString(line)
		left -= need
		out.IDs = append(out.IDs, f.ID)
	}
	b.WriteString(often.String())
	b.WriteString(blockFoot)
	out.Text = b.String()
	out.Tokens = len(out.Text) / charsPerTok
	return out
}

func readWeight(f Fact, now time.Time) float64 {
	if f.ReadCount == 0 || f.LastRead.IsZero() {
		return 0
	}
	days := now.Sub(f.LastRead).Hours() / 24
	return float64(f.ReadCount) / (1 + days/readHalfDays)
}

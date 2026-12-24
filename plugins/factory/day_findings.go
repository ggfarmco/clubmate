package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"clubmate/plugins/factory/internal/dayretro"
)

const findingsKey = "findings/"

func (a *app) keepFindings(ws string, c Card) {
	a.launchAsync(ws, findingsKey+c.ID, func(ctx context.Context) error {
		return a.readFindings(ctx, ws, []Card{c})
	}, func(error, int) {})
}

func (a *app) retryFindings(ws string) {
	a.pl.mu.Lock()
	var cards []string
	for key := range a.pl.failed {
		if card, ok := strings.CutPrefix(key, findingsKey); ok {
			cards = append(cards, card)
		}
	}
	a.pl.mu.Unlock()
	for _, id := range cards {
		if c, ok := a.store.card(ws, id); ok {
			a.keepFindings(ws, c)
		}
	}
}

func (a *app) readFindings(ctx context.Context, ws string, cards []Card) error {
	ends, have, owner := map[string][]dayretro.LandEnd{}, map[string][]dayretro.Finding{}, map[string]string{}
	var runs []string
	for _, c := range cards {
		stored, err := a.days.Findings(ctx, ws, c.ID)
		if err != nil {
			return err
		}
		if err := a.tl.load(ctx, ws, c.ID); err != nil {
			return err
		}
		of := landEnds(c, a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)))
		if len(dayretro.Unanswered(of, stored)) == 0 {
			continue
		}
		ends[c.ID], have[c.ID] = of, stored
		for _, run := range landRuns(c, of) {
			owner[run] = c.ID
			runs = append(runs, run)
		}
	}
	if len(runs) == 0 {
		return nil
	}
	read, err := a.exec.Findings(ctx, ws, runs)
	if err != nil {
		return fmt.Errorf("read the findings of the landings: %w", err)
	}
	for card, of := range ends {
		rows := have[card]
		for _, f := range read {
			if owner[f.Run] == card {
				rows = append(rows, f)
			}
		}
		if err := a.days.AddFindings(ctx, ws, card, dayretro.WithNone(of, rows)); err != nil {
			return err
		}
	}
	return nil
}

func landEnds(c Card, entries []Entry) []dayretro.LandEnd {
	last := ""
	if len(c.LandRuns) > 0 {
		last = c.LandRuns[len(c.LandRuns)-1]
	}
	var out []dayretro.LandEnd
	for _, e := range entries {
		if e.Kind != entryMark || !strings.HasPrefix(e.Text, markRefused) && !strings.HasPrefix(e.Text, markLanded) {
			continue
		}
		if run := cmp.Or(e.Run, last); run != "" {
			out = append(out, dayretro.LandEnd{Run: run, At: e.At})
		}
	}
	return out
}

func landRuns(c Card, ends []dayretro.LandEnd) []string {
	runs := slices.Clone(c.LandRuns)
	for _, end := range ends {
		if !slices.Contains(runs, end.Run) {
			runs = append(runs, end.Run)
		}
	}
	return runs
}

package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
)

const (
	handoffLimitKey   = "handoff.limit"
	handoffLimitID    = "handoff-limit"
	handoffNever      = "never"
	handoffLimitHint  = "Sessions with Handoff Over or Either move to a fresh session past this, when a turn ends. Running sessions follow it too; sessions already past it hand off at their next turn end. The context ring counts up to it."
	handoffNeverHint  = "No session hands itself off for its context. New sessions start with Handoff Off. Running sessions follow it from their next turn end. The context ring counts up to the window."
	handoffNeverLabel = "Over the limit (Never in Settings)"
	handoffNeverHelp  = "Hands the session off to a fresh one by itself when a turn ends: after it landed into the default branch with no child running. The context limit is Never in Settings › Agents › Hand off over"
)

var handoffLimits = []int{100_000, 150_000, 200_000, 250_000, 300_000, 400_000, 500_000}

func kTokens(n int) string {
	return strconv.Itoa(n/1000) + "k"
}

func parseHandoffLimit(value string) (int, bool) {
	if value == handoffNever {
		return -1, true
	}
	n, err := strconv.Atoi(strings.TrimSuffix(value, "k"))
	if err != nil || !strings.HasSuffix(value, "k") || !slices.Contains(handoffLimits, n*1000) {
		return 0, false
	}
	return n * 1000, true
}

func (a *app) loadHandoffLimit(ctx context.Context) {
	limit := handoffLimit
	var value string
	found, err := a.host.StorageGet(ctx, handoffLimitKey, &value)
	if err != nil {
		logError("read the handoff limit setting", err)
	}
	if n, ok := parseHandoffLimit(value); err == nil && found && ok {
		limit = n
	}
	a.handoffAt.Store(int64(limit))
}

func (a *app) setHandoffLimit(ctx context.Context, value string) error {
	limit, ok := parseHandoffLimit(value)
	if !ok {
		return fmt.Errorf("%w: %s=%s", errUnknownValue, handoffLimitID, value)
	}
	if err := a.host.StorageSet(ctx, handoffLimitKey, value); err != nil {
		return err
	}
	a.handoffAt.Store(int64(limit))
	a.refreshSettings(ctx)
	a.renderAll(ctx)
	return nil
}

func (a *app) contextLimit() int {
	return cmp.Or(int(a.handoffAt.Load()), handoffLimit)
}

func limitValue(limit int) string {
	if limit < 0 {
		return handoffNever
	}
	return kTokens(limit)
}

func handoffLimitOptions(limit int) ([]sdui.Option, string) {
	options := make([]sdui.Option, 0, len(handoffLimits)+1)
	for _, n := range handoffLimits {
		options = append(options, sdui.Option{Value: kTokens(n), Label: kTokens(n)})
	}
	options = append(options, sdui.Option{Value: handoffNever, Label: "Never"})
	return options, limitValue(limit)
}

func handoffOptions(limit int) []sdui.Option {
	limit = cmp.Or(limit, handoffLimit)
	options := make([]sdui.Option, 0, len(handoffChoices))
	for _, c := range handoffChoices {
		label := c.label
		switch {
		case c.value == handoffContext && limit < 0:
			label = handoffNeverLabel
		case c.value == handoffContext:
			label = "Over " + kTokens(limit)
		}
		options = append(options, sdui.Option{Value: c.value, Label: label})
	}
	return options
}

func handoffHelpFor(limit int) string {
	limit = cmp.Or(limit, handoffLimit)
	if limit < 0 {
		return handoffNeverHelp
	}
	return fmt.Sprintf(handoffHelp, kTokens(limit))
}

func handoffEnd(rec record, limit int) int {
	limit = cmp.Or(limit, handoffLimit)
	if limit < 0 || !handoffOn(rec.Handoff, handoffContext) {
		return 0
	}
	return limit
}

func handoffRow(rec record, u *acp.UsageUpdate, limit int) string {
	limit = cmp.Or(limit, handoffLimit)
	landed := handoffOn(rec.Handoff, handoffLanded)
	if limit < 0 {
		switch rec.Handoff {
		case handoffContext:
			return "off (limit Never in Settings)"
		case handoffEither:
			return "after landing (limit Never in Settings)"
		}
	}
	if !handoffOn(rec.Handoff, handoffContext) {
		if landed {
			return "after landing"
		}
		return "off"
	}
	at := "at " + kTokens(limit)
	switch {
	case u != nil && u.Size > 0 && u.Size < limit:
		at = "the " + kilo(u.Size) + " window ends first"
	case u != nil && u.Used > limit && turnActive(rec):
		at += ", when this turn ends"
	case !landed:
		at += ", when a turn ends"
	}
	if landed {
		return at + " or after landing"
	}
	return at
}

func contextLine(rec record, u *acp.UsageUpdate, limit int) string {
	if u == nil || u.Size <= 0 {
		return ""
	}
	end := contextDenominator(u, handoffEnd(rec, limit))
	line := kilo(u.Used) + " of " + kilo(end) + " · "
	if at := handoffEnd(rec, limit); at > u.Size {
		return line + "the window ends before the " + kTokens(at) + " handoff"
	}
	switch row := handoffRow(rec, u, limit); {
	case row == "off":
		line += "no handoff"
	case strings.HasPrefix(row, "off "):
		line += "no handoff" + strings.TrimPrefix(row, "off")
	default:
		line += "hands off " + row
	}
	if end != u.Size {
		line += " · window " + kilo(u.Size)
	}
	return line
}

func (sc screen) handoffEnd() int {
	return handoffEnd(sc.View.Session, sc.HandoffLimit)
}

func handoffHint(limit int) string {
	if limit < 0 {
		return handoffNeverHint
	}
	return handoffLimitHint
}

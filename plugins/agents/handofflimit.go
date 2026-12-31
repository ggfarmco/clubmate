package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
)

const (
	handoffLimitKey   = "handoff.limit"
	handoffLimitID    = "handoff-limit"
	handoffNever      = "never"
	handoffOwn        = "default"
	handoffOwnLabel   = "Agent default"
	handoffLimitHint  = "Applies to sessions with Handoff set to Over or Either."
	handoffNoWindow   = "Waiting for the window size"
	handoffNeverHint  = "New sessions start with Handoff Off."
	handoffNeverLabel = "Over the limit (Never in Settings)"
	handoffNeverHelp  = "Hands the session off to a fresh one by itself when a turn ends: after it landed into the default branch with no child running. The context limit is Never in Settings › Agents › Automatic actions"
)

var handoffShares = []int{60, 70, 80, 90}

var handoffLimits = []int{100_000, 150_000, 200_000, 250_000, 300_000, 400_000, 500_000}

func kTokens(n int) string {
	return strconv.Itoa(n/1000) + "k"
}

func (a *app) loadHandoffLimit(ctx context.Context) {
	var rule handoffRule
	var value string
	found, err := a.host.StorageGet(ctx, handoffLimitKey, &value)
	if err != nil {
		logError("read the handoff limit setting", err)
	}
	if stored, ok := parseHandoffLimit(value); err == nil && found && ok {
		rule = stored
	}
	a.handoffAt.Store(&rule)
}

func (a *app) setHandoffLimit(ctx context.Context, value string) error {
	rule, ok := parseHandoffLimit(value)
	if !ok {
		return fmt.Errorf("%w: %s=%s", errUnknownValue, handoffLimitID, value)
	}
	if err := a.host.StorageSet(ctx, handoffLimitKey, value); err != nil {
		return err
	}
	a.handoffAt.Store(&rule)
	a.refreshSettings(ctx)
	a.renderAll(ctx)
	return nil
}

// contextRule is what the user picked in Settings. handoffRule.of gives the rule of one agent.
func (a *app) contextRule() handoffRule {
	if rule := a.handoffAt.Load(); rule != nil {
		return *rule
	}
	return handoffRule{}
}

// limitValue is the choice in Settings.
func limitValue(rule handoffRule) string {
	if rule == (handoffRule{}) {
		return handoffOwn
	}
	return rule.words(0)
}

func handoffLimitOptions(rule handoffRule) ([]sdui.Option, string) {
	shares := handoffShares
	if rule.Percent > 0 && !slices.Contains(shares, rule.Percent) {
		shares = slices.Sorted(slices.Values(append(slices.Clone(shares), rule.Percent)))
	}
	options := make([]sdui.Option, 0, len(handoffLimits)+len(shares)+2)
	options = append(options, sdui.Option{Value: handoffOwn, Label: handoffOwnLabel})
	for _, n := range shares {
		share := strconv.Itoa(n) + percentSign
		options = append(options, sdui.Option{Value: share, Label: share + " of the window"})
	}
	for _, n := range handoffLimits {
		options = append(options, sdui.Option{Value: kTokens(n), Label: kTokens(n) + " tokens"})
	}
	options = append(options, sdui.Option{Value: handoffNever, Label: "Never"})
	return options, limitValue(rule)
}

func handoffOptions(rule handoffRule, window int) []sdui.Option {
	options := make([]sdui.Option, 0, len(handoffChoices))
	for _, c := range handoffChoices {
		label := c.label
		switch {
		case c.value == handoffContext && rule.Never:
			label = handoffNeverLabel
		case c.value == handoffContext:
			label = "Over " + rule.words(window)
		}
		options = append(options, sdui.Option{Value: c.value, Label: label})
	}
	return options
}

func handoffHelpFor(rule handoffRule, window int) string {
	if rule.Never {
		return handoffNeverHelp
	}
	return fmt.Sprintf(handoffHelp, rule.words(window))
}

func handoffEnd(rec record, u *harness.UsageUpdate, rule handoffRule) int {
	if !handoffOn(rec.Handoff, handoffContext) {
		return 0
	}
	return rule.at(windowOf(u))
}

// windowOf is zero until the agent tells the size of its window.
func windowOf(u *harness.UsageUpdate) int {
	if u == nil {
		return 0
	}
	return u.Size
}

func handoffRow(rec record, u *harness.UsageUpdate, rule handoffRule) string {
	landed := handoffOn(rec.Handoff, handoffLanded)
	if rule.Never {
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
	limit := rule.at(windowOf(u))
	at := "at " + rule.words(windowOf(u))
	if limit > 0 && limit != rule.Tokens {
		at += " (" + kilo(limit) + ")"
	}
	switch {
	case u != nil && u.Used > 0 && limit == 0:
		return handoffNoWindow
	case u != nil && u.Size > 0 && u.Size < limit:
		at = "the " + kilo(u.Size) + " window ends first"
	case u != nil && limit > 0 && u.Used > limit && turnActive(rec):
		at += ", when this turn ends"
	case !landed:
		at += ", when a turn ends"
	}
	if landed {
		return at + " or after landing"
	}
	return at
}

func contextLine(rec record, u *harness.UsageUpdate, rule handoffRule) string {
	if u == nil || u.Size <= 0 {
		return ""
	}
	line := kilo(u.Used) + " of " + kilo(u.Size) + " · "
	if at := handoffEnd(rec, u, rule); at > u.Size {
		return line + "the window ends before the " + kTokens(at) + " handoff"
	}
	switch row := handoffRow(rec, u, rule); {
	case row == "off":
		line += "no handoff"
	case strings.HasPrefix(row, "off "):
		line += "no handoff" + strings.TrimPrefix(row, "off")
	default:
		line += "hands off " + row
	}
	return line
}

func (sc screen) handoffEnd() int {
	return handoffEnd(sc.View.Session, sc.View.Usage, sc.HandoffRule)
}

// handoffSummary is the line of the folded group in Settings.
func handoffSummary(rule handoffRule) string {
	switch {
	case rule == handoffRule{}:
		return "Handoff · " + handoffOwnLabel
	case rule.Percent > 0:
		return "Handoff at " + rule.words(0) + " of the window"
	}
	return "Handoff at " + rule.words(0) + " tokens"
}

// handoffHint tells what the choice means for each agent, since each one has a rule of its own.
func handoffHint(rule handoffRule) string {
	var lines []string
	switch {
	case rule.Never:
		return handoffNeverHint
	case rule.Percent > 0:
		return handoffLimitHint
	}
	for _, ag := range agent.All() {
		own := handoffRule{}.of(ag)
		switch {
		case rule.Tokens > 0 && own.Percent > 0:
			lines = append(lines, fmt.Sprintf("%s hands off at %d%% if it reaches that point first.", ag.Label(), own.Percent))
		case rule.Tokens > 0:
		case own.Tokens > 0:
			lines = append(lines, ag.Label()+" uses "+kTokens(own.Tokens)+" tokens.")
		default:
			lines = append(lines, fmt.Sprintf("%s uses %d%% of its context window.", ag.Label(), own.Percent))
		}
	}
	return cmp.Or(strings.Join(lines, " "), handoffLimitHint)
}

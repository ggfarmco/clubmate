package main

import (
	"context"
	"math"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/internal/agentsapi"
)

const contextWarnPercent = 80

var shareLabels = map[string]string{limits.FiveHour: agentsapi.WindowLabel(agentsapi.FiveHours), limits.SevenDay: agentsapi.WindowLabel(agentsapi.SevenDays)}

func spendParent(rec record) string {
	if rec.ParentSession != "" {
		return rec.ParentSession
	}
	if rec.GateFor != nil {
		return rec.GateFor.Lander
	}
	return ""
}

func (a *app) spendTree() limits.Tree {
	return a.roster.spendTree(a)
}

func (a *app) sharesChanged(ids []string) {
	for _, id := range ids {
		if s := a.session(id); s != nil {
			s.changed(changeUsage, false)
		}
	}
}

func (a *app) usageCommand(_ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	return quotasPart(a).report(cmd), nil
}

func shareParts(share map[string]float64) []string {
	var out []string
	for _, name := range limits.Windows {
		if v, ok := share[name]; ok && v > 0 {
			out = append(out, limits.Amount(v)+" of "+shareLabels[name])
		}
	}
	return out
}

func shareWords(share map[string]float64) map[string]string {
	out := map[string]string{}
	for _, name := range limits.Windows {
		if word := limits.Amount(share[name]); word != "" {
			out[name] = word
		}
	}
	return out
}

func shareDetail(share map[string]float64) string {
	return strings.Join(shareParts(share), " · ")
}

func shareLabel(share map[string]float64) string {
	if v := share[limits.FiveHour]; v >= 0.5 {
		return limits.Amount(v) + " of " + shareLabels[limits.FiveHour]
	}
	return ""
}

func usageLabel(u *harness.UsageUpdate) string {
	fill, ok := contextFill(u)
	if !ok {
		return ""
	}
	return strconv.Itoa(fill) + "% context"
}

// contextFill is the share of the whole window, also when the session hands off before its end.
func contextFill(u *harness.UsageUpdate) (int, bool) {
	if windowOf(u) <= 0 {
		return 0, false
	}
	return min(int(math.Round(float64(u.Used)*100/float64(u.Size))), 100), true
}

// contextWarns reports whether the context comes near to the handoff, or to the end of the window when that is first.
func contextWarns(u *harness.UsageUpdate, handoff int) bool {
	end := windowOf(u)
	if handoff > 0 && handoff < end {
		end = handoff
	}
	return end > 0 && u.Used*100 >= end*contextWarnPercent
}

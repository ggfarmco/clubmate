package main

import (
	"context"
	"math"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/limits"
)

const contextWarnPercent = 80

var shareLabels = map[string]string{limits.FiveHour: "5h", limits.SevenDay: "7d"}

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

func (a *app) usageCommand(context.Context, pluginsdk.CommandRun) (any, error) {
	return a.usage.Report(a.spendTree()), nil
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

func usageLabel(u *acp.UsageUpdate, end int) string {
	fill, ok := contextFill(u, end)
	if !ok {
		return ""
	}
	return strconv.Itoa(fill) + "% context"
}

func contextDenominator(u *acp.UsageUpdate, end int) int {
	if end > 0 && end < u.Size {
		return end
	}
	return u.Size
}

func contextFill(u *acp.UsageUpdate, end int) (int, bool) {
	if u == nil || u.Size <= 0 {
		return 0, false
	}
	return min(int(math.Round(float64(u.Used)*100/float64(contextDenominator(u, end)))), 100), true
}

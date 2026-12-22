package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/metrics"
)

const (
	fewestMacs  = 5
	macNowDays  = 3
	macDays     = 10
	macsTimeout = 45 * time.Second
)

type macsReply struct {
	Days      []metrics.StoredDay   `json:"days"`
	Documents []metrics.MacDocument `json:"documents"`
}

func (a *app) compareMacs(ctx context.Context, through string) *macReport {
	ctx, cancel := context.WithTimeout(ctx, macsTimeout)
	defer cancel()
	end, err := time.Parse(metrics.DayFormat, through)
	if err != nil {
		return nil
	}
	stored, err := a.readMacs(ctx, "")
	if err != nil {
		logError("read the speed of other Macs", err)
		return nil
	}
	first := end.AddDate(0, 0, 1-macDays).Format(metrics.DayFormat)
	documents := map[string][]metrics.MacDocument{}
	for _, d := range stored.Days {
		if d.Day < first || d.Day > through || d.Installs < fewestMacs {
			continue
		}
		reply, err := a.readMacs(ctx, d.Day)
		if err != nil {
			logError("read the speed of other Macs", err)
			return nil
		}
		documents[d.Day] = reply.Documents
	}
	own := ""
	if s := a.sharing(); s.consent != nil {
		own = macOf(s.consent.ID)
	}
	return compareDocuments(documents, end, own)
}

func (a *app) readMacs(ctx context.Context, day string) (macsReply, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	args := map[string]string{"kind": metrics.KindSpeed}
	if day != "" {
		args["day"] = day
	}
	var reply macsReply
	if err := a.h.RunCommand(ctx, cmdid.RemoteMetricsRead, "", args, &reply); err != nil {
		return macsReply{}, fmt.Errorf("%s: %w", cmdid.RemoteMetricsRead, err)
	}
	return reply, nil
}

func compareDocuments(documents map[string][]metrics.MacDocument, end time.Time, own string) *macReport {
	day := func(back int) string { return end.AddDate(0, 0, -back).Format(metrics.DayFormat) }
	r := &macReport{Now: [2]string{day(macNowDays - 1), day(0)}, Before: [2]string{day(macDays - 1), day(macNowDays)}}
	now, before := map[string][]useDay{}, map[string][]useDay{}
	for date, list := range documents {
		for _, doc := range list {
			if doc.V != metrics.Version || doc.Mac == own || metrics.CheckRows(doc.Rows) != nil {
				continue
			}
			window := before
			if date >= r.Now[0] {
				window = now
			}
			window[doc.Mac] = append(window[doc.Mac], newUseDay(metrics.DayFile{Day: date, Rows: doc.Rows}))
		}
	}
	for _, name := range slices.Concat(actionNames, screenNames) {
		var ratios []float64
		for mac, days := range now {
			if ratio := macRatio(before[mac], days, name.Action); ratio > 0 {
				ratios = append(ratios, ratio)
			}
		}
		if len(ratios) >= fewestMacs {
			r.Rows = append(r.Rows, macRow{Label: name.Label, Macs: len(ratios), Ratio: middle(ratios)})
		}
	}
	return r
}

func macRatio(before, now []useDay, action string) float64 {
	most, ratio := 0.0, 0.0
	for level := range metrics.MaxLevel + 1 {
		b, n := merge(before, action, level, ""), merge(now, action, level, "")
		if b.N() < enough[median] || n.N() < enough[median] || n.N() <= most {
			continue
		}
		most, ratio = n.N(), n.Quantile(quantiles[median])/b.Quantile(quantiles[median])
	}
	return ratio
}

func macOf(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

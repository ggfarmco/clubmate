package main

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const limitStopsAge = 90 * 24 * time.Hour

type cardLog struct {
	Card Card
	Log  []spell
}

func limitStops(cards []cardLog, now time.Time) []agentsapi.CardStop {
	out := []agentsapi.CardStop{}
	for _, c := range cards {
		for i, s := range c.Log {
			if s.State != stateWaitsForLimit || s.Limit == nil || s.Limit.Runtime == "" {
				continue
			}
			var end time.Time
			if i+1 < len(c.Log) {
				end = c.Log[i+1].At
				if end.UnixMilli() <= s.At.UnixMilli() || now.Sub(end) > limitStopsAge {
					continue
				}
			}
			out = append(out, agentsapi.CardStop{
				ID: c.Card.ID + "@" + strconv.FormatInt(s.At.UnixMilli(), 10), Card: c.Card.ID, Number: c.Card.Number, Part: c.Card.part(), Title: c.Card.Title,
				Limit: *s.Limit, From: s.At, End: end,
			})
		}
	}
	slices.SortFunc(out, func(x, y agentsapi.CardStop) int { return cmp.Or(y.From.Compare(x.From), cmp.Compare(x.ID, y.ID)) })
	return out[:min(len(out), agentsapi.LimitMostStops)]
}

func cardLimit(c Card) *agentsapi.Limit {
	k := c.atWork()
	if k == nil {
		return c.Limit
	}
	var first *seat
	for i := range k.Seats {
		s := &k.Seats[i]
		if s.open() && s.Limited && s.Limit != nil && (first == nil || backBefore(s.LimitBack, first.LimitBack)) {
			first = s
		}
	}
	if first == nil {
		return nil
	}
	return first.Limit
}

func backBefore(x, y *time.Time) bool {
	return x != nil && (y == nil || x.Before(*y))
}

func (c Card) keepLimits() Card {
	if c.State != stateWaitsForLimit {
		c.Limit = nil
	}
	c.council, c.ballot = c.council.keepLimits(), c.ballot.keepLimits()
	return c
}

func (k *council) keepLimits() *council {
	stale := func(s seat) bool { return s.Limit != nil && !s.Limited }
	if k == nil || !slices.ContainsFunc(k.Seats, stale) {
		return k
	}
	out := k.clone()
	for i := range out.Seats {
		if stale(out.Seats[i]) {
			out.Seats[i].Limit = nil
		}
	}
	return out
}

func sameLimit(x, y *agentsapi.Limit) bool {
	return x == nil && y == nil || x != nil && y != nil && x.Same(*y)
}

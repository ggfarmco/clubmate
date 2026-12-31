package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/automation"
)

var errActTwice = errors.New("this request changed the card already")

// acts is what a card knows of the requests that changed it. Owed are the entries of an act that is not in the timeline yet: a repeat after a cut writes them.
type acts struct {
	Applied []pluginsdk.Applied `json:"applied,omitempty"`
	Owed    map[string][]Entry  `json:"owed,omitempty"`
}

// madeBy names what a request makes: the same request gives the same id. A caller without a request id gets none, and nothing is remembered.
func madeBy(prefix string, cmd pluginsdk.CommandRun) string {
	if cmd.RequestID == "" {
		return ""
	}
	return automation.NewID(prefix, cmd)
}

func actOf(cmd pluginsdk.CommandRun) string { return madeBy(actPrefix, cmd) }

func (x acts) state(act string) string { return pluginsdk.AppliedState(x.Applied, act) }

func (x acts) start(act string, entries []Entry, now time.Time) (acts, []Entry) {
	if act == "" {
		return x, entries
	}
	entries = slices.Clone(entries)
	for i := range entries {
		if entries[i].ID == "" {
			entries[i].ID = hashID(entryPrefix, act, strconv.Itoa(i))
		}
	}
	out := acts{Applied: pluginsdk.StartApplied(x.Applied, act, now), Owed: maps.Clone(x.Owed)}
	if out.Owed == nil {
		out.Owed = map[string][]Entry{}
	}
	out.Owed[act] = entries
	maps.DeleteFunc(out.Owed, func(act string, _ []Entry) bool { return out.state(act) == "" })
	return out, entries
}

// owed are the entries of an act that was cut, with the time of the act.
func (x acts) owed(act string) []Entry {
	out := slices.Clone(x.Owed[act])
	i := slices.IndexFunc(x.Applied, func(a pluginsdk.Applied) bool { return a.ID == act })
	for n := range out {
		if out[n].At.IsZero() && i >= 0 {
			out[n].At = x.Applied[i].At
		}
	}
	return out
}

func (x acts) finish(act string, now time.Time) acts {
	out := acts{Applied: pluginsdk.FinishApplied(pluginsdk.StartApplied(x.Applied, act, now), act), Owed: maps.Clone(x.Owed)}
	delete(out.Owed, act)
	return out
}

func (x acts) clone() acts {
	return acts{Applied: slices.Clone(x.Applied), Owed: maps.Clone(x.Owed)}
}

// actDone keeps that the act is over: from now on a repeat gets the answer and changes nothing.
func (a *app) actDone(ctx context.Context, ws, card, act string) {
	if act == "" {
		return
	}
	_, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		c.acts = c.acts.finish(act, a.now())
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: keep the end of a request on card %s: %v\n", card, err)
	}
}

// repeated answers a request that changed the card before. When the first try was cut before its entries were in the timeline, it writes them now.
func (a *app) repeated(ctx context.Context, ws, card, act string) (c Card, entries []Entry, ok bool, err error) {
	c, found := a.store.card(ws, card)
	state := c.acts.state(act)
	if !found || state == "" {
		return c, nil, false, nil
	}
	if state == pluginsdk.AppliedStarted {
		if entries, err = a.finish(ctx, ws, c, c.acts.owed(act)); err != nil {
			return c, nil, true, err
		}
		a.closeAsks(ctx, ws, card)
		a.actDone(ctx, ws, card, act)
		c, _ = a.store.card(ws, card)
		return c, orEmpty(entries), true, nil
	}
	if err := a.tl.load(ctx, ws, card); err != nil {
		return c, nil, true, err
	}
	return c, a.entriesOf(ws, card, act), true, nil
}

// postedBefore answers a repeat of a post that went through. A post that was cut has no mark, and its repeat goes the whole way again under the same ids.
func (a *app) postedBefore(ctx context.Context, ws string, c Card, act, post string) (*threadPostReply, bool, error) {
	if c.acts.state(act) == "" {
		return nil, false, nil
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return nil, true, err
	}
	e, ok := a.postOf(ws, c.ID, post)
	if !ok {
		return nil, false, nil
	}
	return newPostReply(e), true, nil
}

func (a *app) entriesOf(ws, card, act string) []Entry {
	byID := map[string]Entry{}
	for _, e := range a.tl.list(ws, card, 0, a.tl.count(ws, card)) {
		byID[e.ID] = e
	}
	out := []Entry{}
	for i := 0; ; i++ {
		e, ok := byID[hashID(entryPrefix, act, strconv.Itoa(i))]
		if !ok {
			return out
		}
		out = append(out, e)
	}
}

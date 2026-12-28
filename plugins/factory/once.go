package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"clubmate/pkg/pluginsdk"
)

var errActTwice = errors.New("this request changed the card already")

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

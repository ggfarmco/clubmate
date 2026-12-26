package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

const (
	pinPrefix = "pin/"
	viaWiki   = "wiki"
)

var (
	errPinPlace = errors.New("invalid_params: kind must be wiki, task or card, with a ref, and a title for a page and a task")
	errPinCards = errors.New("invalid_params: cards must name 1 to 200 cards, as in [\"#47\"]")
	errPinUser  = errors.New("only the user can attach a card here")
	errUnpin    = errors.New("only the user can detach a card")
	errPinWatch = errors.New("this board runs on another Mac: a card is attached only there")
)

type pin struct {
	Workspace string     `json:"workspace"`
	Card      string     `json:"card"`
	Number    int        `json:"number"`
	Title     string     `json:"title"`
	Kind      string     `json:"kind"`
	Ref       string     `json:"ref"`
	Place     string     `json:"place,omitempty"`
	By        string     `json:"by"`
	At        time.Time  `json:"at"`
	Off       *time.Time `json:"off,omitempty"`
}

type pins struct {
	write  sync.Mutex
	loaded bool
	kept   atomic.Pointer[map[string]pin]
}

type (
	attachArgs = factoryapi.Attach
	detachArgs = factoryapi.Detach
)

func (p pin) key() string {
	return pinPrefix + p.Workspace + "/" + p.Card + "/" + p.Kind + "/" + p.Ref
}

func (p pin) other(card string) string {
	if p.Card == card {
		return p.Ref
	}
	return p.Card
}

func (p pin) has(card string) bool {
	return p.Card == card || p.Kind == placeCard && p.Ref == card
}

func (p pin) at(ws string, place factoryapi.PinPlace) bool {
	switch {
	case p.Kind != place.Kind:
		return false
	case p.Kind == placeCard:
		return p.Workspace == ws && p.has(place.Ref)
	}
	return p.Ref == place.Ref && (p.Kind == placeWiki || p.Workspace == ws)
}

func (p *pins) all() map[string]pin {
	if kept := p.kept.Load(); kept != nil {
		return *kept
	}
	return nil
}

func (p *pins) list(keep func(pin) bool) []pin {
	var out []pin
	for _, one := range p.all() {
		if one.Off == nil && keep(one) {
			out = append(out, one)
		}
	}
	slices.SortFunc(out, func(x, y pin) int { return cmp.Or(y.At.Compare(x.At), cmp.Compare(y.Number, x.Number)) })
	return out
}

func (a *app) loadPinsLocked(ctx context.Context) error {
	if a.pins.loaded {
		return nil
	}
	kept := map[string]pin{}
	if err := loadEach(ctx, a.store.h, pinPrefix, func(p pin) { kept[p.key()] = p }); err != nil {
		return fmt.Errorf("read the attached cards: %w", err)
	}
	a.pins.kept.Store(&kept)
	a.pins.loaded = true
	return nil
}

func (a *app) loadPins(ctx context.Context) error {
	if a.pins.kept.Load() != nil {
		return nil
	}
	a.pins.write.Lock()
	defer a.pins.write.Unlock()
	return a.loadPinsLocked(ctx)
}

func attachCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args attachArgs) (any, error) {
	user := cmd.IsOwner(viaWiki, viaBacklog)
	switch {
	case !user && (cmd.Via != viaWiki || args.Kind != placeWiki):
		return nil, errPinUser
	case a.watches():
		return nil, errPinWatch
	case len(args.Cards) == 0 || len(args.Cards) > maxWikiPins:
		return nil, errPinCards
	}
	place, err := a.pinPlace(cmd.WorkspaceID, args.PinPlace)
	if err != nil {
		return nil, err
	}
	cards := make([]Card, 0, len(args.Cards))
	for _, ref := range args.Cards {
		c, err := a.wholeCard(cmd.WorkspaceID, ref)
		if err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return a.attach(ctx, cmd.WorkspaceID, cmp.Or(cmd.Caller, string(userLocal)), place, cards, args.Auto)
}

func detachCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args detachArgs) (any, error) {
	if !cmd.IsOwner(viaWiki, viaBacklog) {
		return nil, errUnpin
	}
	if args.Card == "" || args.Kind == "" || args.Ref == "" {
		return nil, errPinPlace
	}
	return a.detach(ctx, cmd.WorkspaceID, args)
}

func (a *app) wholeCard(ws, ref string) (Card, error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "#")
	c, ok := a.store.card(ws, ref)
	if ok && c.Part != nil {
		c, ok = a.parentOf(ws, c)
	}
	if ok {
		return c, nil
	}
	return a.findCard(ws, ref)
}

func (a *app) pinPlace(ws string, place factoryapi.PinPlace) (factoryapi.PinPlace, error) {
	switch place.Kind {
	case placeWiki, placeTask:
		if id, err := strconv.Atoi(place.Ref); place.Kind == placeTask && (err != nil || id <= 0) || place.Ref == "" || place.Title == "" {
			return place, errPinPlace
		}
		return place, nil
	case placeCard:
		c, err := a.wholeCard(ws, place.Ref)
		return factoryapi.PinPlace{Kind: placeCard, Ref: c.ID, Title: c.Title}, err
	}
	return place, errPinPlace
}

func newPin(ws, by string, place factoryapi.PinPlace, c Card, on Card, at time.Time) pin {
	p := pin{Workspace: ws, Card: c.ID, Number: c.Number, Title: c.Title, Kind: place.Kind, Ref: place.Ref, Place: place.Title, By: by, At: at}
	if place.Kind == placeCard && on.ID < c.ID {
		p.Card, p.Number, p.Title, p.Ref, p.Place = on.ID, on.Number, on.Title, c.ID, c.Title
	}
	return p
}

func (a *app) attach(ctx context.Context, ws, by string, place factoryapi.PinPlace, cards []Card, auto bool) (factoryapi.Attached, error) {
	out := factoryapi.Attached{Attached: []string{}}
	on, _ := a.store.card(ws, place.Ref)
	a.pins.write.Lock()
	defer a.pins.write.Unlock()
	if err := a.loadPinsLocked(ctx); err != nil {
		return out, err
	}
	kept := maps.Clone(a.pins.all())
	var added []pin
	var failed error
	for _, c := range cards {
		p := newPin(ws, by, place, c, on, a.now())
		_, had := kept[p.key()]
		no := pinRefusal(kept, ws, place, c, on)
		if had && auto && no.why != pinThere {
			no = refusal{why: pinDetached}
		}
		if no.why != pinFree {
			out.Skipped = append(out.Skipped, factoryapi.Skipped{Card: c.ID, Why: no.words().reply})
			continue
		}
		if failed = a.store.h.StorageSet(ctx, p.key(), p); failed != nil {
			failed = fmt.Errorf("attach card #%d: %w", c.Number, failed)
			break
		}
		kept[p.key()] = p
		added = append(added, p)
		out.Attached = append(out.Attached, c.ID)
	}
	a.pinsChanged(kept, added...)
	return out, failed
}

func (a *app) detach(ctx context.Context, ws string, args detachArgs) (factoryapi.Detached, error) {
	card, place, out := args.Card, args.PinPlace, factoryapi.Detached{}
	a.pins.write.Lock()
	defer a.pins.write.Unlock()
	if err := a.loadPinsLocked(ctx); err != nil {
		return out, err
	}
	kept := maps.Clone(a.pins.all())
	for key, p := range kept {
		if p.Off != nil || !p.has(card) || !p.at(ws, place) || p.Kind == placeCard && p.other(card) != place.Ref {
			continue
		}
		if !args.At.IsZero() && !p.At.Equal(args.At) {
			return factoryapi.Detached{Again: true}, nil
		}
		at := a.now()
		p.Off = &at
		if err := a.store.h.StorageSet(ctx, key, p); err != nil {
			return out, fmt.Errorf("detach card #%d: %w", p.Number, err)
		}
		kept[key] = p
		a.pinsChanged(kept, p)
		return out, nil
	}
	return out, nil
}

func (a *app) pinsChanged(kept map[string]pin, changed ...pin) {
	if len(changed) == 0 {
		return
	}
	a.pins.kept.Store(&kept)
	for _, p := range changed {
		a.touch(p.Workspace, p.Card, "")
		if p.Kind == placeCard {
			a.touch(p.Workspace, p.Ref, "")
		}
		a.refs.mark(p.Workspace)
	}
}

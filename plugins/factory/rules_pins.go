package main

import (
	"fmt"
	"time"

	"clubmate/plugins/internal/factoryapi"
)

const (
	maxWikiPins = factoryapi.MaxWikiCards
	maxPins     = 20
)

const (
	pinFree pinReason = iota
	pinThere
	pinDetached
	pinMadeFrom
	pinItself
	pinPageFull
	pinTaskFull
	pinCardFull
	pinOwnFull
)

type pinReason int

type refusal struct {
	why  pinReason
	card int
}

type refusalWords struct {
	reply, row, form string
}

func pinLimit(kind string) int {
	if kind == placeWiki {
		return maxWikiPins
	}
	return maxPins
}

func pinCount(kept map[string]pin, ws string, place factoryapi.PinPlace) int {
	n := 0
	for _, p := range kept {
		if p.Off == nil && p.at(ws, place) {
			n++
		}
	}
	return n
}

func pinned(kept map[string]pin, ws string, place factoryapi.PinPlace, c, on Card) bool {
	p, ok := kept[newPin(ws, "", place, c, on, time.Time{}).key()]
	return ok && p.Off == nil
}

func pinRefusal(kept map[string]pin, ws string, place factoryapi.PinPlace, c, on Card) refusal {
	if pinned(kept, ws, place, c, on) {
		return refusal{why: pinThere}
	}
	full := pinCount(kept, ws, place) >= pinLimit(place.Kind)
	switch place.Kind {
	case placeWiki:
		if full {
			return refusal{why: pinPageFull}
		}
	case placeTask:
		switch {
		case c.Backlog != 0 && fmt.Sprint(c.Backlog) == place.Ref:
			return refusal{why: pinMadeFrom}
		case full:
			return refusal{why: pinTaskFull}
		}
	case placeCard:
		switch {
		case place.Ref == c.ID:
			return refusal{why: pinItself}
		case pinCount(kept, ws, factoryapi.PinPlace{Kind: placeCard, Ref: c.ID}) >= maxPins:
			return refusal{why: pinOwnFull, card: c.Number}
		case full:
			return refusal{why: pinCardFull, card: on.Number}
		}
	}
	return refusal{}
}

func (r refusal) words() refusalWords {
	var text string
	switch r.why {
	case pinThere:
		text = "already attached"
	case pinDetached:
		text = "the user detached it"
	case pinMadeFrom:
		text = "made from this task"
	case pinItself:
		text = "a card is not attached to itself"
	case pinPageFull:
		return refusalWords{reply: fullOf(maxWikiPins), row: fullOf(maxWikiPins), form: "Page full. Detach a card first."}
	case pinTaskFull:
		return refusalWords{reply: fullOf(maxPins), row: fullOf(maxPins), form: "Task full. Detach a card first."}
	case pinCardFull, pinOwnFull:
		text = fmt.Sprintf("Card #%d has %s. Detach one first.", r.card, fullOf(maxPins))
		return refusalWords{reply: text, row: fullOf(maxPins), form: text}
	}
	return refusalWords{reply: text, row: capital(text), form: capital(text)}
}

func fullOf(limit int) string {
	return fmt.Sprintf("%d of %d cards", limit, limit)
}

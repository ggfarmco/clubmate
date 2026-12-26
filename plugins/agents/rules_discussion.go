package main

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"clubmate/plugins/internal/agentsapi"
)

const (
	cardTalkPolicy = "[Clubmate discussion] This session only discusses Factory card %s with the user: read, ask, propose. Clubmate refuses file edits, git_land, agents_new, agents_prompt, agents_open_items, agents_result and factory_thread_post, so don't try to change files another way and commit nothing. " + talkReadsPolicy + " Write what you agreed with factory_discuss_result, in the user's language, since the user reads it first; you can write it again. Only the user decides the card, with a button in this chat."
	cardTalkNote   = "[Clubmate] Clubmate refused this call, not the user: this session only discusses Factory card %s. Go on with the talk without the change and say what you would change. This message is no permission to start the work."
	cardTalkHelp   = "This chat is about card %s. The agent changes no files."
	cardTalkOver   = "Discussion ended"
	cardTalkResult = "factory_discuss_result"
)

var (
	cardTalkBlocked = []string{discussTools + "agents_prompt", discussTools + "agents_open_items", discussTools + "agents_result", discussTools + "factory_thread_post"}

	errCardTalkOrigin  = errors.New("invalid_params: only the factory plugin may start or change a discussion of a card")
	errCardTalkArgs    = errors.New("invalid_params: discuss has a task or a card with its id and request, and a session with card has no discuss")
	errCardTalkHandoff = errors.New("a discussion of a card can't be handed off")
	errTalkEmpty       = errors.New("invalid_params: write what to do before you send the card back")
)

func (d discussInfo) blocked() []string {
	if d.Card == nil {
		return discussBlocked
	}
	return slices.Concat(discussBlocked, cardTalkBlocked)
}

func (d discussInfo) allows(name string) bool {
	switch {
	case slices.Contains(discussReads, name):
		return true
	case d.Card == nil:
		return slices.Contains(discussAllowed, name)
	case name == cardTalkResult:
		return true
	}
	return slices.Contains(discussAllowed, name) && !slices.Contains(cardTalkBlocked, discussTools+name)
}

func (d discussInfo) policy() string {
	if d.Card == nil {
		return fmt.Sprintf(discussPolicy, d.Task)
	}
	return fmt.Sprintf(cardTalkPolicy, cardName(d.Card.Card))
}

func (d discussInfo) note() string {
	if d.Card == nil {
		return fmt.Sprintf(discussNote, d.Task)
	}
	return fmt.Sprintf(cardTalkNote, cardName(d.Card.Card))
}

func (d discussInfo) help() string {
	if d.Card == nil {
		return fmt.Sprintf(discussHelp, d.Task)
	}
	return fmt.Sprintf(cardTalkHelp, cardName(d.Card.Card))
}

func (d discussInfo) refusal() error {
	if d.Card == nil {
		return fmt.Errorf("this session only discusses task #%d: the user starts the work first", d.Task)
	}
	return fmt.Errorf("this session only discusses card %s with the user", cardName(d.Card.Card))
}

func (d discussInfo) ended() *discussInfo {
	if d.Card == nil {
		d.Lifted, d.Ways = true, nil
		return &d
	}
	card := *d.Card
	card.Ways, card.Over = nil, cmp.Or(card.Over, cardTalkOver)
	d.Card = &card
	return &d
}

func cardName(c agentsapi.Card) string {
	return cmp.Or(c.Ref(), c.Title)
}

func (r record) cardTalk() *agentsapi.CardDiscussion {
	if r.Discuss == nil {
		return r.talk
	}
	return r.Discuss.Card
}

func (r record) aboutCard() *agentsapi.Card {
	if talk := r.cardTalk(); talk != nil {
		return &talk.Card
	}
	return r.Card
}

func (r record) talking() bool {
	card := r.cardTalk()
	return r.discusses() && (card == nil || card.Over == "")
}

func checkCardTalk(args newArgs, fromFactory bool) error {
	card := args.Discuss.Card
	switch {
	case !fromFactory:
		return errCardTalkOrigin
	case args.Discuss.Task != 0 || args.Card != nil || card.Card.ID == "" || card.Request == "":
		return errCardTalkArgs
	}
	return nil
}

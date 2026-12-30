package main

import (
	"cmp"
	"context"
	"errors"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	mayHandoffQuick = 3 * time.Second
	mayHandoffHand  = 15 * time.Second
	mayHandoffFull  = time.Minute
	mayHandoffEnv   = "CLUBMATE_AGENTS_HANDOFF_ASK"
	factoryPause    = 300 * time.Millisecond

	cardHandoffNote = "Clubmate handed this session off by itself (%s). Notes the earlier session wrote for you:\n%s"
	cardGoOn        = "You work the same step of the same card in the same worktree. Go on from the place where the earlier session stopped, do not start the step again, and end it with factory_step_done. When you wait for a child session or for an answer in the thread, end your turn; do not post the same text twice. When the notes hold a question for the user, ask it yourself with your question tool."
	cardGoesOn      = "[Clubmate handoff] The handoff did not happen: this session keeps the step. Go on from the place where you stopped and end the step with factory_step_done."
)

var errFactorySilent = errors.New("Clubmate could not ask the Factory if this card's session may be handed off: try again")

func askFactoryFor[T any](ctx context.Context, h *pluginsdk.Host, id, workspace string, args any, limit time.Duration) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		var reply T
		err := h.RunCommand(ctx, id, workspace, args, &reply)
		if err == nil {
			return reply, nil
		}
		select {
		case <-ctx.Done():
			var none T
			return none, err
		case <-time.After(factoryPause):
		}
	}
}

// mayHandoff asks as args say; it fills in the card and the session.
func mayHandoff(ctx context.Context, h *pluginsdk.Host, rec record, args factoryapi.MayHandoffArgs, limit time.Duration) (factoryapi.MayHandoffReply, error) {
	if rec.Card == nil {
		return factoryapi.MayHandoffReply{OK: true}, nil
	}
	args.Card, args.Session = rec.Card.ID, rec.ID
	return askFactoryFor[factoryapi.MayHandoffReply](ctx, h, cmdid.FactoryMayHandoff, rec.Workspace, args, limit)
}

// allowed asks the Factory about a card's session and gives the prompt of the step. After a yes the card keeps this handoff in
// mind, so its own change of the model does not start a second session. unmark ends that when the handoff does not happen.
func (h *handover) allowed(ctx context.Context, rec record, to heirAgent, request string) (string, error) {
	may, err := mayHandoff(ctx, h.app.host, rec, factoryapi.MayHandoffArgs{
		Prompt: true, Request: request, Runtime: cmp.Or(to.ID, agentsapi.LegacyAgent), Model: to.Model, Effort: to.Effort,
	}, mayHandoffHand)
	switch {
	case err != nil:
		logError("ask if a card's session may be handed off", err)
		h.unmark(ctx, rec, request)
		return "", errFactorySilent
	case !may.OK:
		return "", errors.New(may.Text)
	}
	return may.Prompt, nil
}

// unmark tells the Factory that the handoff did not happen. It does nothing once the session has the intent or its heir.
func (h *handover) unmark(ctx context.Context, rec record, request string) {
	if now := h.old.snapshot(); now.HandoffRequest == request && (now.Handing != "" || now.HandoffTo != "") {
		return
	}
	_, err := mayHandoff(context.WithoutCancel(ctx), h.app.host, rec, factoryapi.MayHandoffArgs{Request: request, Done: true}, mayHandoffQuick)
	logError("tell the Factory that a handoff did not happen", err)
}

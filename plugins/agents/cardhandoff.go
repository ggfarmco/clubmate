package main

import (
	"context"
	"errors"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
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

func mayHandoff(ctx context.Context, h *pluginsdk.Host, rec record, prompt bool, limit time.Duration) (factoryapi.MayHandoffReply, error) {
	if rec.Card == nil {
		return factoryapi.MayHandoffReply{OK: true}, nil
	}
	args := factoryapi.MayHandoffArgs{Card: rec.Card.ID, Session: rec.ID, Prompt: prompt}
	return askFactoryFor[factoryapi.MayHandoffReply](ctx, h, cmdid.FactoryMayHandoff, rec.Workspace, args, limit)
}

package cardcall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/factoryapi"
)

const actionDetach = "detach"

var (
	errUserOnly = errors.New("only the user opens or detaches a card here")
	errOldPhone = errors.New("this version of the app cannot open a card here: open it in the Factory tab")
)

func MayOpen(ctx context.Context, ev pluginsdk.UIEvent) error {
	switch {
	case !pressed(ctx, ev):
		return errUserOnly
	case !ev.IsOwnerHere():
		return errOldPhone
	}
	return nil
}

// pressed reports whether a person pressed this. The rights of the person are checked by the command of Factory.
func pressed(ctx context.Context, ev pluginsdk.UIEvent) bool {
	return pluginsdk.IsPerson(ctx) || ev.IsOwner()
}

func Open(ctx context.Context, h Host, ev pluginsdk.UIEvent, card string) error {
	if err := MayOpen(ctx, ev); err != nil {
		return err
	}
	return Reveal(ctx, h, ev.WorkspaceID, card)
}

// Place is the reply that opens the card on the client that pressed.
func Place(card string) any {
	return map[string]any{"open": map[string]string{"section": factoryapi.PluginID, "page": factoryapi.CardPage(card)}}
}

func Reveal(ctx context.Context, h Host, workspaceID, card string) error {
	return h.RunCommand(ctx, cmdid.FactoryReveal, workspaceID, map[string]string{"card": card}, nil)
}

func Row(c factoryapi.CardRef) sdui.Item {
	it := sdui.Item{ID: c.ID, Label: c.Label(), Detail: c.Detail(), Caption: c.Note, Icon: c.Icon, Disabled: !c.Opens, Activity: c.Activity()}
	if !c.Own {
		it.Menu = []sdui.MenuEntry{{Action: actionDetach, Label: "Detach"}}
	}
	return it
}

func Press(ctx context.Context, h Host, ev pluginsdk.UIEvent, kind, ref string) error {
	var card string
	if err := json.Unmarshal(ev.Value, &card); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	if ev.Action != actionDetach {
		return Open(ctx, h, ev, card)
	}
	if !pressed(ctx, ev) {
		return errUserOnly
	}
	return h.RunCommand(ctx, cmdid.FactoryDetach, ev.WorkspaceID, factoryapi.Detach{Card: card, PinPlace: factoryapi.PinPlace{Kind: kind, Ref: ref}}, nil)
}

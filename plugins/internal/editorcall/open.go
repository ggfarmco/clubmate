package editorcall

import (
	"context"
	"errors"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
)

const SettingsPage = "editors"

type Runner interface {
	RunCommandFor(ctx context.Context, caller, id, workspaceID string, args, out any) error
}

func Open(ctx context.Context, run Runner, ev pluginsdk.UIEvent, args editorapi.OpenArgs) (any, error) {
	args.From = From(ev)
	var reply struct {
		Note string `json:"note"`
	}
	err := run.RunCommandFor(ctx, ev.Caller, cmdid.EditorOpen, ev.WorkspaceID, args, &reply)
	return Answer(args.From, reply.Note, err)
}

func Answer(from, note string, err error) (any, error) {
	switch {
	case err != nil && from == editorapi.FromMac && editorapi.IsGone(err.Error()):
		return map[string]any{"open": map[string]string{"settings": SettingsPage}}, nil
	case err != nil:
		return nil, Plain(err)
	case note == "":
		return nil, nil
	}
	return map[string]string{"note": note}, nil
}

func Plain(err error) error {
	if refused, ok := pluginsdk.PluginErrorOf(err); ok {
		return errors.New(refused.Message)
	}
	return err
}

func From(call interface {
	IsOwner(plugins ...string) bool
	IsOwnerHere(plugins ...string) bool
}) string {
	switch {
	case call.IsOwnerHere():
		return editorapi.FromMac
	case call.IsOwner():
		return editorapi.FromPhone
	}
	return ""
}

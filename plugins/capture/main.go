package main

import (
	"context"
	"encoding/json"
	"fmt"

	"clubmate/pkg/pluginsdk"
)

func main() {
	pluginsdk.Main(pluginsdk.Plugin{Command: command})
}

func command(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	switch cmd.ID {
	case "capture.propose":
		var args proposeArgs
		if err := decode(cmd, &args); err != nil {
			return nil, err
		}
		return proposeReply{Kind: propose(args.Text, args.Kinds)}, nil
	case "capture.look":
		var args lookArgs
		if err := decode(cmd, &args); err != nil {
			return nil, err
		}
		return look(ctx, h, cmd.WorkspaceID, cmd.By.Device, args)
	}
	return nil, fmt.Errorf("unknown command %q", cmd.ID)
}

func decode(cmd pluginsdk.CommandRun, args any) error {
	if len(cmd.Args) == 0 || string(cmd.Args) == "null" {
		return nil
	}
	if err := json.Unmarshal(cmd.Args, args); err != nil {
		return fmt.Errorf("invalid_params: %w", err)
	}
	return nil
}

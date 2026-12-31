package plugin

import (
	"context"

	"clubmate/internal/rpc"
)

// Editors reads the switch of the Neovim plugin that is gone: who had it off and chose no editor gets no Neovim by default.
func (c *Control) Editors(ctx context.Context) (rpc.EditorState, error) {
	on := true
	if _, err := c.get(ctx, prefsNamespace, enabledPrefix+oldNeovim, &on); err != nil {
		return rpc.EditorState{}, err
	}
	return rpc.EditorState{
		Commands:     []rpc.EditorCommand{{ID: "settings", Title: "Open Settings › Code and terminal", Detail: "Settings"}},
		NeovimWasOff: !on,
	}, nil
}

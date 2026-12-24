package plugin

import (
	"context"

	"clubmate/internal/rpc"
)

const (
	nvimImportKey     = "nvimImport"
	nvimImportOldKey  = "importOffered"
	nvimImportUnasked = "unasked"
	nvimImportDone    = "imported"
	nvimImportNotNow  = "declined"

	reviewDiffview = "diffview"
	reviewHidden   = "hidden"

	captionNvim = "The editor that comes with Clubmate."
	captionNone = "The editor that comes with Clubmate. Its open reviews are kept."
)

func (c *Control) Editors(ctx context.Context) (rpc.EditorState, error) {
	nvim := c.Enabled(nvimPlugin)
	imported, err := c.nvimImport(ctx)
	if err != nil {
		return rpc.EditorState{}, err
	}
	st := rpc.EditorState{
		Enabled: []string{}, Review: reviewHidden, NvimImport: imported,
		ImportRow: nvim && imported != nvimImportDone, Caption: captionNone, Commands: editorCommands(nvim),
	}
	if nvim {
		st.Enabled, st.Review, st.Caption = []string{nvimPlugin}, reviewDiffview, captionNvim
	}
	return st, nil
}

func editorCommands(nvim bool) []rpc.EditorCommand {
	toggle := rpc.EditorCommand{ID: "nvim-on", Title: "Turn on Neovim", Detail: "Editors"}
	if nvim {
		toggle = rpc.EditorCommand{ID: "nvim-off", Title: "Turn off Neovim", Detail: "Editors"}
	}
	return []rpc.EditorCommand{toggle, {ID: "settings", Title: "Open Settings › Code and terminal", Detail: "Settings"}}
}

func (c *Control) nvimImport(ctx context.Context) (string, error) {
	var state string
	found, err := c.get(ctx, nvimPlugin, nvimImportKey, &state)
	if err != nil || found {
		return state, err
	}
	var offered bool
	if _, err := c.get(ctx, nvimPlugin, nvimImportOldKey, &offered); err != nil {
		return "", err
	}
	if offered {
		return nvimImportNotNow, nil
	}
	return nvimImportUnasked, nil
}

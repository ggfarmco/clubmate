package launch

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/contract"
)

const (
	oldSettingsKey    = "old-neovim-settings-told"
	oldSettingsTitle  = "Your previous Neovim settings are kept"
	oldSettingsText   = "They are in %s. Clubmate left those files unchanged."
	oldSettingsFolder = "clubmate"
	oldSettingsDepth  = 6
)

// TellOldSettings says once where the settings of the Neovim that came with Clubmate are. Nothing reads them any more.
func (s *Service) TellOldSettings(ctx context.Context) error {
	var told bool
	if _, err := s.ports.Store.StorageGet(ctx, oldSettingsKey, &told); err != nil || told {
		return err
	}
	folder := oldSettings()
	if folder == "" {
		return nil
	}
	all, err := s.ports.Workspaces.All(ctx)
	if err != nil || len(all) == 0 {
		return err
	}
	at := max(slices.IndexFunc(all, func(p contract.Workspace) bool { return p.Home }), 0)
	note := contract.Notification{WorkspaceID: all[at].ID, Title: oldSettingsTitle, Message: strings.Replace(oldSettingsText, "%s", folder, 1)}
	if err := s.ports.Notify(ctx, note); err != nil {
		return err
	}
	return s.ports.Store.StorageSet(ctx, oldSettingsKey, true)
}

func oldSettings() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(home, ".config")
	}
	folder := filepath.Join(config, oldSettingsFolder)
	if !hasLua(folder) {
		return ""
	}
	if rest, ok := strings.CutPrefix(folder, home+string(filepath.Separator)); ok {
		return homeMark + rest
	}
	return folder
}

// hasLua uses Glob, which follows the links of a folder that is kept with other dotfiles.
func hasLua(folder string) bool {
	for range oldSettingsDepth {
		if found, err := filepath.Glob(filepath.Join(folder, "*.lua")); err == nil && len(found) > 0 {
			return true
		}
		folder = filepath.Join(folder, "*")
	}
	return false
}

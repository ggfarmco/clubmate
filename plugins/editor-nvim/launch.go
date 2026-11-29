package main

import (
	"os"
	"path/filepath"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/tuihost"
)

const (
	exitUnblock     = `autocmd VimLeave * lua if #vim.api.nvim_list_uis() == 0 then vim.api.nvim_input("<CR>") end`
	bundledNvimPath = "nvim/bin/nvim"
)

var scrubEnv = []string{"VIM", "VIMRUNTIME"}

func nvimLaunch() (tuihost.Launch, error) {
	l, err := tuihost.BaseLaunch(bundledNvimPath, "nvim")
	if err != nil {
		return tuihost.Launch{}, err
	}
	l.Env = append([]string{"NVIM_APPNAME=" + appName()}, l.Env...)
	l.Args = []string{"--cmd", exitUnblock}
	l.Unset = slices.Clone(scrubEnv)
	if file := themeFile(); file != "" {
		if _, err := os.Stat(file); err == nil {
			l.Env = append(l.Env, themeFileEnv+"="+file)
		}
	}
	if l.Path == tuihost.Bundled(bundledNvimPath) {
		if distro := distroInit(); distro != "" {
			l.Args = append([]string{"-u", distro}, l.Args...)
		}
	}
	return l, nil
}

func appName() string {
	if pluginsdk.Flavor() == "release" {
		return "clubmate"
	}
	return "clubmate-dev"
}

func distroInit() string {
	dir := pluginsdk.ResourcesDir()
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, "nvim-distro", "init.lua")
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

func distroInUse() bool {
	return tuihost.Bundled(bundledNvimPath) != "" && distroInit() != ""
}

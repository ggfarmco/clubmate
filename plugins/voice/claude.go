package main

import (
	"context"
	"sync/atomic"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
	"clubmate/plugins/internal/coalesce"
)

const (
	claudeStateLimit = 10 * time.Second
	voiceInputHint   = "Hold ⌥Space or click the mic in the status bar to talk."
	cleanSignInNote  = "Until you sign in to Claude, dictation goes in word for word, with no cleanup."
	cleanOtherNote   = "Until Claude can run, dictation goes in word for word, with no cleanup."
)

type claudeState struct {
	finder  claudecli.Finder
	blocked atomic.Value
	reads   coalesce.Keyed
}

func (c *claudeState) note() string {
	blocked, _ := c.blocked.Load().(string)
	switch blocked {
	case agentsapi.ClaudeSignIn:
		return cleanSignInNote
	case agentsapi.ClaudeOther:
		if _, err := c.finder.Find(); err != nil {
			return cleanOtherNote
		}
	}
	return ""
}

func (v *voice) claudeMoved() {
	v.claude.reads.Go("", func() {
		ctx, cancel := context.WithTimeout(v.ctx, claudeStateLimit)
		defer cancel()
		var setup struct {
			Claude agentsapi.SetupClaude `json:"claude"`
		}
		if err := v.h.RunCommand(ctx, cmdid.AgentsSetup, "", nil, &setup); err != nil {
			logError("read the state of Claude", err)
			return
		}
		before := v.claude.note()
		v.claude.finder.SetOwn(setup.Claude.CLI)
		v.claude.blocked.Store(setup.Claude.Blocked)
		if v.claude.note() == before {
			return
		}
		v.settingsMu.Lock()
		defer v.settingsMu.Unlock()
		s, key, err := v.loadSettings(ctx)
		if err == nil {
			err = v.renderSettings(ctx, s, key)
		}
		logError("render settings", err)
	})
}

package main

import (
	"slices"

	"clubmate/plugins/internal/automation"
)

const (
	placeDevices    = "devices"
	placeHooks      = "hooks"
	placeSession    = "session"
	placeBackground = "background"

	creatorDevices = automation.PluginCreatorPrefix + "remote"
	creatorHooks   = automation.PluginCreatorPrefix + "hooks"
)

type placedTrigger struct {
	*Trigger
	Place   string `json:"place"`
	Session string `json:"session,omitempty"`
}

func placeOf(t *Trigger, exists func(session string) bool) (place, session string) {
	switch t.CreatedBy {
	case creatorDevices:
		return placeDevices, ""
	case creatorHooks:
		return placeHooks, ""
	}
	for _, r := range slices.Backward(t.History) {
		if session := automation.RunSession(t.Command, r); session != "" && exists(session) {
			return placeSession, session
		}
	}
	return placeBackground, ""
}

func runSession(t *Trigger, r Run) string {
	session := automation.RunSession(t.Command, r)
	if session == "" && r.Chain != nil {
		return r.Chain.Session
	}
	return session
}

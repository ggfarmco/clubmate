package main

import (
	"regexp"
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

var startedSession = regexp.MustCompile(`"session":\s*"([^"]+)"`)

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
		if session := ownSession(t, r); session != "" && exists(session) {
			return placeSession, session
		}
	}
	return placeBackground, ""
}

func ownSession(t *Trigger, r Run) string {
	if m := startedSession.FindStringSubmatch(r.Result); r.Target == "" && t.Command == agentNewCommand && m != nil {
		return m[1]
	}
	return r.Target
}

func runSession(t *Trigger, r Run) string {
	session := ownSession(t, r)
	if session == "" && r.Chain != nil {
		return r.Chain.Session
	}
	return session
}

package main

import (
	"cmp"
	"errors"

	"clubmate/plugins/internal/agentsapi"
)

const runtimesUnknown = "the Agents plugin did not say which agents this Mac has: try again"

var errRuntimesUnknown = errors.New(runtimesUnknown)

// ownRuntime is the runtime of work that names none: the agent of jobs, or the first one that may do the action.
func ownRuntime(infos []RuntimeInfo, action string) string {
	var first, able string
	for _, r := range infos {
		allowed := r.Refused[action].Code == ""
		switch {
		case r.First && allowed:
			return r.Name
		case r.First:
			first = r.Name
		case r.Usable && allowed:
			able = cmp.Or(able, r.Name)
		}
	}
	if able == "" && first == "" && len(infos) > 0 {
		return infos[0].Name
	}
	return cmp.Or(able, first)
}

// runtimeAddress is the author of work that a runtime does with its own default model.
func runtimeAddress(runtime string) Address {
	return Address(addrModel + ":" + runtime + "/default")
}

// quietNeed is the action that a quiet session of a card needs: the agent asks before each change.
const quietNeed = agentsapi.ActionDiscuss

func refusedQuiet(infos []RuntimeInfo, runtime string) string {
	if runtimeInfo(infos, runtime).Refused[quietNeed].Code == "" {
		return ""
	}
	return titleCase(runtime) + " has no mode in which it asks before each change"
}

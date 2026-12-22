package pluginsdk

import "slices"

const (
	ViaCore   = "core"
	ViaRemote = "remote"
)

func (c CommandRun) ByUser(vias ...string) bool {
	return byUser(c.Agent, c.Caller, c.Via, vias)
}

func (e UIEvent) ByUser(vias ...string) bool {
	return byUser(e.Agent, e.Caller, e.Via, vias)
}

func byUser(agent bool, caller, via string, vias []string) bool {
	return !agent && caller == "" && (via == "" || via == ViaCore || slices.Contains(vias, via))
}

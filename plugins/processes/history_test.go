package main

import (
	"time"

	"clubmate/pkg/pluginsdk"
)

func (h *history) record(sessions []group, nodes, core []pluginsdk.ProcessNode, workspaces []string, now time.Time) {
	h.recordSteps(1, sessions, nodes, core, workspaces, now)
}

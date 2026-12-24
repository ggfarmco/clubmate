package main

import "clubmate/pkg/pluginsdk"

func agentCall(cmd pluginsdk.CommandRun) bool {
	return cmd.Agent || cmd.Caller != ""
}

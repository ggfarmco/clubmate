package automation

import "clubmate/plugins/internal/cmdid"

var Renamed = map[string]string{
	"graphs.new":      cmdid.AgentsGraphNew,
	"graphs.list":     cmdid.AgentsGraphList,
	"graphs.run":      cmdid.AgentsGraphRun,
	"graphs.show":     cmdid.AgentsGraphShow,
	"graphs.stop":     cmdid.AgentsGraphStop,
	"graphs.approve":  cmdid.AgentsGraphApprove,
	"graphs.continue": cmdid.AgentsGraphContinue,
	"graphs.trust":    cmdid.AgentsGraphTrust,
	"graphs.trusted":  cmdid.AgentsGraphTrusted,
	"graphs.reveal":   cmdid.AgentsGraphReveal,
	"graphs.delete":   cmdid.AgentsGraphDelete,
}

func RenameCommand(id string) (string, bool) {
	to, ok := Renamed[id]
	return to, ok
}

package testutil

import "clubmate/pkg/contract"

// Owner is the owner at this computer, for a command or an event that a test builds by hand.
var Owner = contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp, Local: true}

// askedByPlugin gives a call of a test the name of its own work, as the SDK does, when the test names nobody.
func askedByPlugin(method string, params any) any {
	fields, ok := params.(map[string]any)
	if !ok || method != "command.run" && method != "command.broadcast" && method != "ui.act" && method != contract.MethodClientOpen {
		return params
	}
	if fields["by"] != nil || fields["own"] != nil {
		return params
	}
	out := map[string]any{"own": "a test"}
	for k, v := range fields {
		out[k] = v
	}
	return out
}

package agentpick

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"

	"clubmate/plugins/internal/agentsapi"
)

var errNoCatalog = errors.New("the Agents plugin did not say which agent starts: try again")

// OldRecord names the agent of a job or trigger that was saved before each record named its own.
// A record with an owner stays: it starts the agent of its owner.
func OldRecord(command, owner string, args json.RawMessage) json.RawMessage {
	if command != agentsNew || owner != "" {
		return args
	}
	return withAgent(args, agentsapi.LegacyAgent)
}

// NewRecord writes the agent that the user or the catalog picked into a job or trigger, so a later change of the default does not move it.
func NewRecord(command, owner string, args json.RawMessage, load func() (Catalog, error)) (json.RawMessage, error) {
	if command != agentsNew {
		return args, nil
	}
	cat, err := load()
	named := FromArgs(args).Agent
	if why := cat.Refusal(named, ""); why != "" {
		return nil, fmt.Errorf("invalid_params: %s", why)
	}
	first := cat.Agent("").Agent
	if named == "" && first == "" && owner == "" {
		return nil, cmp.Or(err, errNoCatalog)
	}
	return withAgent(args, first), nil
}

func withAgent(args json.RawMessage, agent string) json.RawMessage {
	fields := map[string]json.RawMessage{}
	if agent == "" || json.Unmarshal(args, &fields) != nil || fields == nil || FromArgs(args).Agent != "" {
		return args
	}
	fields[fieldAgent], _ = json.Marshal(agent)
	raw, err := json.Marshal(fields)
	if err != nil {
		return args
	}
	return raw
}

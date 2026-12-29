package tunnel

import (
	"time"

	"clubmate/pkg/contract"
)

const (
	InvitationVersion  = 3
	InvitationLifetime = 5 * time.Minute
	WitnessPath        = "/v3/witness"
	ProbePath          = "/v3/probe"

	// A device of another person asks for access here. None of these paths works through the relay.
	InviteLookPath    = "/v3/invite/look"
	InviteJoinPath    = "/v3/invite/join"
	RequestStatusPath = "/v3/invite/status"
)

// ProbeResult names the last step that the probe reached and why it stopped there.
// Plugins is there only when the core answered: the enabled plugins that do not run.
type ProbeResult struct {
	Path    string                 `json:"path"`
	Step    string                 `json:"step"`
	Reason  string                 `json:"reason"`
	Plugins []contract.PluginState `json:"plugins,omitzero"`
}

package contract

import (
	"encoding/json"
	"errors"
)

var ErrWorkspaceDeleting = errors.New("the workspace is being removed")

const (
	CodeNotFound          = -32004
	CodeNotTracked        = -32010
	CodePluginUnavailable = -32012
	CodePluginError       = -32013
)

const (
	ReasonStale    = "stale"
	ReasonAnswered = "answered"
	ReasonUnknown  = "unknown"
	ReasonNotOpen  = "not_open"
	ReasonGone     = "gone"
	ReasonNeeds    = "needs"
	ReasonTeamKey  = "needs_team_key"
	ReasonRepeat   = "repeat"
	ReasonStopped  = "stopped"
	ReasonUpdated  = "updated"
)

type PluginErrorData struct {
	Plugin  string          `json:"plugin"`
	Method  string          `json:"method"`
	Message string          `json:"message"`
	Reason  string          `json:"reason,omitempty"`
	Current json.RawMessage `json:"current,omitempty"`
}

type ErrorReason struct {
	Reason  string          `json:"reason"`
	Current json.RawMessage `json:"current,omitempty"`
}

func ReasonIn(data *json.RawMessage) string {
	return RefusalIn(data).Reason
}

func RefusalIn(data *json.RawMessage) ErrorReason {
	var r ErrorReason
	if data == nil || json.Unmarshal(*data, &r) != nil {
		return ErrorReason{}
	}
	return r
}

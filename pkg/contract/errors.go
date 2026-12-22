package contract

import (
	"encoding/json"
	"errors"
)

var ErrWorkspaceDeleting = errors.New("the workspace is being removed")

const (
	CodeNotFound          = -32004
	CodePluginUnavailable = -32012
	CodePluginError       = -32013
)

const (
	ReasonStale    = "stale"
	ReasonAnswered = "answered"
	ReasonUnknown  = "unknown"
	ReasonNotOpen  = "not_open"
)

type PluginErrorData struct {
	Plugin  string `json:"plugin"`
	Method  string `json:"method"`
	Message string `json:"message"`
	Reason  string `json:"reason,omitempty"`
}

type ErrorReason struct {
	Reason string `json:"reason"`
}

func ReasonIn(data *json.RawMessage) string {
	if data == nil {
		return ""
	}
	var r ErrorReason
	if json.Unmarshal(*data, &r) != nil {
		return ""
	}
	return r.Reason
}

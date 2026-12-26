package pluginsdk

import (
	"encoding/json"
	"errors"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
)

type PluginError = contract.PluginErrorData

type reasonError struct {
	reason  string
	current json.RawMessage
	err     error
}

func (e *reasonError) Error() string { return e.err.Error() }

func (e *reasonError) Unwrap() error { return e.err }

func WithReason(reason string, err error) error {
	return &reasonError{reason: reason, err: err}
}

func Stale(err error, current any) error {
	raw, badValue := json.Marshal(current)
	if badValue != nil {
		return WithReason(contract.ReasonStale, errors.Join(err, badValue))
	}
	return &reasonError{reason: contract.ReasonStale, current: raw, err: err}
}

func ReasonOf(err error) string {
	if reasoned, ok := errors.AsType[*reasonError](err); ok {
		return reasoned.reason
	}
	return ""
}

func PluginErrorOf(err error) (PluginError, bool) {
	rpcErr, ok := errors.AsType[*jsonrpc2.Error](err)
	if !ok || rpcErr.Code != contract.CodePluginError || rpcErr.Data == nil {
		return PluginError{}, false
	}
	var pe PluginError
	if json.Unmarshal(*rpcErr.Data, &pe) != nil || pe.Plugin == "" {
		return PluginError{}, false
	}
	return pe, true
}

func Down(err error) bool {
	rpcErr, ok := errors.AsType[*jsonrpc2.Error](err)
	if !ok {
		return false
	}
	reason := contract.ReasonIn(rpcErr.Data)
	return rpcErr.Code == contract.CodePluginUnavailable && reason != contract.ReasonUnknown || rpcErr.Code == contract.CodeNotFound && reason != contract.ReasonStale
}

package harness

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ErrAbsent says that the agent is not installed here, so there is nothing to report.
var ErrAbsent = errors.New("the agent is not installed on this computer")

const (
	CodeAuthRequired  = -32000
	CodeQuotaExceeded = -32003
	CodeInternal      = -32603
)

// Error is the refusal of an agent. The journal and the clients keep its text, so the words stay as they are for each protocol.
type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("acp error %d: %s", e.Code, e.Message)
}

type ErrorData struct {
	ErrorKind string `json:"errorKind"`
}

type CodexErrorData struct {
	Message        string          `json:"message"`
	CodexErrorInfo json.RawMessage `json:"codexErrorInfo"`
}

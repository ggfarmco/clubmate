package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"time"

	"clubmate/pkg/cmdid"
)

const (
	slotRanWait  = 5 * time.Second
	slotRanInMax = 64 << 20
)

type slotRanInput struct {
	ToolUseID  string   `json:"tool_use_id"`
	DurationMS *float64 `json:"duration_ms"`
}

func slotRan(ctx context.Context, stdin io.Reader, call func(ctx context.Context, args map[string]any) error) {
	var in slotRanInput
	if json.NewDecoder(io.LimitReader(stdin, slotRanInMax)).Decode(&in) != nil || in.ToolUseID == "" || in.DurationMS == nil || os.Getenv(agentSessionEnv) == "" {
		return
	}
	_ = call(ctx, map[string]any{"call": in.ToolUseID, "ms": int64(*in.DurationMS)})
}

func (a *app) callRan(ctx context.Context, args map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, slotRanWait)
	defer cancel()
	params := commandParams(cmdid.AgentsCallRan, "")
	params["args"] = args
	return a.call(ctx, "command.run", params, nil)
}

package codex

import "clubmate/plugins/agents/harness"

type tokenUsage struct {
	Last struct {
		TotalTokens int `json:"totalTokens"`
	} `json:"last"`
	ModelContextWindow int `json:"modelContextWindow"`
}

// contextUse is how full the context is now: the last request against the window. With no window there is no percentage to show.
func contextUse(u tokenUsage) (harness.UsageUpdate, bool) {
	use := harness.UsageUpdate{Used: u.Last.TotalTokens, Size: u.ModelContextWindow}
	return use, use.Size > 0
}

package agentsapi

// The words of `agents.new` with `settle`: what the caller asks about a start, and what became of it.
const (
	SettleFind  = "find"
	SettleClose = "close"

	StartExists    = "exists"
	StartPreparing = "preparing"
	StartAbsent    = "absent"
	StartClosed    = "closed"
)

package backlogapi

import "time"

const (
	PluginID     = "backlog"
	TopicReady   = "backlog.ready"
	TopicChanged = "backlog.changed"

	WhyReturned = "returned"
	WhyDone     = "done"
	WhyWontDo   = "wont_do"
	WhyDeleted  = "deleted"
)

type SyncArgs struct {
	Epoch  int64     `json:"epoch"`
	Seq    int64     `json:"seq"`
	AsOf   time.Time `json:"asOf"`
	Boards []Board   `json:"boards"`
	Cards  []Card    `json:"cards"`
}

type Board struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	FirstStep string `json:"firstStep"`
}

type Card struct {
	Task     int       `json:"task"`
	Board    string    `json:"board"`
	Title    string    `json:"title"`
	Card     string    `json:"card"`
	Number   int       `json:"number"`
	State    string    `json:"state,omitempty"`
	Branch   string    `json:"branch,omitempty"`
	Working  bool      `json:"working,omitempty"`
	NeedsYou bool      `json:"needsYou,omitempty"`
	Opened   time.Time `json:"opened,omitzero"`
	Ended    string    `json:"ended,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Commit   string    `json:"commit,omitempty"`
}

type SyncReply struct {
	Settled []string `json:"settled,omitempty"`
	Ends    []End    `json:"ends,omitempty"`
}

type End struct {
	Card   string    `json:"card"`
	Why    string    `json:"why"`
	Reason string    `json:"reason,omitempty"`
	At     time.Time `json:"at"`
}

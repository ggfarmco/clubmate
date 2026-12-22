package backlogapi

const (
	WayStart       = "start"
	WayDiscuss     = "discuss"
	WaySend        = "send"
	WayOpenDiscuss = "open-discussion"
	WayEndDiscuss  = "end-discussion"
	WayWorkHere    = "work-here"
	WayKeep        = "keep"
	WayOpenCard    = "open-card"
	WayReturn      = "return"
	WayOpenSession = "open-session"
	WayTakeBack    = "take-back"
	WayRelease     = "release"
	WayDone        = "done"
	WayWontDo      = "wont-do"
	WayDelete      = "delete"

	BoardIcon = "rectangle.split.3x1"
)

type Way struct {
	ID      string       `json:"id"`
	Label   string       `json:"label"`
	Icon    string       `json:"icon,omitempty"`
	Key     string       `json:"key,omitempty"`
	Detail  string       `json:"detail,omitempty"`
	Brief   string       `json:"brief,omitempty"`
	Primary bool         `json:"primary,omitempty"`
	Session string       `json:"session,omitempty"`
	Run     string       `json:"run,omitempty"`
	Card    string       `json:"card,omitempty"`
	Send    *SendChoices `json:"send,omitempty"`
	Confirm *Confirm     `json:"confirm,omitempty"`
}

type Confirm struct {
	Title   string `json:"title"`
	Message string `json:"message,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Button  string `json:"button"`
	Reason  bool   `json:"reason,omitempty"`
	Danger  bool   `json:"danger,omitempty"`
}

type SendChoices struct {
	Boards   []Board `json:"boards"`
	Includes string  `json:"includes"`
	Text     string  `json:"text"`
	Cut      bool    `json:"cut,omitempty"`
}

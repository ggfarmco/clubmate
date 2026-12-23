package agentsapi

const (
	TopicPluginAnswer = "agents.plugin-answer"

	AskWaiting  = "waiting"
	AskAnswered = "answered"
	AskRefused  = "refused"
	AskGone     = "gone"

	AskAllow  = "allow_once"
	AskReject = "reject_once"
)

type PluginAskArgs struct {
	Session string      `json:"session"`
	Request string      `json:"request"`
	Kind    string      `json:"kind"`
	Title   string      `json:"title"`
	Text    string      `json:"text"`
	Caption string      `json:"caption,omitempty"`
	Options []AskOption `json:"options"`
}

type AskOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

type PluginAskReply struct {
	State   string `json:"state"`
	Answer  string `json:"answer,omitempty"`
	Why     string `json:"why,omitempty"`
	Session string `json:"session,omitempty"`
	Agent   string `json:"agent,omitempty"`
}

type PluginAskWithdraw struct {
	Session string `json:"session"`
	Request string `json:"request"`
}

type PluginAnswer struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Agent     string `json:"agent,omitempty"`
	Request   string `json:"request"`
	Option    string `json:"option,omitempty"`
}

package docsapi

const TopicPresented = "docs.presented"

// RouteThreads is the screen with the threads of a document. The agents plugin has it, and the page of a document names it.
const RouteThreads = "agents.doc-threads"

// Version is the reply of docs.version.
type Version struct {
	Path string `json:"path"`
	Sum  string `json:"sum"`
	Text string `json:"text"`
}

type Presented struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Path      string `json:"path"`
	Title     string `json:"title,omitempty"`
}

type GateArgs struct {
	Session string `json:"session"`
	For     string `json:"for,omitempty"`
	Path    string `json:"path"`
	Mode    string `json:"mode"`
	Title   string `json:"title,omitempty"`
}

type OpenReply struct {
	Path      string `json:"path"`
	Note      string `json:"note,omitempty"`
	Delivered *bool  `json:"delivered,omitempty"`
}

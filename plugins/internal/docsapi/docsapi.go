package docsapi

const (
	TopicPresented = "docs.presented"
	TopicChanged   = "docs.changed"
)

// RouteThreads is the screen with the threads of a document. The agents plugin has it, and the page of a document names it.
const RouteThreads = "agents.doc-threads"

// Version is the reply of docs.version.
type Version struct {
	Path string `json:"path"`
	Sum  string `json:"sum"`
	Text string `json:"text"`
}

// RestoreArgs gives docs.restore a new text for a file that still has the sum From.
type RestoreArgs struct {
	Path string `json:"path"`
	From string `json:"from"`
	Text string `json:"text"`
}

// RestoreReply has the sum of the file after the call. Restored is false when the file was no longer From, and nothing was written.
type RestoreReply struct {
	Restored bool   `json:"restored"`
	Sum      string `json:"sum"`
}

// Changed says that an open document has another text.
type Changed struct {
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
	Rev       int    `json:"rev"`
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

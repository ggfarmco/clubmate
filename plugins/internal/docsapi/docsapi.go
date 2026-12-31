package docsapi

const TopicPresented = "docs.presented"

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

package contract

type TerminalInstance struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Root     string `json:"root"`
	Session  string `json:"session"`
	Exited   bool   `json:"exited"`
	LastUsed int64  `json:"lastUsed"`
	ByAgent  bool   `json:"byAgent,omitempty"`
	Process  string `json:"process,omitempty"`
	Caller   string `json:"caller,omitempty"`
	Once     bool   `json:"once,omitempty"`
}

type TerminalClosed struct {
	Workspace string `json:"workspace"`
	Activity  string `json:"activity"`
}

type TerminalInstances struct {
	Workspace string             `json:"workspace"`
	Instances []TerminalInstance `json:"instances"`
}

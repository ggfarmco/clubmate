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
	Editor   bool   `json:"editor,omitempty"`
	Nvim     bool   `json:"nvim,omitempty"`
	WorkRoot string `json:"workRoot,omitempty"`
}

type TerminalBusy struct {
	Busy    bool           `json:"busy"`
	Process string         `json:"process"`
	Close   *TerminalClose `json:"close,omitempty"`
}

type TerminalClose struct {
	Title  string   `json:"title"`
	Text   string   `json:"text"`
	Files  []string `json:"files,omitempty"`
	Button string   `json:"button"`
}

type TerminalClosed struct {
	Workspace string `json:"workspace"`
	Activity  string `json:"activity"`
}

type TerminalInstances struct {
	Workspace string             `json:"workspace"`
	Instances []TerminalInstance `json:"instances"`
}

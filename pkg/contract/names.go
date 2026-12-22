package contract

type Name struct {
	Activity string `json:"activity"`
	Open     string `json:"open,omitempty"`
	Number   int    `json:"number,omitempty"`
	Title    string `json:"title"`
	State    string `json:"state,omitempty"`
	At       int64  `json:"at,omitempty"`
	Ended    bool   `json:"ended,omitempty"`
	Parked   bool   `json:"parked,omitempty"`
	Service  bool   `json:"service,omitempty"`
	Path     string `json:"path,omitempty"`
}

type Names struct {
	Items []Name `json:"items"`
}

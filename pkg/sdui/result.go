package sdui

type Result struct {
	Value any
	Nav   *Nav
}

type Nav struct {
	Push    *NavTarget `json:"push,omitempty"`
	Replace *NavTarget `json:"replace,omitempty"`
	Pop     bool       `json:"pop,omitempty"`
}

type NavTarget struct {
	Route  string `json:"route"`
	Params Params `json:"params,omitempty"`
	Title  string `json:"title,omitempty"`
}

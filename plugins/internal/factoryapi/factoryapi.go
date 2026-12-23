package factoryapi

type SendReviewArgs struct {
	Card     string          `json:"card"`
	Mode     string          `json:"mode"`
	Step     string          `json:"step,omitempty"`
	Comments []ReviewComment `json:"comments"`
}

type ReviewComment struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type Places struct {
	Boards []Place `json:"boards"`
}

type Place struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Before string `json:"before"`
	After  string `json:"after"`
}

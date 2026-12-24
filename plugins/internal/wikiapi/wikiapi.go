package wikiapi

const (
	TopicPage    = "wiki.page"
	TopicChanged = "wiki.changed"
)

type Page struct {
	Workspace string `json:"workspace"`
	Page      string `json:"page"`
	Title     string `json:"title"`
}

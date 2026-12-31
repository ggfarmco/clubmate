package factoryapi

import (
	"net/url"
	"strings"
)

const (
	cardPage     = "card:"
	paramSession = "session"
)

func CardPage(card string) string { return cardPage + card }

func SplitPage(page string) (string, url.Values) {
	base, query, _ := strings.Cut(page, "?")
	values, err := url.ParseQuery(query)
	if err != nil {
		values = url.Values{}
	}
	return base, values
}

func WithSession(page, session string) string {
	base, q := SplitPage(page)
	q.Del(paramSession)
	if session != "" {
		q.Set(paramSession, session)
	}
	if len(q) == 0 {
		return base
	}
	return base + "?" + q.Encode()
}

func CardOf(page string) (card, session string) {
	base, q := SplitPage(page)
	card, ok := strings.CutPrefix(base, cardPage)
	if !ok {
		return "", ""
	}
	return card, q.Get(paramSession)
}

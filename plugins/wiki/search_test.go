package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSearchHtmlText(t *testing.T) {
	docs := []doc{{Page: "demo.html", Title: "Demo", Body: `<html><head><style>.zebra{}</style><script>var giraffe = 1</script></head><body><p class="lion">Hello <b>tiger</b> world</p></body></html>`}}

	assert.Len(t, search(docs, "tiger", 10), 1)
	assert.Empty(t, search(docs, "giraffe", 10))
	assert.Empty(t, search(docs, "zebra", 10))
	assert.Empty(t, search(docs, "lion", 10))
	assert.Equal(t, "Hello tiger world", search(docs, "tiger", 10)[0].Snippet)
}

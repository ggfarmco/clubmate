package main_test

import (
	"strings"
)

var talkManifest = strings.NewReplacer(
	`{"id":"agents.new",`, `{"id":"agents.discussion-set","title":"Set","hidden":true},{"id":"agents.discussion-end","title":"End","hidden":true},{"id":"agents.new",`,
	`"agents.reveal":null,`, `"agents.reveal":null,"agents.discussion-set":null,"agents.discussion-end":{"rules":"Finish rules."},`,
).Replace(agentsManifest)

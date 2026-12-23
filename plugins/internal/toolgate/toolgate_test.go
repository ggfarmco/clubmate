package toolgate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func bash(command string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"command": command, "description": "d"})
	return raw
}

func TestStartsHoldsALineItCannotReadWhenItMentionsTheCommand(t *testing.T) {
	t.Parallel()
	rules := []Rule{
		{Tool: "Bash", How: HowStarts, Text: "make deploy"},
		{Tool: "Bash", How: HowStarts, Text: "echo $HOME"},
		{Tool: "Bash", How: HowStarts, Text: "./deploy.sh prod"},
	}
	via := func(line string) []string {
		var out []string
		for _, h := range Hits(rules, "Bash", bash(line)) {
			out = append(out, h.Text+" "+h.Via)
		}
		return out
	}

	assert.Equal(t, []string{"make deploy " + ViaUnread}, via(`echo "unclosed; make deploy`))
	assert.Equal(t, []string{"make deploy " + ViaUnread}, via(strings.Repeat("echo; ", 50_000)+"make deploy"))
	assert.Equal(t, []string{"echo $HOME " + ViaUnread}, via(`x "; echo $HOME`))
	assert.Empty(t, via(`echo "unclosed; make test`))
	assert.Equal(t, []string{"make deploy "}, via("make deploy 'unclosed"))
	assert.Equal(t, []string{"./deploy.sh prod " + ViaUnread}, via(strings.Repeat("echo; ", 50_000)+"./deploy.sh prod"))
}

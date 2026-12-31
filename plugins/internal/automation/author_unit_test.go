package automation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func TestAuthorIsTheLastPersonWhoChangedTheWork(t *testing.T) {
	was := Work{Command: "agents.new", Args: json.RawMessage(`{"prompt":"a","branch":"b"}`), When: "0 9 * * *"}
	sameArgs := was
	sameArgs.Args = json.RawMessage(`{"branch": "b", "prompt": "a"}`)
	text, command, when := was, was, was
	text.Args, command.Command, when.When = json.RawMessage(`{"prompt":"c"}`), "agents.prompt", "1h"
	owner := pluginsdk.Subject{Person: contract.PersonOwner, Kind: contract.KindApp}
	guest := pluginsdk.Subject{Person: "psn_guest", Kind: contract.KindAgent}

	for _, by := range []pluginsdk.Subject{owner, guest} {
		got, err := Author("psn_author", was, sameArgs, by, "job")
		require.NoError(t, err)
		assert.Equal(t, "psn_author", got, "a pause, a resume and a rename keep the author")
	}
	for _, now := range []Work{text, command, when} {
		got, err := Author("psn_author", was, now, owner, "job")
		require.NoError(t, err)
		assert.Empty(t, got, "the owner took the job")
		_, err = Author("", was, now, guest, "job")
		require.EqualError(t, err, contract.TeamKeyRefusal("Saving a job"))
	}
}

package boardwire_test

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/boardwire"
)

const (
	board  = "fb_0123456789abcdef"
	card   = "fc_0123456789abcdef"
	person = "person:fp_0123456789abcdef"
	sum    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	image  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func post(text string) boardwire.Entry {
	return boardwire.Entry{Board: board, Card: card, Position: 3, ID: "fe_0123456789abcdef", At: time.Unix(1, 0).UTC(), By: person, Kind: "post", Text: text}
}

func TestSealHashesTheBodyItSends(t *testing.T) {
	rec, err := boardwire.Seal(post("a <b> & «c»"))
	require.NoError(t, err)
	assert.Equal(t, "entry/"+card+"/000003", rec.Key)
	assert.Equal(t, card, rec.Card)

	raw, err := json.Marshal(boardwire.PublishArgs{Put: []boardwire.Record{rec}})
	require.NoError(t, err)
	var got boardwire.PublishArgs
	require.NoError(t, json.Unmarshal(raw, &got))
	hash := sha256.Sum256(got.Put[0].Body)
	assert.Equal(t, rec.Hash, hex.EncodeToString(hash[:]))
	assert.NoError(t, got.Put[0].Check())
}

func TestSealNamesTheFilesOfARecord(t *testing.T) {
	rec, err := boardwire.Seal(boardwire.StepDocs{Board: board, Card: card, Step: "designer", Docs: []boardwire.Doc{{
		Title: "Final", Kind: "md", SHA256: sum, Ext: ".md", Place: "a/final.md", Size: 4,
		Images: []boardwire.DocImage{{Place: "a/img/one.png", SHA256: image, Size: 2}},
	}}})
	require.NoError(t, err)
	assert.Equal(t, []string{sum, image}, rec.Blobs)

	_, err = boardwire.Seal(boardwire.StepDocs{Board: board, Card: card, Step: "designer", Docs: []boardwire.Doc{{SHA256: sum, Place: "../final.md"}}})
	assert.ErrorContains(t, err, "place")
}

func TestCheckRefusesAForeignHashAndUserAddresses(t *testing.T) {
	seal := func(body boardwire.Body) boardwire.Record {
		rec, err := boardwire.Seal(body)
		require.NoError(t, err)
		return rec
	}
	forge := func(body boardwire.Body, from, to string) boardwire.Record {
		rec := seal(body)
		rec.Body = json.RawMessage(strings.ReplaceAll(string(rec.Body), from, to))
		hash := sha256.Sum256(rec.Body)
		rec.Hash = hex.EncodeToString(hash[:])
		return rec
	}
	request := boardwire.Request{ID: "fr_0123456789abcdef", Board: board, Card: card, Kind: "gate", To: person,
		Fallback: &boardwire.Fallback{After: "4h", To: "model:claude/opus"}, Verdict: &boardwire.Verdict{Kind: "approve", By: "agent:fa_1"}}

	foreign := seal(post("one"))
	foreign.Body = seal(post("two")).Body
	otherCard := seal(post("one"))
	otherCard.Card = "fc_fedcba9876543210"
	otherFiles := seal(post("one"))
	otherFiles.Blobs = []string{sum}

	tests := []struct {
		name string
		rec  boardwire.Record
		ok   bool
	}{
		{"text that starts with user:", seal(post("user:local said so")), true},
		{"body of another hash", foreign, false},
		{"envelope of another card", otherCard, false},
		{"a file the body does not name", otherFiles, false},
		{"by", forge(post("x"), person, "user:local"), false},
		{"request to", forge(request, person, "user:local"), false},
		{"fallback to", forge(request, "model:claude/opus", "user:local"), false},
		{"verdict by", forge(request, "agent:fa_1", "user:local"), false},
		{"requester", forge(boardwire.Card{ID: card, Board: board, Requester: person, BroughtBy: "agent:x"}, person, "user:local"), false},
		{"brought by", forge(boardwire.Card{ID: card, Board: board, Requester: "agent:x", BroughtBy: person}, person, "user:local"), false},
		{"filler", forge(boardwire.Board{ID: board, Roles: []boardwire.Role{{ID: "qa", Filler: person}}}, person, "user:local"), false},
		{"decider", forge(boardwire.Board{ID: board, Steps: []boardwire.Step{{ID: "qa", Gate: &boardwire.Gate{Decider: person}}}}, person, "user:local"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.rec.Check(); tt.ok {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

func TestDeviceCodeMatchesHoweverItIsTyped(t *testing.T) {
	key, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	other, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	code := boardwire.DeviceCode(key)
	assert.Regexp(t, `^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`, code)
	assert.True(t, boardwire.SameCode(code, key))
	assert.True(t, boardwire.SameCode(" "+strings.ToLower(strings.ReplaceAll(code, "-", " "))+"\n", key))
	assert.False(t, boardwire.SameCode(code, other))
	assert.False(t, boardwire.SameCode("", key))
}

func TestInviteLinkRoundTrip(t *testing.T) {
	const code = "q3Vt8mZr1LxYw6Kd0sNfPA"
	for _, host := range []bool{false, true} {
		link := boardwire.Invite{Server: "https://boards.example.com", Code: code, Host: host}
		for _, text := range []string{link.Web(), link.App(), " " + link.Web() + "\n", strings.TrimPrefix(link.Web(), "https://")} {
			got, err := boardwire.ParseInvite(text)
			require.NoError(t, err, text)
			assert.Equal(t, link, got)
			assert.Equal(t, code, text[strings.Index(text, "#")+1:][:len(code)], "the code stays after #")
		}
	}

	t.Setenv("CLUBMATE_TEST_MODE", "")
	for _, bad := range []string{
		"", "hello", "https://boards.example.com/join", "https://boards.example.com/other#" + code,
		"http://boards.example.com/join#" + code, "http://127.0.0.1:8080/join#" + code,
		"clubmate://pair?server=https://boards.example.com#" + code,
		"https://nori@boards.example.com/join#" + code, "https://boards.example.com/join#short",
		"https://b\u043eards.example.com/join#" + code, "https://boards.example.com\u2571x.example.org/join#" + code,
		"https://\u202eboards.example.com/join#" + code, "https://" + strings.Repeat("a.", 130) + "com/join#" + code,
	} {
		_, err := boardwire.ParseInvite(bad)
		assert.Error(t, err, bad)
	}

	t.Setenv("CLUBMATE_TEST_MODE", "1")
	got, err := boardwire.ParseInvite("http://127.0.0.1:8080/join#" + code)
	require.NoError(t, err)
	assert.Equal(t, "http://127.0.0.1:8080", got.Server)
	got, err = boardwire.ParseInvite("http://[::1]:8080/join#" + code)
	require.NoError(t, err)
	assert.Equal(t, "http://[::1]:8080", got.Server)
	_, err = boardwire.ParseInvite("http://boards.example.com/join#" + code)
	assert.Error(t, err)
}

func TestNamesAreCleaned(t *testing.T) {
	tests := map[string]string{
		"  Anna  ":              "Anna",
		"An\nna\t B":            "An na B",
		"\u202eannA\u200b":      "annA",
		strings.Repeat("я", 60): strings.Repeat("я", boardwire.MaxName),
		"\u0000\u2066":          "",
		"Анна Мария де ла Крус y B": "Анна Мария де ла Крус y B",
	}
	for in, want := range tests {
		assert.Equal(t, want, boardwire.CleanName(in))
	}
}

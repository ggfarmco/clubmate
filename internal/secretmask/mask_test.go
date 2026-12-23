package secretmask_test

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/secretmask"
)

func masker(pairs ...string) *secretmask.Masker {
	var values []secretmask.Value
	for i := 0; i < len(pairs); i += 2 {
		values = append(values, secretmask.Value{Name: pairs[i], Secret: []byte(pairs[i+1])})
	}
	return secretmask.New(values)
}

func TestMasksAllForms(t *testing.T) {
	const value = "s3cr3t/value 12?3"
	m := masker("DB_PASS", value)
	quoted, err := json.Marshal(value + `"`)
	require.NoError(t, err)
	for name, in := range map[string]string{
		"raw":       value,
		"query":     url.QueryEscape(value),
		"path":      url.PathEscape(value),
		"js":        "s3cr3t%2Fvalue%2012%3F3",
		"python":    "s3cr3t/value%2012%3F3",
		"lower":     "s3cr3t%2fvalue%2012%3f3",
		"hex":       hex.EncodeToString([]byte(value)),
		"upper hex": strings.ToUpper(hex.EncodeToString([]byte(value))),
	} {
		assert.Equal(t, "a ‹DB_PASS› b", m.String("a "+in+" b"), name)
	}
	assert.Equal(t, `{"p":"‹Q›"}`, masker("Q", value+`"`).String(`{"p":`+string(quoted)+`}`))
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		for _, prefix := range []string{"", "x", "xy"} {
			whole := enc.EncodeToString([]byte(prefix + value + "tail"))
			got := m.String(whole)
			assert.Contains(t, got, "‹DB_PASS›")
			assert.Less(t, len(strings.Replace(got, "‹DB_PASS›", "", 1)), len(whole)-20)
			assert.NotContains(t, got, enc.EncodeToString([]byte(prefix + value))[4:20])
		}
	}
}

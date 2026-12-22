package secretmask_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/secretmask"
	"clubmate/internal/testutil"
)

func masker(pairs ...string) *secretmask.Masker {
	var values []secretmask.Value
	for i := 0; i < len(pairs); i += 2 {
		values = append(values, secretmask.Value{Name: pairs[i], Secret: []byte(pairs[i+1])})
	}
	return secretmask.New(values)
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func pemKey(t *testing.T, key any) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func bodyLines(key string) []string {
	lines := strings.Split(strings.TrimSpace(key), "\n")
	return lines[1 : len(lines)-1]
}

func opensshKey(t *testing.T, args ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "key")
	require.NoError(t, exec.Command("/usr/bin/ssh-keygen", append([]string{"-q", "-N", "", "-f", path}, args...)...).Run())
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(raw)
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

func TestSplitAcrossWrites(t *testing.T) {
	const value = "s3cr3t-value-123"
	for cut := 1; cut < len(value); cut++ {
		var out bytes.Buffer
		w := masker("DB_PASS", value).Writer(&out)
		for _, part := range []string{"pass=" + value[:cut], value[cut:] + "\nend"} {
			n, err := w.Write([]byte(part))
			require.NoError(t, err)
			require.Equal(t, len(part), n)
		}
		require.NoError(t, w.Close())
		assert.Equal(t, "pass=‹DB_PASS›\nend", out.String())
	}
}

func TestPlainOutputIsNotHeldBack(t *testing.T) {
	var out bytes.Buffer
	w := masker("BIG", strings.Repeat("0123456789abcdef", 200)).Writer(&out)
	_, err := w.Write([]byte("listening on port 3000\n"))
	require.NoError(t, err)
	assert.Equal(t, "listening on port 3000\n", out.String())
}

func TestAFalseStartComesOutWhole(t *testing.T) {
	var out bytes.Buffer
	w := masker("A", "abcdefgh123", "B", "cdefghXYZ").Writer(&out)
	for _, part := range []string{"abcdefgh", "XYZ", "!"} {
		_, err := w.Write([]byte(part))
		require.NoError(t, err)
	}
	assert.Equal(t, "ab‹B›!", out.String())
}

func TestAReleasedStartStillCompletesTheValue(t *testing.T) {
	var out syncBuffer
	w := masker("A", "password-value", "B", "word-other").Writer(&out)
	write := func(s string) {
		_, err := w.Write([]byte(s))
		require.NoError(t, err)
	}
	write("enter pass")
	testutil.Eventually(t, func() bool { return out.String() == "enter pass" }, 5*time.Second)
	write("word-value\npass")
	testutil.Eventually(t, func() bool { return out.String() == "enter pass‹A›\npass" }, 5*time.Second)
	write("word-other pa")
	testutil.Eventually(t, func() bool { return out.String() == "enter pass‹A›\npass‹B› pa" }, 5*time.Second)
	write("th")
	require.NoError(t, w.Close())
	assert.Equal(t, "enter pass‹A›\npass‹B› path", out.String())
}

func TestAShortStartIsReleasedAfterAPauseAndALongOneIsNot(t *testing.T) {
	var short, long syncBuffer
	m := masker("A", "password-value")
	ws, wl := m.Writer(&short), m.Writer(&long)
	_, err := ws.Write([]byte("enter pass"))
	require.NoError(t, err)
	_, err = wl.Write([]byte("enter password-v"))
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return short.String() == "enter pass" }, 5*time.Second)
	assert.Equal(t, "enter ", long.String())
	require.NoError(t, wl.Close())
	assert.Equal(t, "enter password-v", long.String())
}

func TestLongestWins(t *testing.T) {
	assert.Equal(t, "‹B›", masker("A", "abcdefgh", "B", "abcdefgh123").String("abcdefgh123"))
}

func TestShortValuesAreNotMasked(t *testing.T) {
	assert.Equal(t, "x abcdefg", masker("A", "abcdefg").String("x abcdefg"))
}

func TestATrailingNewlineIsNoPartOfTheValue(t *testing.T) {
	assert.Equal(t, "‹A›", masker("A", "file-content-1\n").String("file-content-1"))
}

func TestKeyLinesAreMasked(t *testing.T) {
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	openssh := opensshKey(t, "-t", "ed25519", "-C", "dummy@example")
	openLines := bodyLines(openssh)
	noComment := opensshKey(t, "-t", "ecdsa", "-b", "256", "-C", "")
	noCommentLines := bodyLines(noComment)
	token := "eyJhbGciOiJSUzI1NiIsImtpZCI6IjEyMyJ9"
	kubeconfig := "users:\n- name: dev\n  user:\n    token: " + token + "\n"
	p8 := pemKey(t, ed)
	account, err := json.Marshal(map[string]string{"private_key": p8})
	require.NoError(t, err)
	rsaPEM := pemKey(t, rsaKey)
	rsaLines := bodyLines(rsaPEM)
	tests := []struct {
		name, value string
		lines       []string
	}{
		{"openssh", openssh, openLines[1 : len(openLines)-1]},
		{"openssh with key bytes in the last line", noComment, noCommentLines[1:]},
		{"rsa pkcs8", rsaPEM, rsaLines[:len(rsaLines)-1]},
		{"ed25519 p8", p8, bodyLines(p8)},
		{"key in one line of json", string(account), bodyLines(p8)},
		{"kubeconfig token", kubeconfig, []string{token}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := masker("KEY", tt.value)
			require.NotEmpty(t, tt.lines)
			for _, line := range tt.lines {
				assert.Equal(t, "‹KEY›", m.String(line))
			}
			assert.Equal(t, "‹KEY›", strings.TrimSpace(m.String(tt.value)))
		})
	}
}

func TestArmorAndCommonLinesAreNotMasked(t *testing.T) {
	openssh := opensshKey(t, "-t", "ecdsa", "-b", "521", "-C", strings.Repeat("long-comment-", 8))
	lines := bodyLines(openssh)
	account := `{
  "type": "service_account",
  "auth_provider_x509_cert_url": "https://www.example.com/certs",
  "ca": "/usr/local/share/certificates/example",
  "note": "------------------------------"
}`
	names := []string{
		"GOOGLE_APPLICATION_CREDENTIALS", "AWS_SECRET_ACCESS_KEY_ID", "enable_experimental_feature_x", "my-production-cluster-east-1",
		"enableExperimentalFeatureGates", "/Users/dummy2/Library/ApplicationSupport/dummyApp", "com/repos/DummyOrg/dummyRepo/contents", "0x" + strings.Repeat("0", 39) + "2",
	}
	for value, plain := range map[string][]string{
		openssh: {"-----BEGIN OPENSSH PRIVATE KEY-----", "-----END OPENSSH PRIVATE KEY-----", lines[0], lines[len(lines)-1]},
		account: {`"type": "service_account",`, `"auth_provider_x509_cert_url"`, "/usr/local/share/certificates/example", "------------------------------"},
		"names:\n- " + strings.Join(names, "\n- ") + "\n": names,
	} {
		m := masker("KEY", value)
		for _, line := range plain {
			assert.Equal(t, line, m.String(line))
		}
	}
}

func TestPasswordsInAFileAreMasked(t *testing.T) {
	for name, tt := range map[string]struct {
		file   string
		hidden []string
		plain  []string
	}{
		"yaml": {
			"db:\n  user: app\n  password: pw one, 2 # old\n  password_env: DB_PASSWORD_MAIN\n  passphrase: 'blue-tiger-moon'\n  auth: required\n  secret: my-app-tls\n  api_key: \"$API_KEY\"\n  author: Jane Example\n  next_token: The token of the next page\n  token: nextPageToken\n",
			[]string{"pw one, 2", "blue-tiger-moon"},
			[]string{"DB_PASSWORD_MAIN", "required", "my-app-tls", "$API_KEY", "Jane Example", "password", "The token of the next page", "nextPageToken"},
		},
		"json": {
			"{\n  \"token\": \"tok\\u002fen-12\", \"token_uri\": \"https://example.com/token\",\n  \"clientSecret\": \"cs-dummy-1\", \"client_id\": \"client-dummy-1\"\n}",
			[]string{"tok/en-12", "cs-dummy-1"},
			[]string{"https://example.com/token", "client-dummy-1"},
		},
		"ini": {
			"[default]\naws_access_key_id = AKIADUMMY1\naws_secret_access_key = /dummy+Key1\nsession_token_path = /var/run/token1\n",
			[]string{"/dummy+Key1"},
			[]string{"AKIADUMMY1", "/var/run/token1"},
		},
		"properties": {
			"spring.datasource.username=app-user-1\nspring.datasource.password=s3cr#t;pw\njdbc.password=password\n",
			[]string{"s3cr#t;pw"},
			[]string{"app-user-1", "password"},
		},
		"cut values": {
			"[db]\npassword=pw;x=one-1\npwd = pw #one two=2\npassphrase = \"{quoted-1\"\ntoken = abcdefghijklmnopqrstuvwxyz\n",
			[]string{"pw;x=one-1", "pw #one two=2", "{quoted-1", "abcdefghijklmnopqrstuvwxyz"},
			nil,
		},
		"yaml block": {
			"db:\n  password: |-\n    block-pw-1\n    block-pw-2\n  user: app-user-1\ntls:\n  private_key: |\n    -----BEGIN PRIVATE KEY-----\n    short\n    -----END PRIVATE KEY-----\n",
			[]string{"block-pw-1", "block-pw-2"},
			[]string{"app-user-1", "-----BEGIN PRIVATE KEY-----"},
		},
		"npmrc":  {"registry=https://registry.example.com/\n//registry.example.com/:_authToken=npm_dummy1\n", []string{"npm_dummy1"}, []string{"registry.example.com"}},
		"netrc":  {"machine api.example.com login app-user-1 password net-pw-1\nmachine b.example.com\n  login bot-user-2\n  password net-pw-2\n", []string{"net-pw-1", "net-pw-2"}, []string{"app-user-1", "bot-user-2", "api.example.com"}},
		"pgpass": {"db.example.com:5432:shop:app-user:pg:pw\\\\one1\n*:*:*:postgres:postgres\n", []string{`pg:pw\one1`}, []string{"app-user", "postgres"}},
		"url":    {"databases:\n  main: postgres://app-user:url%2Fpw-1@db.example.com/shop\n  local: postgres://postgres:postgres@localhost/shop\n", []string{"url%2Fpw-1", "url/pw-1"}, []string{"app-user", "postgres", "db.example.com"}},
		"azure":  {"[storage]\nconn = AccountName=dummyaccount;AccountKey=ZHVtbXk+a2V5;EndpointSuffix=core.example.net\n", []string{"ZHVtbXk+a2V5"}, []string{"dummyaccount", "core.example.net"}},
		"dsn":    {"db:\n  dsn: \"host=db.example.com password=dsn-pw-1 dbname=shop-main\"\n", []string{"dsn-pw-1"}, []string{"shop-main"}},
		"header": {"headers:\n  Authorization: Bearer bear-tok-1\n", []string{"bear-tok-1"}, []string{"Bearer"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := masker("FILE", tt.file)
			for _, text := range tt.hidden {
				assert.Equal(t, "say ‹FILE›.", m.String("say "+text+"."))
			}
			for _, text := range tt.plain {
				assert.Equal(t, "say "+text+".", m.String("say "+text+"."))
			}
		})
	}
}

func TestMaskNamesWhatItFound(t *testing.T) {
	m := masker("A", "value-one-1", "B", "value-two-2", "C", "value-three-3")
	text, names := m.Mask("value-two-2 value-one-1 value-two-2")
	assert.Equal(t, "‹B› ‹A› ‹B›", text)
	assert.Equal(t, []string{"A", "B"}, names)
}

package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDotenvParsesQuotesAndMultiline(t *testing.T) {
	t.Parallel()
	raw := "\ufeff# settings\r\nPLAIN = a b=c \r\nexport  SHORT=1\n\nSINGLE='it # is \\n' # note\nDOUBLE=\"line one\\nline two\"\nKEY=\"-----BEGIN\r\nabc\r\n-----END\"\n  APOS=it's\nWIN=C:\\new\nLAST=x"
	got := map[string]string{}
	for _, l := range parseDotenv([]byte(raw)) {
		require.Empty(t, l.Why, l.Name)
		got[l.Name] = l.Value
	}
	assert.Equal(t, map[string]string{
		"PLAIN": "a b=c", "SHORT": "1", "SINGLE": `it # is \n`, "DOUBLE": "line one\nline two",
		"KEY": "-----BEGIN\nabc\n-----END", "APOS": "it's", "WIN": `C:\new`, "LAST": "x",
	}, got)
}

func TestUnclearLinesStayInTheFile(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ line, why string }{
		"variable":             {`A=$HOME/x`, whyVariable},
		"braces":               {`A="${HOME}/x"`, whyVariable},
		"single quotes":        {`A='pa$word'`, whyVariable},
		"open quote":           {`A="abc`, whyOpenQuote},
		"open quote, more":     {"A=\"abc\nB=\"x\"", whyOpenQuote},
		"comment":              {`A=abc # note`, whyHash},
		"hash":                 {`A=ab#c`, whyHash},
		"empty":                {`A=`, whyEmpty},
		"empty quotes":         {`A=""`, whyEmpty},
		"escape":               {`A="a\tb"`, whyBackslash},
		"escaped single quote": {`A='it\'s'`, whyBackslash},
		"backtick":             {"A=`x`", whyBacktick},
		"text after":           {`A="x"y`, whyAfterQuote},
		"system name":          {`PATH=/bin`, whyName},
		"dotted name":          {`a.b=1`, whyName},
		"not text":             {"A=\xff\xfe", whyNotText},
		"old line ends":        {"A=1\rB=2\n", whyNotText},
		"old line end quoted":  {"A=\"1\r2\"\n", whyNotText},
		"too long":             {"A=" + strings.Repeat("x", maxValue+1), whyLong},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lines := parseDotenv([]byte("FIRST=1\n" + tt.line + "\nLAST=2\n"))
			assert.Equal(t, tt.why, lines[1].Why)
			assert.Empty(t, lines[1].Value)
			assert.Equal(t, []string{"1", "2"}, []string{lines[0].Value, lines[len(lines)-1].Value})
		})
	}
	twice := parseDotenv([]byte("A=1\nB=2\nexport A=3\n"))
	assert.Equal(t, []string{whyTwice, "", whyTwice}, []string{twice[0].Why, twice[1].Why, twice[2].Why})
}

func TestDotenvRoundTrip(t *testing.T) {
	t.Parallel()
	values := []string{
		"plain", "a#b", " a # b ", "it's", `say "hi"`, `it's "x"`, "two\nlines", "a$b", "${A}", `C:\new`, `\n`, `it's\`, "`x`", "=", "ключ", "tab\tin",
		"-----BEGIN\nabc=\n-----END\n",
	}
	for _, v := range values {
		text, err := writeDotenv([]envPair{{Env: "FIRST", Value: "1"}, {Env: "A", Value: v}, {Env: "LAST", Value: "2"}})
		require.NoError(t, err, "%q", v)
		lines := parseDotenv(text)
		require.Len(t, lines, 3, "%q → %s", v, text)
		if strings.Contains(v, "$") {
			assert.Equal(t, whyVariable, lines[1].Why)
			assert.Contains(t, string(text), "A='"+v+"'\n")
			continue
		}
		assert.Equal(t, v, lines[1].Value, "%s", text)
	}
	for _, v := range []string{`'"#`, "'$x", "it's \"x\"\n", "'\\\n", "a\rb"} {
		_, err := writeDotenv([]envPair{{Env: "BAD_ONE", Value: v}})
		require.ErrorContains(t, err, "BAD_ONE", "%q", v)
		assert.NotContains(t, err.Error(), v)
	}
}

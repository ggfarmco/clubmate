package secretmask

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"regexp"
	"slices"
	"strings"
)

const (
	minWord      = 24
	minLetters   = 5
	opensshBegin = "-----BEGIN OPENSSH PRIVATE KEY-----"
	opensshEnd   = "-----END OPENSSH PRIVATE KEY-----"
	opensshMagic = "openssh-key-v1\x00"
)

var (
	wordShape = regexp.MustCompile(`^([A-Za-z0-9+/]+|[A-Za-z0-9_-]+)={0,2}$`)
	hasDigit  = regexp.MustCompile(`[0-9]`)
	keyName   = regexp.MustCompile(`^[a-z]+[0-9]*([_-]([a-z]+[0-9]*|[0-9]{1,4}))+$|^[A-Z]+[0-9]*(_([A-Z]+[0-9]*|[0-9]{1,4}))+$`)
	pathName  = regexp.MustCompile(`^/?[A-Za-z]+[0-9]*(/[A-Za-z]+[0-9]*){2,}/?$`)
	keyBody   = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]+-----.*?-----END `)
	wordSplit = regexp.MustCompile("\\\\[nrt]|[\\s\"'`:=,.\\\\]")
)

func words(v string) []string {
	if !manyLines(v) {
		return nil
	}
	skip, keys := opensshCommon(v), keyBody.FindAllStringIndex(v, -1)
	var out []string
	start := 0
	add := func(end, next int) {
		word, from := v[start:end], start
		start = next
		if len(word) < minWord || !wordShape.MatchString(word) || !manyLetters(word) || slices.Contains(skip, word) {
			return
		}
		inKey := slices.ContainsFunc(keys, func(at []int) bool { return at[0] <= from && end <= at[1] })
		if !inKey && (!hasDigit.MatchString(word) || pathName.MatchString(word) || keyName.MatchString(word)) {
			return
		}
		out = append(out, word)
	}
	for _, at := range wordSplit.FindAllStringIndex(v, -1) {
		if at[0] < start {
			continue
		}
		end, next := at[0], at[1]
		if v[at[0]] == '=' && isPadding(v, at[0]) {
			for end < len(v) && v[end] == '=' {
				end++
			}
			next = end
		}
		add(end, next)
	}
	add(len(v), len(v))
	return out
}

func manyLetters(word string) bool {
	seen := map[rune]bool{}
	for _, r := range word {
		seen[r] = true
	}
	return len(seen) >= minLetters
}

func isPadding(v string, at int) bool {
	end := at
	for end < len(v) && v[end] == '=' {
		end++
	}
	if end-at > 2 {
		return false
	}
	rest := v[end:]
	return rest == "" || strings.ContainsAny(rest[:1], "\r\n \t\"'`,") || strings.HasPrefix(rest, `\n`)
}

func opensshCommon(v string) []string {
	var out []string
	for {
		_, body, ok := strings.Cut(v, opensshBegin)
		if !ok {
			return out
		}
		body, rest, _ := strings.Cut(body, opensshEnd)
		lines := strings.Fields(strings.NewReplacer(`\n`, "\n", `\r`, "\n").Replace(body))
		if len(lines) > 0 {
			out = append(out, lines[0])
			if last := lines[len(lines)-1]; !holdsKey(strings.Join(lines, ""), last) {
				out = append(out, last)
			}
		}
		v = rest
	}
}

func holdsKey(body, last string) bool {
	raw, err := base64.StdEncoding.DecodeString(body)
	if err != nil || !bytes.HasPrefix(raw, []byte(opensshMagic)) {
		return true
	}
	start := (len(body) - len(last)) / 4 * 3
	b := raw[len(opensshMagic):]
	cipher, b, ok := sshString(b)
	if !ok || string(cipher) != "none" {
		return true
	}
	for range 2 {
		if _, b, ok = sshString(b); !ok {
			return true
		}
	}
	if len(b) < 4 {
		return true
	}
	if _, b, ok = sshString(b[4:]); !ok {
		return true
	}
	private, _, ok := sshString(b)
	if !ok || len(private) < 8 {
		return true
	}
	fields := private[8:]
	end := len(raw)
	for {
		comment := end - len(fields)
		if _, fields, ok = sshString(fields); !ok {
			return true
		}
		if isSSHPadding(fields) {
			return start < comment
		}
	}
}

func sshString(b []byte) (field, rest []byte, ok bool) {
	if len(b) < 4 {
		return nil, nil, false
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(n) > uint64(len(b)-4) {
		return nil, nil, false
	}
	return b[4 : 4+n], b[4+n:], true
}

func isSSHPadding(b []byte) bool {
	for i, c := range b {
		if int(c) != i+1 {
			return false
		}
	}
	return len(b) < 256
}

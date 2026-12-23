package boardwire

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"strings"
	"unicode"
)

const (
	MaxName = 40

	codeGroup  = 4
	codeGroups = 3
)

var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

func DeviceCode(key ed25519.PublicKey) string {
	code := plainCode(key)
	groups := make([]string, 0, codeGroups)
	for i := 0; i < len(code); i += codeGroup {
		groups = append(groups, code[i:i+codeGroup])
	}
	return strings.Join(groups, "-")
}

func SameCode(typed string, key ed25519.PublicKey) bool {
	typed = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return unicode.ToUpper(r)
	}, typed)
	return subtle.ConstantTimeCompare([]byte(typed), []byte(plainCode(key))) == 1
}

func CleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsPrint(r):
			return r
		}
		return -1
	}, name)
	runes := []rune(strings.Join(strings.Fields(name), " "))
	return strings.TrimSpace(string(runes[:min(len(runes), MaxName)]))
}

func plainCode(key ed25519.PublicKey) string {
	sum := sha256.Sum256(key)
	return crockford.EncodeToString(sum[:])[:codeGroup*codeGroups]
}

package tunnel

import (
	"encoding/base32"
	"slices"
	"strings"
)

const (
	deviceCodeLabel = "clubmate device code v1"
	deviceCodeChars = 12
	deviceCodeGroup = 4
)

var codeAlphabet = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// DeviceCode is what the owner and the new device compare: 60 bits over the key of the computer and the key of the device.
// A key that somebody put in between gives another code on one side.
func DeviceCode(computer, device []byte) string {
	sum := hash(slices.Concat([]byte(deviceCodeLabel), computer), device)
	code := codeAlphabet.EncodeToString(sum[:8])[:deviceCodeChars]
	return strings.Join([]string{code[:deviceCodeGroup], code[deviceCodeGroup : 2*deviceCodeGroup], code[2*deviceCodeGroup:]}, "-")
}

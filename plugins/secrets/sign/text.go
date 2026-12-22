package sign

import (
	"encoding/hex"
	"math/big"
	"strconv"
	"strings"
)

const titleText = 80

func hex0x(raw []byte) string { return "0x" + hex.EncodeToString(raw) }

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func quote(text string) string { return "“" + escape(text) + "”" }

func quoteShort(text string) string {
	runes := []rune(escape(text))
	if len(runes) > titleText {
		runes = append(runes[:titleText-1], '…')
	}
	return "“" + string(runes) + "”"
}

func escape(text string) string {
	out := strconv.Quote(text)
	return strings.ReplaceAll(out[1:len(out)-1], `\"`, `"`)
}

func units(n *big.Int, decimals int) string {
	digits := new(big.Int).Abs(n).String()
	if pad := decimals + 1 - len(digits); pad > 0 {
		digits = strings.Repeat("0", pad) + digits
	}
	whole, part := digits[:len(digits)-decimals], strings.TrimRight(digits[len(digits)-decimals:], "0")
	if part != "" {
		whole += "." + part
	}
	if n.Sign() < 0 {
		return "-" + whole
	}
	return whole
}

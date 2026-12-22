package sign

import "math/big"

const base58Digits = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

func base58(raw []byte) string {
	var out []byte
	n, mod, radix := new(big.Int).SetBytes(raw), new(big.Int), big.NewInt(int64(len(base58Digits)))
	for n.Sign() > 0 {
		n.DivMod(n, radix, mod)
		out = append(out, base58Digits[mod.Int64()])
	}
	for _, b := range raw {
		if b != 0 {
			break
		}
		out = append(out, base58Digits[0])
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return string(out)
}

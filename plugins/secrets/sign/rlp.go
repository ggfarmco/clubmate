package sign

import (
	"errors"
	"math/big"
)

var errRLP = errors.New("these are not the bytes of one unsigned transaction")

func rlpBytes(raw []byte) []byte {
	if len(raw) == 1 && raw[0] < 0x80 {
		return []byte{raw[0]}
	}
	return append(rlpHead(0x80, len(raw)), raw...)
}

func rlpInt(n *big.Int) []byte { return rlpBytes(n.Bytes()) }

func rlpList(items ...[]byte) []byte {
	var body []byte
	for _, item := range items {
		body = append(body, item...)
	}
	return append(rlpHead(0xc0, len(body)), body...)
}

func rlpHead(base byte, size int) []byte {
	if size < 56 {
		return []byte{base + byte(size)}
	}
	length := big.NewInt(int64(size)).Bytes()
	return append([]byte{base + 55 + byte(len(length))}, length...)
}

func rlpDecode(raw []byte) (any, error) {
	v, rest, err := rlpNext(raw, 0)
	if err != nil || len(rest) > 0 {
		return nil, errRLP
	}
	return v, nil
}

func rlpNext(raw []byte, depth int) (any, []byte, error) {
	if len(raw) == 0 || depth > maxLevels {
		return nil, nil, errRLP
	}
	head := raw[0]
	if head < 0x80 {
		return raw[:1], raw[1:], nil
	}
	list := head >= 0xc0
	size := int(head & 0x3f)
	raw = raw[1:]
	if size > 55 {
		width := size - 55
		if width > 4 || len(raw) < width {
			return nil, nil, errRLP
		}
		size = int(new(big.Int).SetBytes(raw[:width]).Int64())
		raw = raw[width:]
	}
	if size > len(raw) {
		return nil, nil, errRLP
	}
	body, rest := raw[:size], raw[size:]
	if !list {
		return body, rest, nil
	}
	items := []any{}
	for len(body) > 0 {
		var item any
		var err error
		if item, body, err = rlpNext(body, depth+1); err != nil {
			return nil, nil, err
		}
		items = append(items, item)
	}
	return items, rest, nil
}

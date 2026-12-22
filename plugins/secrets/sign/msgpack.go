package sign

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
)

var errNumber = errors.New("a number in the action is no whole number of 64 bits. Write prices and sizes as text")

func msgpack(out []byte, v any) ([]byte, error) {
	switch v := v.(type) {
	case nil:
		return append(out, 0xc0), nil
	case bool:
		if v {
			return append(out, 0xc3), nil
		}
		return append(out, 0xc2), nil
	case string:
		return append(packHead(out, len(v), 0xa0, 32, 0xd9), v...), nil
	case json.Number:
		return packNumber(out, v)
	case []any:
		out = packHead(out, len(v), 0x90, 16, 0xdb)
		var err error
		for _, item := range v {
			if out, err = msgpack(out, item); err != nil {
				return nil, err
			}
		}
		return out, nil
	case *object:
		out = packHead(out, len(v.keys), 0x80, 16, 0xdd)
		var err error
		for _, key := range v.keys {
			if out, err = msgpack(out, key); err != nil {
				return nil, err
			}
			if out, err = msgpack(out, v.values[key]); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return nil, errJSON
}

func packHead(out []byte, size int, short byte, below int, tag byte) []byte {
	switch {
	case size < below:
		return append(out, short|byte(size))
	case size < 1<<8 && short == 0xa0:
		return append(out, tag, byte(size))
	case size < 1<<16:
		return binary.BigEndian.AppendUint16(append(out, tag+1), uint16(size))
	}
	return binary.BigEndian.AppendUint32(append(out, tag+2), uint32(size))
}

func packNumber(out []byte, v json.Number) ([]byte, error) {
	n, ok := new(big.Int), wholeNumber.MatchString(v.String()) && len(v) <= 20
	if ok {
		n, ok = n.SetString(v.String(), 10)
	}
	switch {
	case !ok || !n.IsUint64() && !n.IsInt64():
		return nil, errNumber
	case n.Sign() >= 0:
		return packUint(out, n.Uint64()), nil
	}
	switch i := n.Int64(); {
	case i >= -32:
		return append(out, byte(i)), nil
	case i >= -1<<7:
		return append(out, 0xd0, byte(i)), nil
	case i >= -1<<15:
		return binary.BigEndian.AppendUint16(append(out, 0xd1), uint16(i)), nil
	case i >= -1<<31:
		return binary.BigEndian.AppendUint32(append(out, 0xd2), uint32(i)), nil
	default:
		return binary.BigEndian.AppendUint64(append(out, 0xd3), uint64(i)), nil
	}
}

func packUint(out []byte, n uint64) []byte {
	switch {
	case n < 1<<7:
		return append(out, byte(n))
	case n < 1<<8:
		return append(out, 0xcc, byte(n))
	case n < 1<<16:
		return binary.BigEndian.AppendUint16(append(out, 0xcd), uint16(n))
	case n < 1<<32:
		return binary.BigEndian.AppendUint32(append(out, 0xce), uint32(n))
	}
	return binary.BigEndian.AppendUint64(append(out, 0xcf), n)
}

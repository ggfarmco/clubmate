package sign

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const maxLevels = 32

var (
	errJSON      = errors.New("payload: this is not one JSON value. Write a text in quotes, or an object")
	errDeep      = errors.New("payload: too many levels")
	wholeNumber  = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
	hexQuantity  = regexp.MustCompile(`^0x[0-9a-fA-F]+$`)
	maxUint256   = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	maxUint64    = new(big.Int).SetUint64(1<<64 - 1)
	addressBytes = 20
)

type object struct {
	keys   []string
	values map[string]any
}

func parseJSON(raw []byte) (any, error) {
	if !utf8.Valid(raw) {
		return nil, errJSON
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	v, err := parseValue(d, 0)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, errJSON
	}
	return v, nil
}

func parseValue(d *json.Decoder, depth int) (any, error) {
	if depth > maxLevels {
		return nil, errDeep
	}
	t, err := d.Token()
	if err != nil {
		return nil, errJSON
	}
	switch t {
	case json.Delim('{'):
		return parseObject(d, depth)
	case json.Delim('['):
		list := []any{}
		for d.More() {
			v, err := parseValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		return list, closing(d)
	}
	return t, nil
}

func parseObject(d *json.Decoder, depth int) (any, error) {
	o := &object{values: map[string]any{}}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return nil, errJSON
		}
		key, ok := t.(string)
		if !ok {
			return nil, errJSON
		}
		if _, twice := o.values[key]; twice {
			return nil, fmt.Errorf("payload: the key %s shows twice", quote(key))
		}
		v, err := parseValue(d, depth+1)
		if err != nil {
			return nil, err
		}
		o.keys, o.values[key] = append(o.keys, key), v
	}
	return o, closing(d)
}

func closing(d *json.Decoder) error {
	if _, err := d.Token(); err != nil {
		return errJSON
	}
	return nil
}

func (o *object) has(key string) bool {
	_, ok := o.values[key]
	return ok
}

func (o *object) others(known ...string) []string {
	return slices.DeleteFunc(slices.Clone(o.keys), func(k string) bool { return slices.Contains(known, k) })
}

func (o *object) text(key string) (string, error) {
	s, ok := o.values[key].(string)
	if !ok {
		return "", fmt.Errorf("%s: a text is missing", key)
	}
	return s, nil
}

func (o *object) object(key string) (*object, error) {
	v, ok := o.values[key].(*object)
	if !ok {
		return nil, fmt.Errorf("%s: an object is missing", key)
	}
	return v, nil
}

func (o *object) list(key string) ([]any, error) {
	v, ok := o.values[key].([]any)
	if !ok {
		return nil, fmt.Errorf("%s: a list is missing", key)
	}
	return v, nil
}

func (o *object) flag(key string) (bool, error) {
	v, ok := o.values[key].(bool)
	if !ok {
		return false, fmt.Errorf("%s: true or false is missing", key)
	}
	return v, nil
}

func (o *object) quantity(key string, most *big.Int) (*big.Int, error) {
	n, ok := number(o.values[key])
	if !ok || n.Sign() < 0 || n.Cmp(most) > 0 {
		return nil, fmt.Errorf("%s: a whole number is missing or too large", key)
	}
	return n, nil
}

func number(v any) (*big.Int, bool) {
	text := ""
	switch v := v.(type) {
	case json.Number:
		text = v.String()
	case string:
		text = v
	}
	switch {
	case len(text) > 80:
		return nil, false
	case wholeNumber.MatchString(text):
		return new(big.Int).SetString(text, 10)
	case hexQuantity.MatchString(text):
		return new(big.Int).SetString(text[2:], 16)
	}
	return nil, false
}

func hexBytes(v any) ([]byte, bool) {
	text, ok := v.(string)
	if !ok || !strings.HasPrefix(text, "0x") {
		return nil, false
	}
	raw, err := hex.DecodeString(text[2:])
	return raw, err == nil
}

func addressOf(v any) ([]byte, error) {
	raw, ok := hexBytes(v)
	if !ok || len(raw) != addressBytes {
		return nil, errors.New("this is not a full address")
	}
	text := strings.TrimPrefix(v.(string), "0x")
	if text != strings.ToLower(text) && text != strings.ToUpper(text) && "0x"+text != checksumAddress(raw) {
		return nil, errors.New("the capitals of the address do not fit its checksum")
	}
	return raw, nil
}

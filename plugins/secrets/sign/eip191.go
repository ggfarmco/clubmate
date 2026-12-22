package sign

import (
	"errors"
	"strconv"
	"unicode/utf8"
)

const messagePrefix = "\x19Ethereum Signed Message:\n"

func decodeEIP191(v any) (Request, error) {
	message, err := messageOf(v)
	if err != nil {
		return Request{}, err
	}
	req := Request{Digest: keccak([]byte(messagePrefix+strconv.Itoa(len(message))), message)}
	if utf8.Valid(message) {
		req.Title = "Message: " + quoteShort(string(message))
		req.line("Message", quote(string(message)))
	} else {
		req.Title = "Message: " + strconv.Itoa(len(message)) + " bytes that are no text"
		req.line("Message", hex0x(message))
	}
	req.unknown("a message has no value that a limit can check")
	return req, nil
}

func messageOf(v any) ([]byte, error) {
	switch v := v.(type) {
	case string:
		return []byte(v), nil
	case *object:
		if raw, ok := hexBytes(v.values["raw"]); ok && len(v.keys) == 1 {
			return raw, nil
		}
	}
	return nil, errors.New(`write the message as a JSON text, or its bytes as {"raw": "0x…"}`)
}

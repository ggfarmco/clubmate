package tunnel

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"time"
)

const (
	PairPath   = "/v2/pair"
	StreamPath = "/v2/stream"
	// Only in the authenticated inner reply to an opening.
	StreamProofRequired = 428
	StreamUpPath        = "/v2/up"

	HeaderLine    = "X-Clubmate-Line"
	HeaderSeq     = "X-Clubmate-Seq"
	HeaderHostKey = "X-Clubmate-Host-Key"

	StreamRecords = 1 << 31
	StreamLife    = 24 * time.Hour
	StreamChunk   = 256 << 10
	MaxUp         = 1 << 20
	MaxFrame      = MaxUp + 128<<10

	signLabel     = "clubmate stream v1"
	codeLabel     = "clubmate code v1 "
	socketPrefix  = "ws_"
	socketIDBytes = 12
)

type StreamOpen struct {
	// Original device ticket, only on the fresh encrypted retry.
	RelayTicket string `json:"relayTicket,omitempty"`
	Key         []byte `json:"key"`
	Sign        []byte `json:"sign"`
}

func SocketChannel(msg1 []byte) string {
	sum := sha256.Sum256(msg1)
	return socketPrefix + hex.EncodeToString(sum[:socketIDBytes])
}

func (c *Channel) Strict() {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	c.recvMu.Lock()
	defer c.recvMu.Unlock()
	c.strict = true
}

func (c *Channel) Spent() bool {
	c.sendMu.Lock()
	sent := c.counter
	c.sendMu.Unlock()
	c.recvMu.Lock()
	defer c.recvMu.Unlock()
	return max(sent, c.window.top) >= StreamRecords
}

func (c *Channel) Sign(key ed25519.PrivateKey, device string) []byte {
	return ed25519.Sign(key, c.signed(device))
}

func (c *Channel) Signed(key []byte, device string, sign []byte) bool {
	return len(key) == ed25519.PublicKeySize && ed25519.Verify(key, c.signed(device), sign)
}

func (c *Channel) signed(device string) []byte {
	return slices.Concat([]byte(signLabel), c.keys.h2, []byte(device))
}

// CodeProof shows on this channel alone that a side knows the code of a QR image. The code itself is never sent.
func (c *Channel) CodeProof(code, side string) []byte {
	mac := hmac.New(sha256.New, []byte(code))
	mac.Write([]byte(codeLabel + side))
	mac.Write(c.keys.h2)
	return mac.Sum(nil)
}

func (c *Channel) SealChunk(t Type, re, seq uint32, body []byte) ([]byte, error) {
	plain, flags, err := Pack(nil, body, c.Dict, t == TypeChunk)
	if err != nil {
		return nil, err
	}
	return c.SealAnswer(t, flags, re, seq, plain)
}

func (c *Channel) OpenChunk(m Message, re, seq uint32, limit int) ([]byte, error) {
	if err := m.Answers(re, seq); err != nil {
		return nil, err
	}
	if m.Type != TypeChunk && m.Type != TypeEnd {
		return nil, ErrRecord
	}
	_, body, err := Unpack(m, c.Dict, limit)
	return body, err
}

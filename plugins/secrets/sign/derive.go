package sign

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/sha512"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"golang.org/x/text/unicode/norm"
)

const (
	hardened    = 1 << 31
	maxDepth    = 16
	wordBits    = 11
	seedRounds  = 2048
	seedSize    = 64
	bitcoinSeed = "Bitcoin seed"
	ed25519Seed = "ed25519 seed"
)

var (
	errWordCount = errors.New("phrase: a recovery phrase has 12, 15, 18, 21 or 24 words")
	errChecksum  = errors.New("phrase: the words do not belong together: check each word and the order")
	errPath      = errors.New("path: use a path like m/44'/60'/0'/0/0")
	errHardened  = errors.New("path: Ed25519 needs ' after each number, for example m/44'/501'/0'/0'")
	errNoPhrase  = errors.New("algorithm: a recovery phrase makes keys for secp256k1 and Ed25519 only")
	errNoChild   = errors.New("path: there is no key at this path, use another one")

	paths = map[string]string{Secp256k1: "m/44'/60'/0'/0/0", Ed25519: "m/44'/501'/0'/0'"}

	//go:embed bip39.txt
	wordText string
	wordList = sync.OnceValue(func() map[string]int {
		out := map[string]int{}
		for i, w := range strings.Fields(wordText) {
			out[w] = i
		}
		return out
	})
)

type node struct {
	key   []byte
	chain []byte
}

func DefaultPath(alg string) string { return paths[alg] }

func FromMnemonic(words, passphrase, path, alg string) (Key, error) {
	if !slices.Contains(algorithms, alg) {
		return nil, errAlgorithm(alg)
	}
	if paths[alg] == "" {
		return nil, errNoPhrase
	}
	steps, err := parsePath(path)
	if err != nil {
		return nil, err
	}
	seed, err := mnemonicSeed(words, passphrase)
	if err != nil {
		return nil, err
	}
	n, err := derive(alg, seed, steps)
	if err != nil {
		return nil, err
	}
	return fromScalar(alg, n.key)
}

func mnemonicSeed(text, passphrase string) ([]byte, error) {
	words := strings.Fields(strings.ToLower(norm.NFKD.String(text)))
	if len(words) < 12 || len(words) > 24 || len(words)%3 != 0 {
		return nil, errWordCount
	}
	bits := new(big.Int)
	for i, w := range words {
		at, ok := wordList()[w]
		if !ok {
			return nil, fmt.Errorf("phrase: word %d is not in the English list of recovery words", i+1)
		}
		bits.Or(bits.Lsh(bits, wordBits), big.NewInt(int64(at)))
	}
	check := len(words) / 3
	entropy := new(big.Int).Rsh(bits, uint(check)).FillBytes(make([]byte, check*4))
	sum := sha256.Sum256(entropy)
	if last := new(big.Int).And(bits, big.NewInt(1<<check-1)); last.Int64() != int64(sum[0]>>(8-check)) {
		return nil, errChecksum
	}
	return pbkdf2.Key(sha512.New, strings.Join(words, " "), []byte("mnemonic"+norm.NFKD.String(passphrase)), seedRounds, seedSize)
}

func parsePath(path string) ([]uint32, error) {
	parts := strings.Split(strings.TrimSpace(path), "/")
	if parts[0] != "m" || len(parts) > maxDepth {
		return nil, errPath
	}
	steps := make([]uint32, 0, len(parts)-1)
	for _, part := range parts[1:] {
		digits := strings.TrimRight(part, "'hH")
		n, err := strconv.ParseUint(digits, 10, 31)
		if err != nil || len(part)-len(digits) > 1 || digits != strconv.FormatUint(n, 10) {
			return nil, errPath
		}
		if len(part) > len(digits) {
			n += hardened
		}
		steps = append(steps, uint32(n))
	}
	return steps, nil
}

func derive(alg string, seed []byte, steps []uint32) (node, error) {
	name := bitcoinSeed
	if alg == Ed25519 {
		name = ed25519Seed
	}
	n := split([]byte(name), seed)
	for _, step := range steps {
		if alg == Ed25519 {
			if step < hardened {
				return node{}, errHardened
			}
			n = split(n.chain, n.child(step))
			continue
		}
		next, err := n.secpChild(step)
		if err != nil {
			return node{}, err
		}
		n = next
	}
	return n, nil
}

func (n node) child(step uint32) []byte {
	return binary.BigEndian.AppendUint32(append([]byte{0}, n.key...), step)
}

func (n node) secpChild(step uint32) (node, error) {
	var parent, tweak secp256k1.ModNScalar
	if parent.SetByteSlice(n.key) || parent.IsZero() {
		return node{}, errNoChild
	}
	data := n.child(step)
	if step < hardened {
		data = binary.BigEndian.AppendUint32(secp256k1.NewPrivateKey(&parent).PubKey().SerializeCompressed(), step)
	}
	next := split(n.chain, data)
	if tweak.SetByteSlice(next.key) || tweak.Add(&parent).IsZero() {
		return node{}, errNoChild
	}
	key := tweak.Bytes()
	next.key = key[:]
	return next, nil
}

func split(key, data []byte) node {
	h := hmac.New(sha512.New, key)
	h.Write(data)
	sum := h.Sum(nil)
	return node{key: sum[:scalarSize], chain: sum[scalarSize:]}
}

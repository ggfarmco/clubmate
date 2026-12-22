package sign

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	secpecdsa "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type psbtCase struct{ Name, Payload string }

type psbtVector struct {
	Name, Payload, Signed, Embit, Signature, Digest, TxID string
	Keys                                                  []string
}

type psbtFile struct {
	Vectors                                      []psbtVector
	RefusedSighash, SignerChecks, Invalid, Valid []psbtCase
	Unproven                                     string
}

func TestSchnorrVectors(t *testing.T) {
	for _, v := range vectors[struct {
		Index, Key, Public, Aux, Message, Signature string
		Valid                                       bool
	}](t, "bip340") {
		public, message, signature := unhex(t, v.Public), unhex(t, v.Message), unhex(t, v.Signature)
		assert.Equal(t, v.Valid, schnorrVerify(public, message, signature), v.Index)
		if v.Key == "" || strings.Trim(v.Aux, "0") != "" {
			continue
		}
		var secret secp256k1.ModNScalar
		secret.SetByteSlice(unhex(t, v.Key))
		got, err := schnorrSign(&secret, message)
		require.NoError(t, err)
		assert.Equal(t, signature, got, v.Index)
	}
}

func TestPSBTVectorsSign(t *testing.T) {
	for _, v := range psbts(t).Vectors {
		t.Run(v.Name, func(t *testing.T) {
			payload, last, digest := v.Payload, Signed{}, ""
			for _, text := range v.Keys {
				key, err := ImportHex(Secp256k1, text)
				require.NoError(t, err)
				req, err := Decode(PSBT, quoted(t, payload), key)
				require.NoError(t, err)
				last, err = Sign(req, key)
				require.NoError(t, err)
				payload, digest = last.Tx, hex.EncodeToString(req.Digest)
			}
			if v.Signed != "" {
				assert.Equal(t, v.Signed, last.Tx)
			}
			if v.Embit != "" {
				assertSamePSBTDigests(t, v.Embit, last.Tx)
			}
			if v.Signature != "" {
				assert.Equal(t, v.Signature, last.Signature)
				assert.Equal(t, v.Digest, digest)
			}
			if v.Name == "p2wpkh" || v.Name == "p2tr" {
				assert.Equal(t, v.TxID, last.TxHash)
			} else {
				assert.Empty(t, last.TxHash, "a script of an input can still change the id")
			}
		})
	}
}

func TestPSBTRefusesOtherSighashTypes(t *testing.T) {
	key := counted(t)
	for _, v := range psbts(t).RefusedSighash {
		_, err := Decode(PSBT, quoted(t, v.Payload), key)
		assert.ErrorIs(t, err, errSighash, v.Name)
	}
}

func TestAMalformedPSBTIsRefused(t *testing.T) {
	file := psbts(t)
	key := counted(t)
	for _, v := range slices.Concat(file.Invalid, file.SignerChecks) {
		_, err := Decode(PSBT, quoted(t, v.Payload), key)
		require.Error(t, err, v.Name)
		if v.Name != "A Witness UTXO is provided for a non-witness input" {
			assert.NotErrorIs(t, err, errNoOwnInput, v.Name)
		}
	}
	for _, v := range file.Valid {
		_, err := Decode(PSBT, quoted(t, v.Payload), key)
		require.ErrorIs(t, err, errNoOwnInput, v.Name)
	}
	raw, err := base64.StdEncoding.DecodeString(file.Vectors[3].Payload)
	require.NoError(t, err)
	_, err = Decode(PSBT, quoted(t, base64.StdEncoding.EncodeToString(append(raw, 0))), key)
	assert.ErrorIs(t, err, errPSBT)
}

func TestAnInputWithoutSegWitNeedsItsPreviousTransaction(t *testing.T) {
	doc := readDoc(t, psbts(t).Vectors[slices.IndexFunc(psbts(t).Vectors, func(v psbtVector) bool { return v.Name == "p2pkh" })].Payload)
	coins, err := doc.coins()
	require.NoError(t, err)
	out := binary.LittleEndian.AppendUint64(nil, coins[0].out.value)
	doc.inputs[0] = psbtMap{{key: []byte{inWitnessOut}, value: append(out, btcBlob(coins[0].out.script)...)}}
	_, err = Decode(PSBT, quoted(t, base64.StdEncoding.EncodeToString(doc.bytes())), counted(t))
	assert.ErrorIs(t, err, errPrevTxNeeded)
}

func TestWhatAPSBTMoves(t *testing.T) {
	file := psbts(t)
	key := counted(t)
	for _, v := range file.Vectors[3:] {
		req, err := Decode(PSBT, quoted(t, v.Payload), key)
		require.NoError(t, err)
		require.Len(t, req.Moves, 1, "%s: the change is no payment", v.Name)
		assert.Equal(t, big.NewInt(600_000), req.Moves[0].Value)
		assert.Equal(t, "Bitcoin · 0.006 BTC → "+req.Moves[0].To, req.Title)
		assert.Equal(t, big.NewInt(10_000), req.Fee)
		assert.Empty(t, req.Unknown)
	}
	req, err := Decode(PSBT, quoted(t, file.Unproven), key)
	require.NoError(t, err)
	assert.Contains(t, strings.Join(req.Unknown, "\n"), "not proven")
}

func TestAnOutputThatAnotherKeyCanSpendIsNoChange(t *testing.T) {
	key := counted(t)
	other, err := Generate(Secp256k1)
	require.NoError(t, err)
	oneOfTwo := slices.Concat([]byte{op1, compressedSize}, key.Public(), []byte{compressedSize}, other.Public(), []byte{op1 + 1, opCheckMultisig})
	sum := sha256.Sum256(oneOfTwo)
	_, scripted, ok := tapTweak(key.Public()[1:], sum[:])
	require.True(t, ok)
	for name, c := range map[string]struct {
		script []byte
		more   psbtPair
	}{
		"multisig":            {witnessScript(opFalse, sum[:]), psbtPair{key: []byte{inWitness}, value: oneOfTwo}},
		"Taproot with a tree": {witnessScript(op1, scripted), psbtPair{key: []byte{inTapRoot}, value: sum[:]}},
	} {
		doc := readDoc(t, psbts(t).Vectors[slices.IndexFunc(psbts(t).Vectors, func(v psbtVector) bool { return v.Name == "p2wpkh" })].Payload)
		value := binary.LittleEndian.AppendUint64(nil, doc.tx.outputs[0].value+doc.tx.outputs[1].value)
		out := append(value, btcBlob(c.script)...)
		doc.inputs[0] = psbtMap{{key: []byte{inWitnessOut}, value: out}, c.more}
		doc.tx.outputs[1].script = c.script
		doc.globals[0].value = doc.tx.bytes()
		req, err := Decode(PSBT, quoted(t, base64.StdEncoding.EncodeToString(doc.bytes())), key)
		require.NoError(t, err, name)
		assert.Len(t, req.Moves, 2, name)
	}
}

func TestBitcoinAddresses(t *testing.T) {
	for want, script := range map[string]string{
		"1BvBMSEYstWetqTFn5Au4m4GFg7xJaNVN2":                             "76a91477bff20c60e522dfaa3350c39b030a5d004e839a88ac",
		"3J98t1WpEZ73CNmQviecrnyiWrnqRhWNLy":                             "a914b472a266d0bd89c13706a4132ccfb16f7c3b9fcb87",
		"bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4":                     "0014751e76e8199196d454941c45d1b3a323f1433bd6",
		"bc1p0xlxvlhemja6c4dqv22uapctqupfhlxm9h8z3k2e72q4k9hcz7vqzk5jj0": "512079be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798",
	} {
		got, ok := bitcoinAddress(unhex(t, script))
		assert.True(t, ok)
		assert.Equal(t, want, got)
	}
}

func assertSamePSBTDigests(t *testing.T, other, own string) {
	t.Helper()
	public := counted(t).Public()
	doc := readDoc(t, own)
	coins, err := doc.coins()
	require.NoError(t, err)
	spends, _, err := doc.spends(coins, public)
	require.NoError(t, err)
	require.Len(t, spends, 2)
	key, err := secp256k1.ParsePubKey(public)
	require.NoError(t, err)
	for _, d := range []psbt{doc, readDoc(t, other)} {
		for _, s := range spends {
			in := d.inputs[s.index]
			tap, ok := in.get(inTapSig)
			if final, done := in.get(inFinalWitness); done {
				tap, ok = final[2:], true
			}
			if ok {
				assert.True(t, schnorrVerify(coins[s.index].out.script[2:], s.digest, tap))
				continue
			}
			at := slices.IndexFunc(in, func(p psbtPair) bool { return p.key[0] == inPartialSig })
			require.GreaterOrEqual(t, at, 0)
			signature, err := secpecdsa.ParseDERSignature(in[at].value[:len(in[at].value)-1])
			require.NoError(t, err)
			assert.True(t, signature.Verify(s.digest, key))
		}
	}
}

func readDoc(t *testing.T, text string) psbt {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(text)
	require.NoError(t, err)
	doc, err := readPSBT(raw)
	require.NoError(t, err)
	return doc
}

func psbts(t *testing.T) psbtFile {
	t.Helper()
	raw, err := os.ReadFile("testdata/psbt.json")
	require.NoError(t, err)
	var file psbtFile
	require.NoError(t, json.Unmarshal(raw, &file))
	require.NotEmpty(t, file.Vectors)
	return file
}

func quoted(t *testing.T, text string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(text)
	require.NoError(t, err)
	return raw
}

func counted(t *testing.T) Key {
	t.Helper()
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	key, err := ImportHex(Secp256k1, hex.EncodeToString(raw))
	require.NoError(t, err)
	return key
}

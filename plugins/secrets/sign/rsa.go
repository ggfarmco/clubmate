package sign

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"errors"
)

const (
	newRSABits   = 3072
	leastRSABits = 2048
	mostRSABits  = 8192
)

var errRSABits = errors.New("an RSA key needs 2048 to 8192 bits")

type rsaKey struct {
	key *rsa.PrivateKey
}

func generateRSA() (Key, error) {
	key, err := rsa.GenerateKey(rand.Reader, newRSABits)
	if err != nil {
		return nil, err
	}
	return rsaKey{key: key}, nil
}

func parseRSA(der []byte) (Key, error) {
	key, err := x509.ParsePKCS1PrivateKey(der)
	if err != nil {
		return nil, errStored
	}
	return checkRSA(key)
}

func checkRSA(key *rsa.PrivateKey) (Key, error) {
	if bits := key.N.BitLen(); bits < leastRSABits || bits > mostRSABits {
		return nil, errRSABits
	}
	if key.Validate() != nil {
		return nil, errNoPEM
	}
	return rsaKey{key: key}, nil
}

func (rsaKey) Algorithm() string { return RSA }

func (k rsaKey) Public() []byte { return x509.MarshalPKCS1PublicKey(&k.key.PublicKey) }

func (rsaKey) Address(format string) (string, error) { return "", errAddress(format, RSA) }

func (k rsaKey) Sign(digest []byte, scheme string) ([]byte, error) {
	if len(digest) != sha256.Size {
		return nil, errDigest
	}
	switch scheme {
	case SchemePKCS1:
		return rsa.SignPKCS1v15(rand.Reader, k.key, crypto.SHA256, digest)
	case SchemePSS:
		return rsa.SignPSS(rand.Reader, k.key, crypto.SHA256, digest, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	}
	return nil, errScheme(scheme, RSA)
}

func (k rsaKey) private() []byte { return x509.MarshalPKCS1PrivateKey(k.key) }

func (k rsaKey) export() ([]byte, error) { return exportPEM(k.key) }

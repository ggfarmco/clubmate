package main

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

const (
	tokenAudience = "appstoreconnect-v1"
	tokenLifetime = 15 * time.Minute
	tokenRefresh  = 5 * time.Minute
)

type tokenSource struct {
	keyID   string
	issuer  string
	key     *ecdsa.PrivateKey
	mu      sync.Mutex
	token   string
	expires time.Time
}

func newTokenSource(keyPath, keyID, issuer string) (*tokenSource, error) {
	key, err := loadKey(keyPath)
	if err != nil {
		return nil, err
	}
	return &tokenSource{keyID: keyID, issuer: issuer, key: key}, nil
}

func (s *tokenSource) Token() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.token != "" && now.Add(tokenRefresh).Before(s.expires) {
		return s.token, nil
	}
	token, err := signToken(s.key, s.keyID, s.issuer, now)
	if err != nil {
		return "", err
	}
	s.token = token
	s.expires = now.Add(tokenLifetime)
	return token, nil
}

func loadKey(path string) (*ecdsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read API key: %w", err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("API key: no PEM block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse API key: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("API key is not an ECDSA key")
	}
	return key, nil
}

func signToken(key *ecdsa.PrivateKey, keyID, issuer string, now time.Time) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "ES256", "kid": keyID, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"iss": issuer,
		"iat": now.Unix(),
		"exp": now.Add(tokenLifetime).Unix(),
		"aud": tokenAudience,
	})
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	input := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(input))
	r, sv, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sv.FillBytes(sig[32:])
	return input + "." + enc.EncodeToString(sig), nil
}

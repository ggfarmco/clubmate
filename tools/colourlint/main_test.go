package main

import (
	"path/filepath"
	"testing"
)

const (
	repo        = "../.."
	allowedHits = 88
	rawSwift    = "client/Companion/App/Raw.swift"
	rawLine     = "let ground = Color(.systemGroupedBackground)\n"
)

func TestAllowListOnlyShrinks(t *testing.T) {
	allowed, err := readAllow(filepath.Join(repo, allowPath))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, a := range allowed {
		total += a.hits
	}
	if total != allowedHits {
		t.Fatalf("%s passes %d hits, want %d: give a new colour a role; after you remove a hit, lower allowedHits", allowPath, total, allowedHits)
	}
}

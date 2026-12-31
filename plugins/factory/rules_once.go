package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"clubmate/pkg/id"
)

const (
	cardIDPrefix = "fc"
	entryPrefix  = "fe"
	heldPrefix   = "fw"
	actPrefix    = "act"
)

func hashID(prefix string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "/")))
	return prefix + "_" + hex.EncodeToString(sum[:8])
}

func councilEntryID(council, part string) string { return hashID(entryPrefix, council, part) }

// wakeID is the key of a wake: the same for each try of one post to one run. Two acts on one post (the user asks the run again) differ by act.
func wakeID(entry, run, act string) string {
	if entry == "" {
		return id.New(heldPrefix)
	}
	return hashID(heldPrefix, entry, run, act)
}

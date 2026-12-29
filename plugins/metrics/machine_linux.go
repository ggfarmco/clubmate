package main

import (
	"golang.org/x/sys/unix"
	"strings"
)

func thisMachine() machine {
	m := machine{chip: "other"}
	var u unix.Utsname
	if unix.Uname(&u) == nil {
		m.os, _, _ = strings.Cut(unix.ByteSliceToString(u.Release[:]), ".")
	}
	return m
}

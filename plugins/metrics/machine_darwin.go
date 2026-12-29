package main

import (
	"strings"

	"golang.org/x/sys/unix"
)

func thisMachine() machine {
	m := machine{chip: "other"}
	version, err := unix.Sysctl("kern.osproductversion")
	if err == nil {
		m.os, _, _ = strings.Cut(version, ".")
	}
	brand, err := unix.Sysctl("machdep.cpu.brand_string")
	if err == nil {
		m.chip = chip(brand)
	}
	return m
}

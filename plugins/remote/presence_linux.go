package main

func newPresence(func(string) string) presence { return fixedPresence(false) }

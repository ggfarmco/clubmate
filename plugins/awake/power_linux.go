package main

import "errors"

var errPower = errors.New("power controls are unavailable on Linux")

func assertIOKit([]string) (assertion, error) { return nil, errPower }
func setClamshellIOKit(bool) error            { return errPower }
func watchPower(func())                       {}
func readPower() power                        { return power{} }
func pidAlive(int) bool                       { return false }

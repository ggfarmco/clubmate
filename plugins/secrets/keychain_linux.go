package main

import (
	"errors"
	"syscall"
	"time"
)

var errUnsigned = errors.New("signing keys unavailable on Linux")

func newKeyStore(valueStore) valueStore          { return noStore{err: errUnsigned} }
func birthTime(syscall.Stat_t) (time.Time, bool) { return time.Time{}, false }

package main

import (
	"syscall"
	"time"
)

func birthTime(st syscall.Stat_t) (time.Time, bool) { return time.Unix(st.Birthtimespec.Unix()), true }

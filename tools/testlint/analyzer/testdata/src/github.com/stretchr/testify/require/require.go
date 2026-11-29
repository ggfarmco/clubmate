package require

import "time"

type TestingT interface{}

func Eventually(t TestingT, cond func() bool, waitFor, tick time.Duration, msg ...any) {}

func Never(t TestingT, cond func() bool, waitFor, tick time.Duration, msg ...any) {}

func Less(t TestingT, e1, e2 any, msg ...any) {}

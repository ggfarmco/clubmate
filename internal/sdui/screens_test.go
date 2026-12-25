package sdui_test

import (
	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

const (
	screenRoute = "cron.list"
	screenOwner = "cron"
)

var (
	regularEnv = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	listKey    = internalsdui.NewScreenKey(ws, "", screenRoute, nil)
)

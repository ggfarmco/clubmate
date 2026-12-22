package main

import "clubmate/plugins/agents/internal/uistate"

func (a *app) saved() *uistate.Store {
	a.savedOnce.Do(func() { a.savedUI = uistate.New(a.host) })
	return a.savedUI
}

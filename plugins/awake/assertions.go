package main

import "slices"

const (
	assertSystem  = "PreventSystemSleep"
	assertIdle    = "PreventUserIdleSystemSleep"
	assertDisplay = "PreventUserIdleDisplaySleep"
	assertName    = "Clubmate keep awake"

	clamshellSleepSelector = 12
	lowBatteryPercent      = 10
)

type assertion interface {
	Release()
}

type asserter func(types []string) (assertion, error)

type holder struct {
	assert asserter
	types  []string
	held   assertion
}

func (h *holder) want(types []string) error {
	if types == nil {
		h.release()
		return nil
	}
	if h.held != nil && slices.Equal(types, h.types) {
		return nil
	}
	h.release()
	a, err := h.assert(types)
	if err != nil {
		return err
	}
	h.held, h.types = a, types
	return nil
}

func (h *holder) release() {
	if h.held != nil {
		h.held.Release()
	}
	h.held, h.types = nil, nil
}

func (h *holder) on() bool {
	return h.held != nil
}

func assertionTypes(display bool) []string {
	types := []string{assertSystem, assertIdle}
	if display {
		types = append(types, assertDisplay)
	}
	return types
}

package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/sdui"
)

const (
	closeAfterKey  = "close.after"
	closeAfterID   = "close-after"
	closeNever     = "never"
	closeAfterHint = "How long a finished session stays open before Clubmate closes it. Never keeps it open; a child is still closed once its branch is merged."
)

var closeAfterChoices = []advisorChoice{
	{value: "15m", label: "15 minutes"},
	{value: "30m", label: "30 minutes"},
	{value: "1h", label: "1 hour"},
	{value: "3h", label: "3 hours"},
	{value: "12h", label: "12 hours"},
	{value: "24h", label: "1 day"},
	{value: closeNever, label: "Never"},
}

func envCloseAfter() time.Duration {
	return max(envDelay(closeAfterEnv, closeAfterDefault), 0)
}

func closeAfterDuration(value string) (time.Duration, bool) {
	if !slices.ContainsFunc(closeAfterChoices, func(c advisorChoice) bool { return c.value == value }) && value != envCloseAfter().String() {
		return 0, false
	}
	if value == closeNever {
		return 0, true
	}
	d, err := time.ParseDuration(value)
	return max(d, 0), err == nil
}

func (a *app) loadCloseAfter(ctx context.Context) {
	after := envCloseAfter()
	var value string
	found, err := a.host.StorageGet(ctx, closeAfterKey, &value)
	if err != nil {
		logError("read the close after setting", err)
	}
	if d, ok := closeAfterDuration(value); err == nil && found && ok {
		after = d
	}
	a.closeAfter.Store(int64(after))
}

func (a *app) setCloseAfter(ctx context.Context, value string) error {
	after, ok := closeAfterDuration(value)
	if !ok {
		return fmt.Errorf("%w: %s=%s", errUnknownValue, closeAfterID, value)
	}
	if err := a.host.StorageSet(ctx, closeAfterKey, value); err != nil {
		return err
	}
	a.closeAfter.Store(int64(after))
	a.refreshSettings(ctx)
	return nil
}

func (a *app) closeAfterOptions() ([]sdui.Option, string) {
	after := time.Duration(a.closeAfter.Load())
	options := make([]sdui.Option, 0, len(closeAfterChoices)+1)
	value := ""
	for _, c := range closeAfterChoices {
		options = append(options, sdui.Option{Value: c.value, Label: c.label})
		if d, _ := closeAfterDuration(c.value); d == after {
			value = c.value
		}
	}
	if value == "" {
		value = after.String()
		options = append(options, sdui.Option{Value: value, Label: value})
	}
	return options, value
}

func (a *app) closeTick() time.Duration {
	if after := time.Duration(a.closeAfter.Load()); after > 0 {
		return max(min(suspendTick, after/2), time.Millisecond)
	}
	return suspendTick
}

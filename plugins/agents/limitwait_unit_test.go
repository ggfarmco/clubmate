package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/limits"
)

func TestLimitResetTime(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 15, 20, 0, 0, 0, time.UTC)
	full := limits.State{Windows: map[string]limits.Window{limits.FiveHour: {Used: 100, ResetsAt: now.Add(time.Hour).Unix()}, limits.SevenDay: {Used: 40, ResetsAt: now.Add(48 * time.Hour).Unix()}}}
	local := now.In(time.Local)
	codex := "You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again "
	tests := []struct {
		name  string
		title string
		usage limits.State
		want  time.Time
	}{
		{"date and zone", "You've hit your weekly limit · resets Nov 16 at 11am (Europe/Paris)", full, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)},
		{"time later today", "You've hit your session limit · resets 9pm (UTC)", full, time.Date(2026, 11, 15, 21, 0, 0, 0, time.UTC)},
		{"time passed today is tomorrow", "You've hit your session limit · resets 3:30pm (UTC)", full, time.Date(2026, 11, 16, 15, 30, 0, 0, time.UTC)},
		{"date past this year is next year", "You've reached your weekly limit · resets Jan 2 at 1am (UTC)", full, time.Date(2027, 1, 2, 1, 0, 0, 0, time.UTC)},
		{"no time in the text uses the full window", "You've hit your limit", full, now.Add(time.Hour)},
		{"no time and no full window", "You've hit your limit", limits.State{}, time.Time{}},
		{"codex time is today, also when it just passed", codex + "at 12:01 AM.", limits.State{}, time.Date(local.Year(), local.Month(), local.Day(), 0, 1, 0, 0, time.Local)},
		{"codex date", codex + "at Dec 24th, 2026 3:43 PM.", full, time.Date(2026, 12, 24, 15, 43, 0, 0, time.Local)},
		{"codex without a time", codex + "later.", limits.State{}, time.Time{}},
		{"credits never reset", "You're out of usage credits", full, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := limitReset(turnFailure{kind: failureQuota, title: tt.title}, tt.usage, now)
			assert.Equal(t, !tt.want.IsZero(), ok)
			assert.True(t, tt.want.Equal(got), "got %s", got)
		})
	}
}

func TestCodexUsageLimitIsAQuotaFailure(t *testing.T) {
	t.Parallel()
	const text = "You’ve hit your usage limit. Try again at 10:57 PM."
	tests := []struct {
		name string
		data string
		want string
	}{
		{"usage limit", `{"message":"` + text + `","codexErrorInfo":"usageLimitExceeded"}`, text},
		{"usage limit without a text", `{"codexErrorInfo":"usageLimitExceeded"}`, codexLimitTitle},
		{"another error", `{"message":"stream lost","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":502}}}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, ok := classifyFailure(&acp.Error{Code: acp.CodeInternal, Message: "Internal error", Data: json.RawMessage(tt.data)})
			assert.Equal(t, tt.want != "", ok)
			assert.Equal(t, tt.want, f.title)
			assert.Equal(t, ok, f.kind == failureQuota)
		})
	}
}

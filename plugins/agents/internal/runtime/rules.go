package runtime

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

const (
	retryFirst = time.Minute
	retryMax   = 10 * time.Minute
	provedFor  = time.Hour

	modelUnknown = 404
)

type Login struct {
	In    bool
	Known bool
	Key   string
}

type Session struct {
	Asked      bool
	SignIn     bool
	AuthWait   bool
	Failed     bool
	Running    bool
	TurnFailed bool
	Night      bool
	Closed     bool
}

type schedule struct {
	key   string
	next  time.Time
	delay time.Duration
}

func ParseLogin(out []byte) Login {
	var status struct {
		LoggedIn *bool  `json:"loggedIn"`
		Expires  string `json:"loginExpiresAt"`
		Email    string `json:"email"`
		Org      string `json:"orgId"`
	}
	if json.Unmarshal(out, &status) != nil || status.LoggedIn == nil {
		return Login{}
	}
	if !*status.LoggedIn {
		return Login{Known: true}
	}
	return Login{In: true, Known: true, Key: strings.Join([]string{status.Expires, status.Email, status.Org}, "|")}
}

func Proves(out []byte, limits []string) bool {
	var reply struct {
		IsError *bool  `json:"is_error"`
		Status  int    `json:"api_error_status"`
		Result  string `json:"result"`
	}
	if json.Unmarshal(out, &reply) != nil || reply.IsError == nil {
		return false
	}
	return !*reply.IsError || reply.Status == modelUnknown ||
		slices.ContainsFunc(limits, func(p string) bool { return strings.HasPrefix(reply.Result, p) })
}

func TurnProves(prompt string) bool {
	words := strings.Fields(prompt)
	return len(words) == 0 || !strings.HasPrefix(words[0], "/") || strings.Count(words[0], "/") > 1
}

func Waits(s Session) bool {
	return !s.Closed && (s.Asked || s.SignIn || s.AuthWait && (s.Failed || s.Running))
}

func Resumes(s Session) bool {
	return Waits(s) && s.Failed && !s.Night && (s.AuthWait || !s.TurnFailed)
}

func (s schedule) due(key string, now time.Time) bool {
	return key != s.key || !now.Before(s.next)
}

func (s schedule) after(key string, proved bool, now time.Time) schedule {
	if proved {
		return schedule{key: key, next: now.Add(provedFor)}
	}
	delay := retryFirst
	if key == s.key && s.delay > 0 {
		delay = min(s.delay*2, retryMax)
	}
	return schedule{key: key, next: now.Add(delay), delay: delay}
}

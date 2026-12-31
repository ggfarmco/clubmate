package agentsapi

import (
	"strconv"
	"time"
)

const (
	QuotaOK          = "ok"
	QuotaSignedOut   = "signedOut"
	QuotaUnavailable = "unavailable"
	QuotaNone        = "none"

	WindowWarning  = "allowed_warning"
	WindowRejected = "rejected"

	LevelExhausted = "exhausted"
	LevelWarning   = "warning"

	// WarnFrom is the percentage from which a window is worth a look when the provider says nothing about it.
	WarnFrom = 75

	FiveHours = 5 * 60
	SevenDays = 7 * dayMinutes

	dayMinutes = 24 * 60
)

// Usage is what agents.usage and its topic say about each provider. Only the owner and the plugins get it.
type Usage struct {
	Quotas []Quota `json:"quotas"`
	// Worst is the window to call out. It is nil when no use is known.
	Worst *WorstWindow `json:"worst,omitempty"`
	// Accounts maps a provider to the AccountID that it is signed in to now.
	Accounts map[string]string `json:"accounts"`
}

type WorstWindow struct {
	Quota    string `json:"quota"`
	Provider string `json:"provider"`
	Name     string `json:"name,omitempty"`
	Window
}

// Quota is what one account of a provider has used. Limit is another thing: the refusal that stopped a model.
type Quota struct {
	// ID is the hash of the provider, the account and the provider's own id of the limit.
	ID       string `json:"id"`
	Provider string `json:"provider"`
	// AccountID is the hash of the provider and the account, never a name or an address.
	AccountID string `json:"accountId,omitempty"`
	// Email names the account to the owner. It is empty when the provider does not tell it.
	Email   string    `json:"email,omitempty"`
	Name    string    `json:"name,omitempty"`
	Plan    string    `json:"plan,omitempty"`
	Windows []Window  `json:"windows,omitempty"`
	SeenAt  time.Time `json:"seenAt,omitzero"`
	State   string    `json:"state"`
	// ByTurn says that the numbers come only with the turns: nobody can ask for them.
	ByTurn bool `json:"byTurn,omitempty"`
}

type Window struct {
	Minutes int    `json:"minutes"`
	Label   string `json:"label"`
	// Used is a percentage. It is nil when it is not known, which is not 0.
	Used     *int      `json:"used,omitempty"`
	ResetsAt time.Time `json:"resetsAt,omitzero"`
	Status   string    `json:"status,omitempty"`
	// Level is what Near says. It is empty while the use is below WarnFrom.
	Level string `json:"level,omitempty"`
}

// Near says how near its end the window is.
func (w Window) Near() string {
	switch {
	case w.Status == WindowRejected, w.Used != nil && *w.Used >= 100:
		return LevelExhausted
	case w.Status == WindowWarning, w.Used != nil && *w.Used >= WarnFrom:
		return LevelWarning
	}
	return ""
}

// WindowLabel names a window by its length alone: 5h, 7d, 90m.
func WindowLabel(minutes int) string {
	switch {
	case minutes <= 0:
		return ""
	case minutes%dayMinutes == 0:
		return strconv.Itoa(minutes/dayMinutes) + "d"
	case minutes%60 == 0:
		return strconv.Itoa(minutes/60) + "h"
	}
	return strconv.Itoa(minutes) + "m"
}

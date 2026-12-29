package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/tunnel"
)

const codeBytes = 16

var codeEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

type pairing struct {
	now func() time.Time

	mu   sync.Mutex
	last invitation
}

type pairResult struct {
	Link      string `json:"link"`
	Code      string `json:"code"`
	ExpiresAt string `json:"expiresAt"`
	Relay     bool   `json:"relay"`
}

func newCode() string {
	raw := make([]byte, codeBytes)
	_, _ = rand.Read(raw)
	return codeEncoding.EncodeToString(raw)
}

func newPairing(now func() time.Time) *pairing {
	return &pairing{now: now}
}

// issue makes the only live invitation. It does not touch the count of wrong attempts.
// Round drops the monotonic clock, which stands still while the computer sleeps.
func (p *pairing) issue(replaces bool) (code, ticket string, expires time.Time) {
	code = newCode()
	ticket = newSecret(ticketPrefix)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last = invitation{id: rand.Text(), hash: sha256.Sum256([]byte(code)), ticket: hashToken(ticket), expires: p.now().Round(0).Add(tunnel.InvitationLifetime), replaces: replaces}
	return code, ticket, p.last.expires
}

func (p *pairing) ticket() tunnelrelay.Ticket {
	p.mu.Lock()
	defer p.mu.Unlock()
	return tunnelrelay.Ticket{Hash: p.last.ticket, Exp: p.last.expires.Unix()}
}

func (p *pairing) liveTicket() (tunnelrelay.Ticket, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return tunnelrelay.Ticket{Hash: p.last.ticket, Exp: p.last.expires.Unix()}, p.last.live(p.now())
}

func (p *pairing) cancel() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last.cancelled = true
}

// try lets one caller through for one invitation. It is spent then, whatever comes after.
func (p *pairing) try(code string, paired, guest, replace bool) (id, result string) {
	sum := sha256.Sum256([]byte(strings.ToUpper(code)))
	p.mu.Lock()
	defer p.mu.Unlock()
	result = p.last.answer(sum, p.now(), paired, guest, replace)
	if result == pairOK {
		p.last.used = true
	}
	return p.last.id, result
}

type linkRelay struct {
	URL    string
	KID    string
	Ticket string
}

const (
	linkPair   = "pair"
	linkInvite = "invite"
)

// pairLink makes the link of an own device, or with linkInvite the one of a person. Both carry the key of this computer.
func pairLink(kind, code string, hosts []string, port int, c computer, expires time.Time, key string, relay *linkRelay) string {
	var b strings.Builder
	b.WriteString("clubmate://" + kind + "?v=" + strconv.Itoa(tunnel.InvitationVersion) + "&c=" + code)
	for _, h := range hosts {
		b.WriteString("&h=" + queryEscape(h))
	}
	b.WriteString("&p=" + strconv.Itoa(port) + "&id=" + queryEscape(c.ID) + "&n=" + queryEscape(c.Name) + "&e=" + strconv.FormatInt(expires.Unix(), 10) + "&k=" + queryEscape(key))
	if relay != nil {
		b.WriteString("&r=" + queryEscape(relay.URL) + "&kid=" + queryEscape(relay.KID) + "&pt=" + queryEscape(relay.Ticket))
	}
	return b.String()
}

func queryEscape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

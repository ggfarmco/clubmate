package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"clubmate/pkg/metrics"
	"clubmate/plugins/internal/relayaddr"
)

const (
	sendAfter  = time.Hour
	sendEvery  = time.Hour
	sendDays   = 30
	maxReply   = 4 << 10
	previewID  = "example"
	metricsURL = "/v1/metrics/" + metrics.KindSpeed + "/"
)

var (
	errNoDay    = errors.New("no measured day yet")
	errNoAnswer = errors.New("the relay did not answer")
)

type previewArgs struct {
	Day string `json:"day"`
}

type previewState struct {
	Document string `json:"document"`
}

type outgoing struct {
	day  string
	body []byte
	hash string
}

type machine struct {
	os   string
	chip string
}

func (a *app) runSharing(ctx context.Context) error {
	err := a.sendRound(ctx)
	a.refreshPreview()
	a.changed()
	return err
}

func (a *app) sendRound(ctx context.Context) error {
	a.sendMu.Lock()
	defer a.sendMu.Unlock()
	s := a.sharing()
	if s.consent == nil || s.paused || !a.sends() || a.now().Before(s.next) {
		return nil
	}
	base, err := relayaddr.Base()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.ctx, cancel)()
	a.nextRound(a.now().Add(sendEvery))
	days, err := a.outgoing(s.consent)
	if err != nil {
		return err
	}
	days = slices.DeleteFunc(days, func(d outgoing) bool {
		return s.sent[d.day] == d.hash || s.reject[d.day] == a.build.version
	})
	defer func() { a.setWaiting(len(days)) }()
	for len(days) > 0 {
		if err := a.sendDay(ctx, base, days[0]); err != nil {
			return fmt.Errorf("send the speed day %s: %w", days[0].day, err)
		}
		days = days[1:]
	}
	return nil
}

func (a *app) sendDay(ctx context.Context, base string, d outgoing) error {
	status, wrote, err := a.put(ctx, base+metricsURL+d.day, d.body)
	switch {
	case err != nil:
		return errors.Join(err, a.noteFailure(d.day, wrote, false))
	case status/100 == 2:
		return a.noteSent(d)
	case status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge:
		return a.noteReject(d.day)
	}
	return errors.Join(fmt.Errorf("the relay answered %d", status), a.noteFailure(d.day, false, true))
}

func (a *app) put(ctx context.Context, target string, body []byte) (status int, wrote bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }})
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(body))
	if err != nil {
		return 0, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return 0, sent.Load(), errors.Join(errNoAnswer, ctx.Err())
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxReply))
	return res.StatusCode, true, nil
}

func (a *app) noteSent(d outgoing) error {
	s := a.sharing()
	sent := recent(s.sent, d.day, d.hash, a.now())
	last := s.last
	last.Day, last.At, last.Upto = max(d.day, last.Day), a.now().UTC(), max(d.day, last.Upto)
	last.FailedSince, last.Answered = time.Time{}, false
	if err := errors.Join(a.set(a.bg, lastKey, last), a.set(a.bg, sentKey, sent)); err != nil {
		return fmt.Errorf("remember the sent day: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.share.sent, a.share.last = sent, last
	return nil
}

func (a *app) noteReject(day string) error {
	reject := recent(a.sharing().reject, day, a.build.version, a.now())
	if err := a.set(a.bg, rejectKey, reject); err != nil {
		return fmt.Errorf("remember the refused day: %w", err)
	}
	logError("send the speed day "+day, errors.New("the relay refused it; Clubmate tries again after an update"))
	a.mu.Lock()
	defer a.mu.Unlock()
	a.share.reject = reject
	return nil
}

func (a *app) noteFailure(day string, maybeStored, answered bool) error {
	s := a.sharing()
	last := s.last
	if maybeStored {
		last.Upto = max(day, last.Upto)
	}
	if last.FailedSince.IsZero() && s.consent != nil && !s.paused {
		last.FailedSince = a.now().UTC()
	}
	last.Answered = answered
	if last == s.last {
		return nil
	}
	if err := a.set(a.bg, lastKey, last); err != nil {
		return fmt.Errorf("remember the failed send: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.share.last = last
	return nil
}

func (a *app) nextRound(at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.share.next = at
}

func (a *app) setWaiting(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.share.consent != nil {
		a.share.waiting = n
	}
}

func (a *app) outgoing(c *consent) ([]outgoing, error) {
	first := max(c.SinceDay, a.now().UTC().AddDate(0, 0, -sendDays).Format(metrics.DayFormat))
	files, err := readDays(a.dir, first, dayBefore(a.now().UTC().Add(-sendAfter).Format(metrics.DayFormat)))
	if err != nil {
		return nil, fmt.Errorf("read the measured days: %w", err)
	}
	var out []outgoing
	for _, file := range files {
		doc, unknown := metrics.NewDocument(c.ID, a.machine.os, a.machine.chip, file)
		if len(unknown) > 0 {
			logError("prepare the speed day "+file.Day, fmt.Errorf("left out %d unknown names", len(unknown)))
		}
		if len(doc.Rows) == 0 {
			continue
		}
		body, err := doc.Encode()
		if err != nil {
			return nil, err
		}
		doc.OS, doc.Chip = "", ""
		measured, err := doc.Encode()
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(measured)
		out = append(out, outgoing{day: file.Day, body: body, hash: hex.EncodeToString(sum[:])})
	}
	return out, nil
}

func (a *app) preview(args previewArgs) (string, error) {
	c := &consent{ID: previewID}
	if s := a.sharing(); s.consent != nil {
		c.ID = s.consent.ID
	}
	days, err := a.outgoing(c)
	if err != nil {
		return "", err
	}
	if args.Day != "" {
		days = slices.DeleteFunc(days, func(d outgoing) bool { return d.day != args.Day })
	}
	if len(days) == 0 {
		return "", errNoDay
	}
	return string(days[len(days)-1].body), nil
}

func recent(days map[string]string, day, value string, now time.Time) map[string]string {
	next := maps.Clone(days)
	if next == nil {
		next = map[string]string{}
	}
	oldest := now.UTC().AddDate(0, 0, -sendDays).Format(metrics.DayFormat)
	maps.DeleteFunc(next, func(d, _ string) bool { return d < oldest })
	next[day] = value
	return next
}

func thisMachine() machine {
	m := machine{chip: "other"}
	version, err := unix.Sysctl("kern.osproductversion")
	if err == nil {
		m.os, _, _ = strings.Cut(version, ".")
	}
	brand, err := unix.Sysctl("machdep.cpu.brand_string")
	if err == nil {
		m.chip = chip(brand)
	}
	return m
}

func chip(brand string) string {
	if strings.Contains(brand, "Intel") {
		return "intel"
	}
	name, ok := strings.CutPrefix(brand, "Apple M")
	n := strings.IndexFunc(name+" ", func(r rune) bool { return r < '0' || r > '9' })
	if !ok || n == 0 || n > 2 {
		return "other"
	}
	return "m" + name[:n]
}

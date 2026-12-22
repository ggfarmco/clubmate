package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"clubmate/internal/secretmask"
)

const (
	maskWait     = 10 * time.Second
	maskHold     = 5 * time.Second
	maskLoads    = 8
	maxLine      = 1000
	maxNameShown = 80
)

type maskCache struct {
	mu      sync.Mutex
	values  map[string]maskValue
	misses  map[maskKey]maskMiss
	loading map[maskKey]chan struct{}
	slots   chan struct{}
}

type maskKey struct {
	name string
	gen  int64
	at   time.Time
}

type maskValue struct {
	gen    int64
	at     time.Time
	secret []byte
}

type maskMiss struct {
	until  time.Time
	absent bool
}

func newMaskCache() maskCache {
	return maskCache{values: map[string]maskValue{}, misses: map[maskKey]maskMiss{}, loading: map[maskKey]chan struct{}{}, slots: make(chan struct{}, maskLoads)}
}

func (v maskValue) holds(s Secret) bool { return v.gen == s.Gen && v.at.Equal(s.ValueAt) }

func (s Secret) maskKey() maskKey {
	return maskKey{name: s.Name, gen: s.Gen, at: s.ValueAt.UTC().Round(0)}
}

func (p *plugin) masker(ctx context.Context) (*secretmask.Masker, bool) {
	values, whole := p.maskValues(ctx)
	return secretmask.New(values), whole
}

func (p *plugin) maskValues(ctx context.Context) ([]secretmask.Value, bool) {
	ctx, cancel := context.WithTimeout(ctx, maskWait)
	defer cancel()
	for {
		values, whole, waits := p.knownMasks()
		if len(waits) == 0 {
			return values, whole
		}
		for _, done := range waits {
			select {
			case <-done:
			case <-ctx.Done():
				values, _, _ = p.knownMasks()
				return values, false
			}
		}
	}
}

func (p *plugin) knownMasks() (values []secretmask.Value, whole bool, waits []chan struct{}) {
	secrets, now := p.all(), time.Now()
	p.masks.mu.Lock()
	defer p.masks.mu.Unlock()
	whole = true
	next, misses := map[string]maskValue{}, map[maskKey]maskMiss{}
	for _, s := range secrets {
		if !s.masked() {
			continue
		}
		if v, ok := p.masks.values[s.Name]; ok && v.holds(s) {
			next[s.Name] = v
			values = append(values, secretmask.Value{Name: s.Name, Secret: v.secret})
			continue
		}
		key := s.maskKey()
		if miss, ok := p.masks.misses[key]; ok && now.Before(miss.until) {
			misses[key], whole = miss, whole && miss.absent
			continue
		}
		done, ok := p.masks.loading[key]
		if !ok {
			done = make(chan struct{})
			p.masks.loading[key] = done
			go p.loadMask(s, key, done)
		}
		waits = append(waits, done)
	}
	p.masks.values, p.masks.misses = next, misses
	return values, whole, waits
}

func (p *plugin) loadMask(s Secret, key maskKey, done chan struct{}) {
	defer close(done)
	p.masks.slots <- struct{}{}
	defer func() { <-p.masks.slots }()
	ctx, cancel := context.WithTimeout(p.bg, maskWait)
	defer cancel()
	secret, err := p.loadValue(ctx, s)
	absent := errors.Is(err, errNoValue)
	if !absent {
		logError("read a value for the mask", err)
	}
	p.masks.mu.Lock()
	defer p.masks.mu.Unlock()
	delete(p.masks.loading, key)
	if err != nil {
		p.masks.misses[key] = maskMiss{until: time.Now().Add(maskHold), absent: absent}
		return
	}
	p.masks.values[s.Name] = maskValue{gen: s.Gen, at: s.ValueAt, secret: secret}
}

func (p *plugin) valueOf(ctx context.Context, s Secret) ([]byte, error) {
	p.masks.mu.Lock()
	v, ok := p.masks.values[s.Name]
	p.masks.mu.Unlock()
	if ok && v.holds(s) {
		return v.secret, nil
	}
	return p.loadValue(ctx, s)
}

func (p *plugin) programLine(ctx context.Context, argv []string) (string, hookSeen) {
	m, whole := p.masker(ctx)
	if !whole {
		return clipLine(m.String(argv[0]), maxLine) + " (arguments hidden: the Keychain did not give the values to mask)", hookSeen{hidden: []string{hiddenTarget}}
	}
	seen := hookSeen{target: cleanText(m.String(strings.Join(argv, " ")))}
	for _, arg := range argv {
		seen.argv = append(seen.argv, m.String(arg))
	}
	return clipLine(seen.target, maxLine), seen
}

func clipLine(text string, limit int) string {
	runes := []rune(cleanText(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

func cleanText(text string) string {
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(text, "�") {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp):
			b.WriteString(escapeRune(r))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func escapeRune(r rune) string {
	return strings.Trim(strconv.QuoteRuneToASCII(r), "'")
}

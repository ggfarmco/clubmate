package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

const teamPrefix = "team/"

var errNotConnected = errors.New("this Mac is not connected to this team server: open the link of the server again")

type teamServer struct {
	URL    string    `json:"url"`
	Person string    `json:"person"`
	Name   string    `json:"name"`
	Device string    `json:"device"`
	Host   bool      `json:"host,omitempty"`
	Public []byte    `json:"public,omitempty"`
	Since  time.Time `json:"since,omitzero"`
}

func (t teamServer) title() string { return serverTitle(t.URL) }

func serverTitle(url string) string {
	_, host, _ := strings.Cut(url, "://")
	return host
}

type teams struct {
	h    storage
	keys serverKeys

	mu      sync.Mutex
	clients map[string]*boardClient
	all     []teamServer
	read    bool
	saves   int
}

func newTeams(h storage) *teams {
	return &teams{h: h, keys: openServerKeys(), clients: map[string]*boardClient{}}
}

func teamKey(url string) string {
	return teamPrefix + serverHash(url)
}

func serverHash(url string) string {
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:8])
}

func (t *teams) list(ctx context.Context) ([]teamServer, error) {
	var out []teamServer
	if err := loadEach(ctx, t.h, teamPrefix, func(s teamServer) { out = append(out, s) }); err != nil {
		return nil, fmt.Errorf("team servers: %w", err)
	}
	slices.SortFunc(out, func(x, y teamServer) int { return cmp.Compare(x.URL, y.URL) })
	return out, nil
}

func (t *teams) server(ctx context.Context, url string) (teamServer, error) {
	var out teamServer
	ok, err := t.h.StorageGet(ctx, teamKey(url), &out)
	if err == nil && !ok {
		err = errNotConnected
	}
	return out, err
}

func (t *teams) connect(ctx context.Context, s teamServer, token string) error {
	if err := t.keys.save(ctx, s.URL, []byte(token)); err != nil {
		return err
	}
	t.forget(s.URL)
	err := t.h.StorageSet(ctx, teamKey(s.URL), s)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.read = false
	t.saves++
	return err
}

func (t *teams) known() []teamServer {
	t.mu.Lock()
	all, read, saves := slices.Clone(t.all), t.read, t.saves
	t.mu.Unlock()
	if read {
		return all
	}
	ctx, cancel := context.WithTimeout(context.Background(), needsTimeout)
	defer cancel()
	got, err := t.list(ctx)
	if err != nil {
		logUI("read the team servers", err)
		return all
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.saves == saves {
		t.all, t.read = got, true
	}
	return slices.Clone(got)
}

func (t *teams) keepBoardToken(ctx context.Context, url, board, token string) error {
	defer t.forget(url)
	return t.keys.save(ctx, boardAccount(url, board), []byte(token))
}

func (t *teams) client(ctx context.Context, url, board string) (*boardClient, error) {
	account := boardAccount(url, board)
	t.mu.Lock()
	c := t.clients[account]
	t.mu.Unlock()
	if c != nil {
		return c, nil
	}
	token, err := t.keys.load(ctx, account)
	if errors.Is(err, errNoTeamKey) {
		token, err = t.keys.load(ctx, url)
	}
	if errors.Is(err, errNoTeamKey) {
		return nil, errNotConnected
	}
	if err != nil {
		return nil, err
	}
	if c, err = newBoardClient(url, token); err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if kept := t.clients[account]; kept != nil {
		c.close()
		return kept, nil
	}
	t.clients[account] = c
	return c, nil
}

func (t *teams) forget(url string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for account, c := range t.clients {
		if account == url || strings.HasPrefix(account, url+"#") {
			c.close()
			delete(t.clients, account)
		}
	}
}

func boardAccount(url, board string) string {
	if board == "" {
		return url
	}
	return url + "#" + board
}

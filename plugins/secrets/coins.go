package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	mainnet   = "mainnet"
	testnet   = "testnet"
	coinsWait = 10 * time.Second
	mostCoins = 8 << 20
)

var (
	errCoins = errors.New("Hyperliquid did not answer, so the coin was not looked up and nothing is saved. Try again, or type the number of the asset")

	coinHosts = map[string]string{mainnet: "https://api.hyperliquid.xyz/info", testnet: "https://api.hyperliquid-testnet.xyz/info"}
	coinName  = regexp.MustCompile(`^[A-Za-z0-9@._:/-]{1,40}$`)
)

type coinBook struct {
	perps []string
	spots map[int]coin
}

type perpMeta struct {
	Universe []struct {
		Name string `json:"name"`
	} `json:"universe"`
}

type spotMeta struct {
	Tokens []struct {
		Name  string `json:"name"`
		Index int    `json:"index"`
	} `json:"tokens"`
	Universe []struct {
		Name   string `json:"name"`
		Tokens []int  `json:"tokens"`
		Index  int    `json:"index"`
	} `json:"universe"`
}

func (p *plugin) findCoins(ctx context.Context, typed []string, known map[string]coin) (ids []string, found map[string]coin, err error) {
	ctx, cancel := context.WithTimeout(ctx, coinsWait)
	defer cancel()
	books := map[string]coinBook{}
	found = map[string]coin{}
	for _, text := range typed {
		if text == anyValue {
			ids = append(ids, text)
			continue
		}
		network, name, ok := strings.Cut(text, ":")
		if !ok || coinHosts[network] == "" {
			network, name = mainnet, text
		}
		id, c, ok := storedCoin(known, network, name)
		if !ok {
			if _, read := books[network]; !read {
				book, err := p.coins(ctx, network)
				if err != nil {
					logError("look up the coins of Hyperliquid", err)
					if n, isNumber := assetNumber(name); isNumber && n < firstSpot {
						ids = append(ids, network+":"+strconv.Itoa(n))
						continue
					}
					return nil, nil, errCoins
				}
				books[network] = book
			}
			if id, c, err = books[network].find(network, name); err != nil {
				return nil, nil, err
			}
		}
		ids = append(ids, id)
		if c.Name != "" {
			found[id] = c
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), found, nil
}

func storedCoin(known map[string]coin, network, name string) (string, coin, bool) {
	for id, c := range known {
		if id == network+":"+name || strings.HasPrefix(id, network+":") && c.Name == name {
			return id, c, true
		}
	}
	return "", coin{}, false
}

func (b coinBook) find(network, name string) (string, coin, error) {
	all := map[int]coin{}
	for i, perp := range b.perps {
		all[i] = coin{Name: perp, Quote: quoteUSDC}
	}
	for i, c := range b.spots {
		all[firstSpot+i] = c
	}
	var hits []int
	n, isNumber := assetNumber(name)
	for i, c := range all {
		if isNumber && i == n || !isNumber && strings.EqualFold(c.Name, name) {
			hits = append(hits, i)
		}
	}
	if exact := slices.DeleteFunc(slices.Clone(hits), func(i int) bool { return all[i].Name != name }); len(exact) == 1 {
		hits = exact
	}
	switch len(hits) {
	case 0:
		return "", coin{}, fmt.Errorf("Hyperliquid has no coin %s", clipLine(strconv.Quote(name), maxNameShown))
	case 1:
		return network + ":" + strconv.Itoa(hits[0]), all[hits[0]], nil
	}
	return "", coin{}, fmt.Errorf("Hyperliquid has %d coins %s: type the number of the asset", len(hits), name)
}

func assetNumber(text string) (int, bool) {
	n, err := strconv.Atoi(text)
	return n, err == nil && n >= 0
}

func (p *plugin) readCoins(ctx context.Context, network string) (coinBook, error) {
	var perps perpMeta
	var spots spotMeta
	if err := errors.Join(p.readInfo(ctx, network, "meta", &perps), p.readInfo(ctx, network, "spotMeta", &spots)); err != nil {
		return coinBook{}, err
	}
	book := coinBook{spots: map[int]coin{}}
	for _, u := range perps.Universe {
		book.perps = append(book.perps, cleanCoin(u.Name))
	}
	names := map[int]string{}
	for _, t := range spots.Tokens {
		names[t.Index] = t.Name
	}
	for _, u := range spots.Universe {
		if len(u.Tokens) == 2 {
			quote := cleanCoin(names[u.Tokens[1]])
			if (quote == quoteUSDC) != (u.Tokens[1] == 0) {
				quote = ""
			}
			book.spots[u.Index] = coin{Name: cleanCoin(names[u.Tokens[0]] + "/" + quote), Quote: quote}
		}
	}
	return book, nil
}

func (p *plugin) readInfo(ctx context.Context, network, kind string, out any) error {
	body, err := json.Marshal(map[string]string{"type": kind})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, coinHosts[network], bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := p.transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", kind, res.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, mostCoins+1))
	if err != nil {
		return err
	}
	if len(raw) > mostCoins {
		return fmt.Errorf("%s: the answer is too long", kind)
	}
	return json.Unmarshal(raw, out)
}

func cleanCoin(name string) string {
	if !coinName.MatchString(name) {
		return ""
	}
	return name
}

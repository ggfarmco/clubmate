package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	chatRoute = "live.talk"
	pageRoute = "live.page"
	tail      = 20
)

type chat struct {
	mu     sync.Mutex
	ids    []string
	text   map[string]string
	next   int
	broken bool
	busy   bool
}

func main() {
	c := &chat{text: map[string]string{}}
	c.grow(100)
	pluginsdk.Main(pluginsdk.Plugin{Init: func(_ context.Context, h *pluginsdk.Host) error {
		h.Rows(chatRoute, c.rows)
		h.Blob(chatRoute, func(_ context.Context, _ pluginsdk.ScreenRequest, ref string) (pluginsdk.Blob, error) {
			if ref != "blob:self" {
				return pluginsdk.Blob{}, pluginsdk.ErrGone
			}
			return pluginsdk.Blob{Path: os.Args[0]}, nil
		})
		for name, act := range map[string]func(string) (changed, gone []string){"add": c.add, "edit": c.edit, "drop": c.drop, "break": c.spoil, "secret": c.edit, "finish": c.finish} {
			h.On(chatRoute, name, func(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
				var value string
				if err := json.Unmarshal(e.Value, &value); err != nil {
					return sdui.Result{}, err
				}
				changed, gone := act(value)
				h.RowsChanged(ctx, e.WorkspaceID, chatRoute, nil, "chat", changed, gone)
				return sdui.Result{}, nil
			})
		}
		h.On(chatRoute, "die", func(context.Context, pluginsdk.UIEvent) (sdui.Result, error) {
			os.Exit(3)
			return sdui.Result{}, nil
		})
		h.Route(pageRoute, page)
		h.Route(chatRoute, c.screen)
		return nil
	}})
}

func page(_ context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	size, err := strconv.Atoi(r.Params["size"])
	if err != nil {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	return sdui.Screen{Tree: sdui.Text(strings.Repeat("p", size))}, nil
}

func (c *chat) grow(n int) {
	for range n {
		id := "m" + strconv.Itoa(c.next)
		c.next++
		c.ids, c.text[id] = append(c.ids, id), "text of "+id
	}
}

func (c *chat) add(count string) (changed, gone []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, _ := strconv.Atoi(count)
	c.grow(max(n, 1))
	return nil, nil
}

func (c *chat) edit(id string) (changed, gone []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text[id] += " and more"
	return []string{id}, nil
}

func (c *chat) drop(id string) (changed, gone []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ids = slices.DeleteFunc(c.ids, func(o string) bool { return o == id })
	return nil, []string{id}
}

func (c *chat) finish(id string) (changed, gone []string) {
	changed, gone = c.drop(id)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.busy = true
	return changed, gone
}

func (c *chat) spoil(string) (changed, gone []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.broken = !c.broken
	return nil, nil
}

func (c *chat) row(id string) sdui.Node {
	n := sdui.Message("agent", c.text[id], nil)
	n.ID = id
	n.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: "edit"}, sdui.OnMenu: {Do: sdui.DoEvent, Action: "finish"}}
	return n
}

func (c *chat) screen(context.Context, pluginsdk.ScreenRequest) (sdui.Screen, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy {
		c.busy = false
		return sdui.Screen{}, errors.New("the store is busy")
	}
	from := max(0, len(c.ids)-tail)
	log := sdui.Transcript("chat")
	for _, id := range c.ids[from:] {
		log.Children = append(log.Children, c.row(id))
	}
	if from > 0 {
		log.Props = map[string]any{sdui.PropAbove: c.ids[from-1]}
	}
	bar := sdui.Text("tools")
	bar.ID, bar.On = "bar", map[string]sdui.Action{}
	for i, name := range []string{"add", "drop", "break", "die"} {
		bar.On[[]string{sdui.OnTap, sdui.OnMenu, sdui.OnSort, sdui.OnDrop}[i]] = sdui.Action{Do: sdui.DoEvent, Action: name}
	}
	if c.broken {
		bar.On[sdui.OnTap] = sdui.Action{Do: sdui.DoPush, Route: "no.such.screen"}
	}
	hidden := sdui.Text("only for the admin")
	hidden.ID, hidden.Right, hidden.On = "hidden", "admin", map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: "secret"}}
	root := sdui.VStack(bar, hidden, log)
	root.ID = "root"
	return sdui.Screen{Tree: root, Meta: sdui.ScreenMeta{Title: fmt.Sprintf("%d rows", len(c.ids))}}, nil
}

func (c *chat) rows(_ context.Context, r pluginsdk.RowsRequest) (pluginsdk.Rows, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out pluginsdk.Rows
	take := func(ids []string) {
		for _, id := range ids {
			out.Rows = append(out.Rows, c.row(id))
		}
	}
	switch {
	case len(r.IDs) > 0:
		take(slices.DeleteFunc(slices.Clone(r.IDs), func(id string) bool { return !slices.Contains(c.ids, id) }))
	case r.Before != "":
		if hi := slices.Index(c.ids, r.Before); hi >= 0 {
			lo := max(0, hi-r.Count)
			take(c.ids[lo:hi])
			out.Start = lo == 0
		}
	default:
		if lo := slices.Index(c.ids, r.After) + 1; lo > 0 {
			hi := min(len(c.ids), lo+r.Count)
			take(c.ids[lo:hi])
			out.End = hi == len(c.ids)
		}
	}
	return out, nil
}

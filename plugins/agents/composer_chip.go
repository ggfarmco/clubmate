package main

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
)

const (
	sectionModel  = "Model and effort"
	sectionFinish = "Finish"
	firstHint     = " · / commands, @ files"
	offWord       = " off"
)

var finishChipWords = map[string]string{finishAsk: "Ask when done", finishMerge: "Merge to main"}

type sessionDefaults struct {
	Mode    string
	Configs map[string]string
	Finish  string
}

func (a *app) defaultsOf(ctx context.Context, v transcriptView) sessionDefaults {
	wt, ag := v.Session.Worktree, v.Session.Agent
	d := sessionDefaults{Mode: a.storedDefault(ctx, modeStorageKey(ag, wt)), Configs: map[string]string{}, Finish: a.storedDefault(ctx, finishKey)}
	for _, o := range v.Configs {
		if pickable(o) {
			d.Configs[o.ID] = a.storedDefault(ctx, configStorageKey(ag, o.ID, wt))
		}
	}
	return d
}

type defaultCache struct {
	mu     sync.Mutex
	values map[string]string
}

func (c *defaultCache) get(key string, read func() (string, error)) string {
	c.mu.Lock()
	value, ok := c.values[key]
	c.mu.Unlock()
	if ok {
		return value
	}
	value, err := read()
	if err != nil {
		return ""
	}
	c.set(key, value)
	return value
}

func (c *defaultCache) set(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.values == nil {
		c.values = map[string]string{}
	}
	c.values[key] = value
}

func (a *app) storedDefault(ctx context.Context, key string) string {
	return a.defaults.get(key, func() (string, error) {
		var value string
		found, err := a.host.StorageGet(ctx, key, &value)
		if err != nil || !found {
			return "", err
		}
		return value, nil
	})
}

func (a *app) storeDefault(ctx context.Context, key, value string) error {
	if err := a.host.StorageSet(ctx, key, value); err != nil {
		return err
	}
	a.defaults.set(key, value)
	return nil
}

func composerChip(sc screen) []sdui.ComposerChipPart {
	v := sc.View
	rec := v.Session
	d := sc.Defaults
	head := sdui.ComposerChipPart{Text: agentLabel(rec.Agent)}
	if !rec.isAside() && rec.Mode != "" {
		head.Text += " " + modeWord(rec.Agent, rec.Mode, v.Modes)
		head.NonDefault = d.Mode != "" && d.Mode != rec.Mode
	}
	out := []sdui.ComposerChipPart{head}
	for _, o := range v.Configs {
		if !pickable(o) {
			continue
		}
		cur := o.Current()
		if o.Type == acp.ConfigBoolean {
			differs := d.Configs[o.ID] != "" && d.Configs[o.ID] != cur
			switch {
			case cur == "true":
				out = append(out, sdui.ComposerChipPart{Text: o.Name, NonDefault: differs})
			case differs:
				out = append(out, sdui.ComposerChipPart{Text: o.Name + offWord, NonDefault: true})
			}
			continue
		}
		label := cur
		if c, ok := o.Choice(cur); ok {
			label = cmp.Or(c.Name, c.Value)
		}
		if label == "" {
			continue
		}
		out = append(out, sdui.ComposerChipPart{Text: label, NonDefault: d.Configs[o.ID] != "" && d.Configs[o.ID] != cur})
	}
	if finishes(rec) {
		finish := cmp.Or(rec.Finish, finishAsk)
		out = append(out, sdui.ComposerChipPart{Text: finishChipWords[finish], NonDefault: finish != cmp.Or(d.Finish, finishAsk)})
	}
	return out
}

func finishes(rec record) bool {
	return agent.Can(agentOf(rec)).Finish && rec.ParentSession == ""
}

func messaged(sc screen) bool {
	return sc.Sending != nil || slices.ContainsFunc(sc.View.Entries, func(en *entry) bool { return en.Kind == entryUser })
}

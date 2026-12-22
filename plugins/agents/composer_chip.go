package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
)

const (
	firstHint    = " · / commands, @ files"
	offWord      = " off"
	moreWord     = "⋯"
	agentTitle   = "Agent"
	agentHelp    = "Chosen when the session started. Another agent: + ⌄ › New session with (⌃⌘N)"
	modeTitle    = "Mode"
	modeHelp     = "How much the agent may do without asking you"
	modelTitle   = "Model and effort"
	modelHelp    = "As %s reported them in this session."
	optionsTitle = " options"
	finishTitle  = "Finish"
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
	label := agentLabel(rec.Agent)
	out := []sdui.ComposerChipPart{{Text: label, Title: agentTitle, Help: agentHelp}}
	switch {
	case rec.discusses():
		out = append(out, sdui.ComposerChipPart{Text: discussWord, Title: discussTitle, Help: fmt.Sprintf(discussHelp, rec.Discuss.Task)})
	case !rec.isAside() && rec.Mode != "":
		out = append(out, sdui.ComposerChipPart{Text: modeWord(rec.Agent, rec.Mode, v.Modes), Title: modeTitle, Menu: sdui.ChipMenuMode, Help: modeHelp, NonDefault: d.Mode != "" && d.Mode != rec.Mode})
	}
	var model, words []string
	modelOff, others := false, false
	for _, o := range v.Configs {
		if !pickable(o) {
			continue
		}
		cur := o.Current()
		stored := d.Configs[o.ID]
		if menuOf(o) == sdui.ChipMenuModel {
			if word := choiceWord(o, cur); word != "" {
				model = append(model, word)
				modelOff = modelOff || stored != "" && stored != cur
			}
			continue
		}
		others = true
		if word := setWord(o, cur, stored); word != "" {
			words = append(words, word)
		}
	}
	if len(model) > 0 {
		out = append(out, sdui.ComposerChipPart{Text: strings.Join(model, " · "), Title: modelTitle, Menu: sdui.ChipMenuModel, Help: fmt.Sprintf(modelHelp, label), NonDefault: modelOff})
	}
	if (others || advisorIn(rec) == sdui.ChipMenuOptions) && optionsMenu(sc) == sdui.ChipMenuOptions {
		part := sdui.ComposerChipPart{Text: moreWord, Title: label + optionsTitle, Menu: sdui.ChipMenuOptions, Help: label + optionsTitle}
		if len(words) > 0 {
			part.Text, part.NonDefault = strings.Join(words, " · "), true
		}
		out = append(out, part)
	}
	if finishes(rec) {
		finish := cmp.Or(rec.Finish, finishAsk)
		out = append(out, sdui.ComposerChipPart{Text: finishChipWords[finish], Title: finishTitle, Menu: sdui.ChipMenuFinish, Help: finishHelp, NonDefault: finish != cmp.Or(d.Finish, finishAsk)})
	}
	return out
}

func menuOf(o acp.SessionConfigOption) string {
	if o.Category == acp.CategoryModel || o.Category == acp.CategoryThoughtLevel {
		return sdui.ChipMenuModel
	}
	return sdui.ChipMenuOptions
}

func optionsMenu(sc screen) string {
	if !finishes(sc.View.Session) {
		return sdui.ChipMenuOptions
	}
	for _, o := range sc.View.Configs {
		if pickable(o) && menuOf(o) == sdui.ChipMenuOptions && setWord(o, o.Current(), sc.Defaults.Configs[o.ID]) != "" {
			return sdui.ChipMenuOptions
		}
	}
	return sdui.ChipMenuFinish
}

func advisorIn(rec record) string {
	switch {
	case !agent.Can(agentOf(rec)).Advisor:
		return ""
	case finishes(rec):
		return sdui.ChipMenuFinish
	}
	return sdui.ChipMenuOptions
}

func choiceWord(o acp.SessionConfigOption, value string) string {
	if c, ok := o.Choice(value); ok {
		return cmp.Or(c.Name, c.Value)
	}
	return value
}

func setWord(o acp.SessionConfigOption, cur, stored string) string {
	if o.Type == acp.ConfigBoolean {
		switch {
		case cur == "true":
			return o.Name
		case stored == "true":
			return o.Name + offWord
		}
		return ""
	}
	if choices := o.Choices(); len(choices) == 0 || cur == choices[0].Value {
		return ""
	}
	return choiceWord(o, cur)
}

func finishes(rec record) bool {
	return agent.Can(agentOf(rec)).Finish && rec.ParentSession == "" && !rec.discusses()
}

func messaged(sc screen) bool {
	return sc.Sending != nil || slices.ContainsFunc(sc.View.Entries, func(en *entry) bool { return en.Kind == entryUser })
}

package main

import (
	"context"
	"os"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/secretsapi"
)

const (
	actImport    = "import"
	importPrefix = "import/"
)

var wellKnownEnv = []string{"ASC_KEY_ID", "ASC_KEY_PATH", "CLOUDFLARE_API_TOKEN", "GH_TOKEN", "GITHUB_TOKEN", "LINEAR_API_KEY"}

func (p *plugin) envNamesCmd(_ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := pluginOnly(cmd, viaAgents); err != nil {
		return nil, err
	}
	var in secretsapi.EnvNamesArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	p.view.mu.Lock()
	p.view.kept = in.Kept
	p.view.mu.Unlock()
	p.redraw()
	return secretsapi.EnvNames{Names: p.droppedNames()}, nil
}

func envNames(secrets []Secret) []string {
	names := []string{}
	for _, s := range secrets {
		if s.Env != "" {
			names = append(names, s.Env)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (p *plugin) droppedNames() []string {
	settings := map[string]bool{}
	for _, pf := range p.allProfiles() {
		for _, name := range pf.names() {
			settings[name] = true
		}
	}
	return envNames(slices.DeleteFunc(p.all(), func(s Secret) bool { return s.NoMask && settings[s.Name] }))
}

func foundInEnv(secrets []Secret) []string {
	stored := envNames(secrets)
	return slices.DeleteFunc(slices.Clone(wellKnownEnv), func(name string) bool {
		return slices.Contains(stored, name) || os.Getenv(name) == ""
	})
}

func (p *plugin) openImport(_ context.Context, ev pluginsdk.UIEvent) error {
	name := strings.TrimPrefix(ev.NodeID, importPrefix)
	if !slices.Contains(foundInEnv(p.all()), name) {
		return errBadEvent
	}
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	p.view.open("add", sheet{fromEnv: name, draft: draft{kind: kindEnv, name: name, env: name, mask: true, policy: policySession, works: worksAll}})
	return nil
}

func (pg page) foundRows() []sdui.Node {
	if len(pg.found) == 0 {
		return nil
	}
	rows := []sdui.Node{sdui.StrongText("Found in the environment")}
	for _, name := range pg.found {
		button := sdui.WithVariant(sdui.WithAction(sdui.Button(importPrefix+name, "Import…", ""), actImport), sdui.VariantSecondary)
		rows = append(rows, sdui.WithGap(sdui.HStack(sdui.Text(name), sdui.Spacer(), button), rowGap))
	}
	return append(rows, sdui.MutedText("Agent sessions can read this value now. After the import, new sessions start without it."))
}

func (pg page) keeper(env string) string {
	for _, k := range pg.kept {
		if secretsapi.Keeps(k.Names, env) {
			return k.Agent
		}
	}
	return ""
}

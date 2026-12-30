package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/files"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/procgroups"
	"clubmate/plugins/internal/environ"
)

const (
	pathEnv        = "CODEX_PATH"
	keepServersEnv = "DISABLE_MCP_CONFIG_FILTERING"
	codexEnv       = "CLUBMATE_CODEX"
	serversOffEnv  = "CLUBMATE_CODEX_SERVERS_OFF"
	clubmateServer = "clubmate"
	offTarget      = "http://127.0.0.1:9"

	listTimeout = 30 * time.Second
	killDelay   = 2 * time.Second

	wrapperName = "codex-confined.sh"

	hooksFeature = "hooks"
)

var (
	offFeatures = []string{"apps", "plugins", hooksFeature, "multi_agent", "multi_agent_v2", "image_generation", "goals"}
	offKeys     = map[string]string{"stdio": "command", "streamable_http": "url"}
)

type userServer struct {
	Name      string `json:"name"`
	Transport struct {
		Type string `json:"type"`
	} `json:"transport"`
}

// serversToClose lists the MCP servers of Codex's own config that a confined session must not have.
func serversToClose(ctx context.Context, codex string, in agent.LaunchInput, env []string) ([]userServer, error) {
	servers, err := userServers(ctx, codex, in.Root, environ.Drop(slices.Clone(env), append(keys(in.SessionEnv), ConfigEnv)...))
	if err != nil {
		return nil, fmt.Errorf("this session starts without the MCP servers of Codex's own config, and Codex did not list them: %w", err)
	}
	if i := slices.IndexFunc(servers, func(s userServer) bool { return offKeys[s.Transport.Type] == "" }); i >= 0 {
		return nil, fmt.Errorf("this session cannot switch off the MCP server %s of Codex's own config: transport %q", servers[i].Name, servers[i].Transport.Type)
	}
	return slices.DeleteFunc(servers, func(s userServer) bool { return s.Name == clubmateServer }), nil
}

func confine(ctx context.Context, codex string, in agent.LaunchInput, env []string) ([]string, error) {
	servers, err := serversToClose(ctx, codex, in, env)
	if err != nil {
		return nil, err
	}
	wrapper, err := writeWrapper(in.StateDir)
	if err != nil {
		return nil, err
	}
	env, err = editConfig(env, func(config map[string]any) { confineThread(config, servers) })
	if err != nil {
		return nil, err
	}
	env = environ.Drop(env, pathEnv, keepServersEnv, codexEnv, serversOffEnv)
	return append(env, pathEnv+"="+wrapper, keepServersEnv+"=true", codexEnv+"="+codex, serversOffEnv+"="+serversOff(servers)), nil
}

func confineThread(config map[string]any, servers []userServer) {
	maps.DeleteFunc(config, func(key string, _ any) bool {
		table, _, _ := strings.Cut(key, ".")
		return slices.Contains([]string{"mcp_servers", "features", "agents"}, table)
	})
	features := map[string]any{}
	for _, name := range offFeatures {
		features[name] = false
	}
	off := map[string]any{}
	for _, s := range servers {
		off[s.Name] = map[string]any{"enabled": false, offKeys[s.Transport.Type]: offTarget}
	}
	config["mcp_servers"], config["features"] = off, features
	config["agents"], config["web_search"] = map[string]any{"enabled": false}, "disabled"
}

func wrapperScript() string {
	script := `#!/bin/sh
exec "$` + codexEnv + `" "$@" -c "mcp_servers=$` + serversOffEnv + `" -c 'web_search="disabled"' -c agents.enabled=false`
	for _, name := range offFeatures {
		script += " -c features." + name + "=false"
	}
	return script + "\n"
}

// confinedArgs are the limits of the wrapper for a process that Clubmate starts itself.
func confinedArgs(servers []userServer, hooked bool) []string {
	args := []string{"-c", "mcp_servers=" + serversOff(servers), "-c", `web_search="disabled"`, "-c", "agents.enabled=false"}
	for _, name := range offFeatures {
		if hooked && name == hooksFeature {
			// The hook of Clubmate runs, and trustHook closes the others.
			continue
		}
		args = append(args, "-c", "features."+name+"=false")
	}
	return args
}

func writeWrapper(dir string) (string, error) {
	path := filepath.Join(dir, wrapperName)
	return path, files.Replace(path, []byte(wrapperScript()), 0o700)
}

func serversOff(servers []userServer) string {
	off := make([]string, 0, len(servers))
	for _, s := range servers {
		off = append(off, fmt.Sprintf("%q={enabled=false,%s=%q}", s.Name, offKeys[s.Transport.Type], offTarget))
	}
	return "{" + strings.Join(off, ",") + "}"
}

func userServers(ctx context.Context, codex, root string, env []string) ([]userServer, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, codex, "mcp", "list", "--json", "-c", fmt.Sprintf(`projects={%q={trust_level="trusted"}}`, root))
	cmd.Dir, cmd.Env = root, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killDelay
	out, err := procgroups.Output(cmd, false)
	if err != nil {
		return nil, err
	}
	var listed []userServer
	err = json.Unmarshal(out, &listed)
	return listed, err
}

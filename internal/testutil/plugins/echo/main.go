package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

var bumps atomic.Int64

type forkedPayload struct {
	PID int `json:"pid"`
}

func main() {
	if d, err := time.ParseDuration(os.Getenv("ECHO_START_DELAY")); err == nil {
		time.Sleep(d)
	}
	if os.Getenv("ECHO_CRASH") == "1" {
		os.Exit(3)
	}
	p := pluginsdk.Plugin{Init: initialize, BusEvent: busEvent, Command: command}
	if os.Getenv("ECHO_FORK_SLEEP") == "1" {
		p.Init = forkSleepAndExit
	}
	if os.Getenv("ECHO_WEDGE") == "1" {
		p.Init = wedgeAfterInit
	}
	pluginsdk.Main(p)
}

func initialize(ctx context.Context, h *pluginsdk.Host) error {
	if os.Getenv("ECHO_CRASH_ID") == h.PluginID() {
		os.Exit(3)
	}
	if route := os.Getenv("ECHO_SCREEN"); route != "" {
		h.Route(route, func(ctx context.Context, _ pluginsdk.ScreenRequest) (sdui.Screen, error) {
			if rows, err := strconv.Atoi(os.Getenv("ECHO_SCREEN_ROWS")); err == nil {
				return transcriptScreen(ctx, h, rows)
			}
			return sdui.Screen{Tree: sdui.Text(strconv.Itoa(os.Getpid()))}, nil
		})
	}
	if route := os.Getenv("ECHO_ACT_SCREEN"); route != "" {
		serveActions(h, route)
	}
	ready, err := h.Publish(ctx, "echo.ready", nil)
	if err != nil {
		return err
	}
	_, err = h.Subscribe(ctx, "workspace.*", ready.Seq)
	return err
}

func serveActions(h *pluginsdk.Host, route string) {
	h.Route(route, func(context.Context, pluginsdk.ScreenRequest) (sdui.Screen, error) {
		return sdui.Screen{Tree: sdui.Text(strconv.FormatInt(bumps.Load(), 10))}, nil
	})
	h.On(route, "bump", func(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
		bumps.Add(1)
		return sdui.Result{Value: e.RequestID, Nav: &sdui.Nav{Pop: true}}, h.Invalidate(ctx, e.WorkspaceID, route, e.Params)
	})
}

func transcriptScreen(ctx context.Context, h *pluginsdk.Host, rows int) (sdui.Screen, error) {
	if _, err := h.Publish(ctx, "echo.rendered", nil); err != nil {
		return sdui.Screen{}, err
	}
	messages := make([]sdui.Node, rows)
	for i := range messages {
		messages[i] = sdui.Message("agent", strconv.Itoa(i), nil)
		messages[i].ID = "m" + strconv.Itoa(i)
	}
	log := sdui.Transcript("log", messages...)
	log.Props = map[string]any{"windowed": true, "more": "showEarlier"}
	return sdui.Screen{Tree: log}, nil
}

func busEvent(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if ev.Topic != "workspace.created" {
		return
	}
	var created contract.WorkspaceChanged
	if err := json.Unmarshal(ev.Payload, &created); err != nil {
		fmt.Fprintln(os.Stderr, "echo: bad workspace.created:", err)
		return
	}
}
func command(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	canned := canned()
	if cmd.ID != h.PluginID()+".say" && !canned.EchoAll {
		if _, err := h.Publish(ctx, "echo.command", map[string]any{"plugin": h.PluginID(), "id": cmd.ID, "args": cmd.Args, "caller": cmd.Caller}); err != nil {
			return nil, err
		}
		select {
		case <-time.After(time.Duration(canned.EchoDelays[cmd.ID]) * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if msg, ok := canned.EchoErrors[cmd.ID]; ok {
			return nil, errors.New(msg)
		}
		if result, ok := canned.EchoResults[cmd.ID]; ok {
			return result, nil
		}
		return nil, fmt.Errorf("unknown command %q", cmd.ID)
	}
	var lookup struct {
		Session string `json:"session"`
	}
	if cmd.ID == cmdid.AgentsSessions && json.Unmarshal(cmd.Args, &lookup) == nil && lookup.Session != "" {
		return []map[string]string{{"id": lookup.Session}}, nil
	}
	out := map[string]any{"plugin": h.PluginID(), "args": cmd.Args}
	if cmd.Caller != "" {
		out["caller"] = cmd.Caller
	}
	if cmd.By.RemoteApp() {
		out["via"], out["viewer"] = cmd.Via, cmd.By.Device
	}
	return out, nil
}

func forkSleepAndExit(ctx context.Context, h *pluginsdk.Host) error {
	cmd := exec.Command("sleep", "1000")
	if err := cmd.Start(); err != nil {
		return err
	}
	if _, err := h.Publish(ctx, "echo.forked", forkedPayload{PID: cmd.Process.Pid}); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

func wedgeAfterInit(ctx context.Context, h *pluginsdk.Host) error {
	if err := initialize(ctx, h); err != nil {
		return err
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		_ = syscall.Kill(os.Getpid(), syscall.SIGSTOP)
	}()
	return nil
}

func mainSlot(h *pluginsdk.Host) string {
	return h.PluginID() + ".main"
}

func ownsSection(h *pluginsdk.Host) bool {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		return false
	}
	var m struct {
		Contributes struct {
			Sections []struct {
				ID    string `json:"id"`
				Scope string `json:"scope"`
			} `json:"sections"`
		} `json:"contributes"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	for _, s := range m.Contributes.Sections {
		if s.ID == h.PluginID() && s.Scope != "app" {
			return true
		}
	}
	return false
}

type cannedReplies struct {
	EchoResults map[string]json.RawMessage `json:"echoResults"`
	EchoErrors  map[string]string          `json:"echoErrors"`
	EchoDelays  map[string]int             `json:"echoDelays"`
	EchoAll     bool                       `json:"echoAll"`
}

func canned() cannedReplies {
	var m cannedReplies
	raw, err := os.ReadFile("plugin.json")
	if err != nil || json.Unmarshal(raw, &m) != nil {
		return cannedReplies{}
	}
	return m
}

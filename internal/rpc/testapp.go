package rpc

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/sdui"
	pubsdui "clubmate/pkg/sdui"
)

const (
	testAppPrefix      = "clubmate-test-"
	testAppDialTimeout = 2 * time.Second
)

var (
	testAppName    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	testAppMethods = []string{"command.list", "command.run", "workspace.list", "ui.act", "ui.event", "ui.get", "ui.key", "ui.latency", "ui.pointer", "ui.present", "ui.snapshot", "workspace.open"}
)

type testAppCallParams struct {
	Instance string          `json:"instance"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
}

type testAppInstance struct {
	Name    string `json:"name"`
	Runtime string `json:"runtime"`
}

func testAppMethodList() []any {
	out := make([]any, len(testAppMethods))
	for i, m := range testAppMethods {
		out[i] = m
	}
	return out
}

func (s *Server) testAppMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"testapp.call": method(s.testAppCall),
		"testapp.list": method(s.testAppList),
	}
}

func (s *Server) testAppCall(ctx context.Context, p testAppCallParams) (json.RawMessage, error) {
	if !testAppName.MatchString(p.Instance) || strings.Contains(p.Instance, "..") {
		return nil, invalidParams(fmt.Sprintf("invalid instance name %q", p.Instance))
	}
	if !slices.Contains(testAppMethods, p.Method) {
		return nil, invalidParams(fmt.Sprintf("method %q is not allowed; allowed: %s", p.Method, strings.Join(testAppMethods, ", ")))
	}
	params, err := s.testAppParams(p)
	if err != nil {
		return nil, err
	}
	c, err := s.dialTestApp(ctx, p.Instance)
	if err != nil {
		return nil, &jsonrpc2.Error{Code: codeNotFound, Message: fmt.Sprintf("instance %s is not running", p.Instance)}
	}
	defer c.Close()
	var res json.RawMessage
	if err := c.Call(ctx, p.Method, params, &res); err != nil {
		var remote *RemoteError
		if errors.As(err, &remote) {
			out := &jsonrpc2.Error{Code: int64(remote.Code), Message: remote.Message}
			if len(remote.Data) > 0 {
				out.Data = &remote.Data
			}
			return nil, out
		}
		return nil, err
	}
	return res, nil
}

func (s *Server) testAppParams(p testAppCallParams) (map[string]json.RawMessage, error) {
	params := map[string]json.RawMessage{}
	if len(p.Params) > 0 && string(p.Params) != "null" {
		if err := json.Unmarshal(p.Params, &params); err != nil {
			return nil, invalidParams("params: want object")
		}
	}
	switch p.Method {
	case "command.run", "ui.act", "ui.event":
		params["agent"] = json.RawMessage("true")
	case handleUISnapshot:
		dir := filepath.Join(s.testAppRoot, testAppPrefix+p.Instance)
		if _, ok := params["out"]; !ok {
			params["out"], _ = json.Marshal(filepath.Join(dir, "snapshots"))
		}
		if err := insideInstance(params, "out", dir); err != nil {
			return nil, err
		}
	case handleUIPointer:
		if err := insideInstance(params, "file", filepath.Join(s.testAppRoot, testAppPrefix+p.Instance)); err != nil {
			return nil, err
		}
	}
	return params, nil
}

func insideInstance(params map[string]json.RawMessage, key, dir string) error {
	raw, ok := params[key]
	if !ok {
		return nil
	}
	var path string
	if err := json.Unmarshal(raw, &path); err != nil {
		return invalidParams(fmt.Sprintf("params.%s: want string", key))
	}
	path = filepath.Clean(path)
	if !strings.HasPrefix(path, dir+string(filepath.Separator)) {
		return invalidParams(fmt.Sprintf("%s must be inside %s", key, dir))
	}
	params[key], _ = json.Marshal(path)
	return nil
}

func (s *Server) testAppList(ctx context.Context, _ empty) ([]testAppInstance, error) {
	dirs, err := filepath.Glob(filepath.Join(s.testAppRoot, testAppPrefix+"*"))
	if err != nil {
		return nil, err
	}
	out := []testAppInstance{}
	for _, dir := range dirs {
		name := strings.TrimPrefix(filepath.Base(dir), testAppPrefix)
		if !testAppName.MatchString(name) {
			continue
		}
		c, err := s.dialTestApp(ctx, name)
		if err != nil {
			continue
		}
		c.Close()
		out = append(out, testAppInstance{Name: name, Runtime: filepath.Join(dir, "run")})
	}
	return out, nil
}

func (s *Server) dialTestApp(ctx context.Context, name string) (*Client, error) {
	dir := filepath.Join(s.testAppRoot, testAppPrefix+name)
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	socket := filepath.Join(dir, "run", "core.sock")
	if _, err := os.Stat(socket); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, testAppDialTimeout)
	defer cancel()
	c, err := Dial(ctx, socket)
	if err != nil {
		return nil, err
	}
	if err := c.SignIn(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func privateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(st.Uid) != os.Getuid() || info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s: not a private directory", dir)
	}
	return nil
}

func confirmGated(views []sdui.SlotView, slot, action string) bool {
	for _, v := range views {
		if v.Slot == slot {
			return treeGated(v.Tree, action)
		}
	}
	return true
}

func treeGated(raw []byte, action string) bool {
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return true
	}
	gated := map[string]bool{}
	collectGated(tree, nil, gated)
	return gated[action]
}

func collectGated(v any, form []string, gated map[string]bool) {
	switch v := v.(type) {
	case map[string]any:
		if c := v["confirm"]; c != nil && c != "" {
			if a, _ := v["action"].(string); a != "" {
				gated[a] = true
			}
		}
		props, _ := v["props"].(map[string]any)
		kind, _ := v["type"].(string)
		if kind == "form" {
			name, _ := props["action"].(string)
			form = append(eventActions(v["on"], nil), cmp.Or(name, "submit"))
		}
		if c, _ := props["confirm"].(string); c != "" {
			gateNode(kind, v, props, form, gated)
			for _, a := range eventActions(v["on"], nil) {
				gated[a] = true
			}
		}
		for _, child := range v {
			collectGated(child, form, gated)
		}
	case []any:
		for _, child := range v {
			collectGated(child, form, gated)
		}
	}
}

func eventActions(v any, found []string) []string {
	switch v := v.(type) {
	case map[string]any:
		if a, _ := v["action"].(string); a != "" && v["do"] == pubsdui.DoEvent {
			found = append(found, a)
		}
		for _, child := range v {
			found = eventActions(child, found)
		}
	case []any:
		for _, child := range v {
			found = eventActions(child, found)
		}
	}
	return found
}

func gateNode(kind string, node, props map[string]any, form []string, gated map[string]bool) {
	if a, _ := props["action"].(string); a != "" {
		gated[a] = true
		return
	}
	id, _ := node["id"].(string)
	gated[id] = true
	switch kind {
	case "select":
		gated["select"] = true
	case "toggle":
		gated["toggle"] = true
	case "textField":
		gated["submit"] = true
	}
	if kind == "button" || kind == "textField" {
		for _, a := range form {
			gated[a] = true
		}
	}
}

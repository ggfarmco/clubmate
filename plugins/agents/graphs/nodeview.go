package graphs

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

const (
	nodePart     = "/node/"
	actCloseNode = "closeNode"
	promptRows   = 6
)

var errBuiltinNode = errors.New("a built-in graph can't be changed here; copy it to .clubmate/graphs to change its nodes")

type nodeDetail struct {
	node string
	cat  agentpick.Catalog
}

func nodeOwner(graph, node string) string {
	return graphPrefix + graph + nodePart + node
}

func agentLabelOf(id string) string {
	ag, ok := agent.Get(cmp.Or(id, agent.Default()))
	if !ok {
		return automation.Capitalize(id)
	}
	return ag.Label()
}

func gateRefusal(gate bool) func(agentpick.Agent) string {
	if !gate {
		return nil
	}
	return func(a agentpick.Agent) string {
		if err := nodeAgent(a.Agent, true); err != nil {
			return err.Error()
		}
		return ""
	}
}

func nodePanel(g graphFile, spec *Graph, nd nodeDetail) (sdui.Node, bool) {
	n := spec.node(nd.node)
	if n == nil {
		return sdui.Node{}, false
	}
	owner := graphPrefix + g.Name + "/node"
	closer := automation.ActionNode(owner, automation.DetailAction{Action: actCloseNode, Label: "Close", Icon: "xmark", Variant: sdui.VariantGhost})
	head := sdui.HStack(sdui.StrongText(n.label()), sdui.Spacer(), sdui.WithIconOnly(closer))
	var rows []sdui.Node
	if n.step() {
		rows = append(rows, sdui.HStack(sdui.MutedText("Command"), sdui.WithMono(sdui.Text(cmpCommand(n)))))
	} else {
		pick := agentpick.Pick{Agent: n.Agent, Model: n.Model, Effort: n.Effort}
		control := sdui.Text(nd.cat.Words(pick))
		if !g.Builtin {
			control = agentpick.Control(nd.cat, pick, agentpick.Panel{Owner: nodeOwner(g.Name, n.ID), Action: agentpick.Action, Refuse: gateRefusal(spec.Gate)})
		}
		rows = append(rows, sdui.HStack(sdui.MutedText("Agent"), control))
		if prompt := strings.TrimSpace(n.Prompt); prompt != "" {
			rows = append(rows, sdui.HStack(sdui.MutedText("Prompt"), sdui.Card("", "", sdui.WithLines(sdui.Text(prompt), promptRows))))
		}
	}
	var outs []string
	for _, e := range spec.Edges {
		if e.From != n.ID {
			continue
		}
		word := cmp.Or(e.On, onDone)
		if e.On == onOutcome {
			word = e.Outcome
		}
		to := e.To
		if t := spec.node(e.To); t != nil {
			to = t.label()
		}
		outs = append(outs, word+" → "+to)
	}
	if len(outs) > 0 {
		rows = append(rows, automation.Property("Outputs", strings.Join(outs, ", "), ""))
	}
	body := []sdui.Node{head, sdui.Form(owner+"/props", rows...)}
	if g.Builtin && !n.step() {
		body = append(body, sdui.MutedText("Built-in graph: read only."))
	}
	return sdui.Card("", "", body...), true
}

func (a *app) catalog(ctx context.Context, workspace string) agentpick.Catalog {
	var root string
	if ws, err := a.workspace(ctx, workspace); err == nil {
		root = agentpick.Root([]pluginsdk.Workspace{ws}, workspace)
	}
	cat, err := agentpick.Fetch(ctx, func(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
		return a.runCommand(ctx, automation.CommandRequest{ID: agentpick.Command, WorkspaceID: workspace, Args: args})
	}, root, agentsapi.ModelsForJob)
	logError(err)
	return cat
}

func (a *app) openNode(ctx context.Context, ev pluginsdk.UIEvent, graph string) error {
	if ev.Action != actOpen {
		return nil
	}
	var node string
	if err := json.Unmarshal(ev.Value, &node); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	a.mu.Lock()
	if a.nodeSel == nil {
		a.nodeSel = map[string]string{}
	}
	key := ev.WorkspaceID + "/" + graph
	if a.nodeSel[key] == node {
		delete(a.nodeSel, key)
	} else {
		a.nodeSel[key] = node
	}
	a.touch(ev.WorkspaceID)
	a.mu.Unlock()
	a.flush(ctx)
	return nil
}

func (a *app) closeNode(ctx context.Context, workspace, graph string) {
	a.mu.Lock()
	delete(a.nodeSel, workspace+"/"+graph)
	a.touch(workspace)
	a.mu.Unlock()
	a.flush(ctx)
}

func (a *app) selectedNode(workspace, graph string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.nodeSel[workspace+"/"+graph]
}

func (a *app) pickNodeAgent(ctx context.Context, ev pluginsdk.UIEvent, owner string) error {
	pick, err := agentpick.Picked(ev.NodeID, ev.Value)
	if err != nil {
		return nil
	}
	graph, node, ok := strings.Cut(strings.TrimPrefix(owner, graphPrefix), nodePart)
	if !ok {
		return fmt.Errorf("graph node %q not found", owner)
	}
	dirs, err := a.graphDirs(ctx, ev.WorkspaceID, false, "")
	if err != nil {
		return err
	}
	i := slices.IndexFunc(listGraphs(dirs, a.home), func(g graphFile) bool { return g.Name == graph })
	if i < 0 {
		return fmt.Errorf("graph %q not found", graph)
	}
	g := listGraphs(dirs, a.home)[i]
	if g.Builtin {
		return errBuiltinNode
	}
	spec, _, err := loadGraph(dirs, a.home, graph)
	if err != nil {
		return err
	}
	if n := spec.node(node); n == nil || n.step() {
		return fmt.Errorf("graph %q has no agent node %q", graph, node)
	}
	if err := nodeAgent(pick.Agent, spec.Gate); err != nil {
		return err
	}
	data, err := os.ReadFile(g.Path)
	if err != nil {
		return err
	}
	out, err := setNodeAgent(data, node, pick)
	if err != nil {
		return fmt.Errorf("%s: %w", g.Path, err)
	}
	if _, err := parseGraph(graph, out); err != nil {
		return err
	}
	info, err := os.Stat(g.Path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(g.Path, out, info.Mode().Perm()); err != nil {
		return err
	}
	a.invalidate(ev.WorkspaceID)
	a.flush(ctx)
	return nil
}

func setNodeAgent(data []byte, node string, p agentpick.Pick) ([]byte, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out, jsontext.WithIndent("  "))
	if err := copyToken(dec, enc, jsontext.KindBeginObject); err != nil {
		return nil, err
	}
	found := false
	for dec.PeekKind() != jsontext.KindEndObject {
		name, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		key := name.String()
		if err := enc.WriteToken(name); err != nil {
			return nil, err
		}
		if key != "nodes" || dec.PeekKind() != jsontext.KindBeginArray {
			if err := copyValue(dec, enc); err != nil {
				return nil, err
			}
			continue
		}
		if err := copyToken(dec, enc, jsontext.KindBeginArray); err != nil {
			return nil, err
		}
		for dec.PeekKind() != jsontext.KindEndArray {
			v, err := dec.ReadValue()
			if err != nil {
				return nil, err
			}
			edited, hit, err := editNode(slices.Clone(v), node, p)
			if err != nil {
				return nil, err
			}
			found = found || hit
			if err := enc.WriteValue(edited); err != nil {
				return nil, err
			}
		}
		if err := copyToken(dec, enc, jsontext.KindEndArray); err != nil {
			return nil, err
		}
	}
	if err := copyToken(dec, enc, jsontext.KindEndObject); err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("no node %q", node)
	}
	return out.Bytes(), nil
}

func copyToken(dec *jsontext.Decoder, enc *jsontext.Encoder, want jsontext.Kind) error {
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	if tok.Kind() != want {
		return fmt.Errorf("want %v, got %v", want, tok.Kind())
	}
	return enc.WriteToken(tok)
}

func copyValue(dec *jsontext.Decoder, enc *jsontext.Encoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	return enc.WriteValue(v)
}

type member struct {
	name  string
	value jsontext.Value
}

func editNode(v jsontext.Value, node string, p agentpick.Pick) (jsontext.Value, bool, error) {
	if v.Kind() != jsontext.KindBeginObject {
		return v, false, nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(v))
	if _, err := dec.ReadToken(); err != nil {
		return nil, false, err
	}
	var members []member
	id := ""
	for dec.PeekKind() != jsontext.KindEndObject {
		name, err := dec.ReadToken()
		if err != nil {
			return nil, false, err
		}
		key := name.String()
		val, err := dec.ReadValue()
		if err != nil {
			return nil, false, err
		}
		if key == "id" {
			_ = json.Unmarshal(val, &id)
		}
		members = append(members, member{name: key, value: slices.Clone(val)})
	}
	if id != node {
		return v, false, nil
	}
	for _, f := range []member{{name: "agent", value: quoted(p.Agent)}, {name: "model", value: quoted(p.Model)}, {name: "effort", value: quoted(p.Effort)}} {
		i := slices.IndexFunc(members, func(m member) bool { return m.name == f.name })
		switch {
		case f.value == nil && i >= 0:
			members = slices.Delete(members, i, i+1)
		case f.value == nil:
		case i >= 0:
			members[i].value = f.value
		default:
			members = append(members, f)
		}
	}
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf)
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return nil, false, err
	}
	for _, m := range members {
		if err := enc.WriteToken(jsontext.String(m.name)); err != nil {
			return nil, false, err
		}
		if err := enc.WriteValue(m.value); err != nil {
			return nil, false, err
		}
	}
	if err := enc.WriteToken(jsontext.EndObject); err != nil {
		return nil, false, err
	}
	return bytes.TrimSpace(buf.Bytes()), true, nil
}

func quoted(s string) jsontext.Value {
	if s == "" {
		return nil
	}
	raw, _ := json.Marshal(s)
	return raw
}

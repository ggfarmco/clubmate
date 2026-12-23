package main

import (
	"context"
	"errors"
	"hash/fnv"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/asking"
)

const (
	decidePage = "decide"
	decideSlot = "agents.decide"
	decideLead = "decide/"

	flowMac   = "mac"
	flowPhone = "phone"

	flowAnswerLimit = 10 * time.Second

	coreCaller = "core"
)

var (
	errFlowUser = errors.New("only the user answers here")

	flowCallLead = regexp.MustCompile(`^plugin \S+ command\.run: `)
)

type flowLists struct {
	infos []sessionInfo
	steps []flowStep
	items []flowStep
}

type decideArgs struct {
	From string `json:"from"`
}

type decideResult struct {
	Page string `json:"page"`
}

func (a *app) decideCommand(ctx context.Context, cmd pluginsdk.CommandRun, args decideArgs) (any, error) {
	if cmd.Agent || cmd.Caller != "" || cmd.Via != "" && cmd.Via != coreCaller {
		return nil, errFlowUser
	}
	id := asking.FlowID{Workspace: cmd.WorkspaceID, Client: flowMac}
	if err := a.flows.Load(ctx, a.saved(), id); err != nil {
		return nil, err
	}
	if !flowOnScreen(a.shownScreen(cmd.WorkspaceID)) {
		a.flows.Start(id, args.From)
		a.kick(cmd.WorkspaceID)
	}
	return decideResult{Page: decidePage}, nil
}

func flowUser(ev pluginsdk.UIEvent) bool {
	return !ev.Agent && ev.Caller == "" && (ev.Via == "" || ev.Via == remotePlugin || ev.Via == coreCaller)
}

func flowOnScreen(ui contract.UIScreen) bool {
	return slices.Contains(ui.ViewLocals(sectionID), pageLocal+decidePage)
}

func flowKept(ui contract.UIScreen) bool {
	return flowOnScreen(ui) || slices.Contains(ui.ViewLocalsBehind(sectionID), pageLocal+decidePage)
}

func flowHash(key string) string {
	h := fnv.New64a()
	h.Write([]byte(key))
	return strconv.FormatUint(h.Sum64(), 36)
}

func flowNode(key string) string {
	return decideLead + flowHash(key)
}

func (a *app) flowNeedsMoved(workspace string) {
	for _, ws := range a.flows.OpenElsewhere(workspace) {
		a.workspaceState(ws).kick()
	}
}

func (a *app) flowNow(id asking.FlowID) (asking.Pass, flowStep, flowLists) {
	for {
		turn, current := a.flows.Turn(id)
		infos := a.infos(id.Workspace)
		l := flowLists{infos: infos, steps: flowSteps(infos, current), items: openSteps(infos)}
		if p, fresh := a.flows.Settle(id, turn, stepKeys(l.steps), stepKeys(l.items), stepMarks(l.steps)); fresh {
			return p, l.step(p), l
		}
	}
}

func stepKeys(steps []flowStep) []string {
	keys := make([]string, 0, len(steps))
	for _, st := range steps {
		keys = append(keys, st.Key)
	}
	return keys
}

func stepMarks(steps []flowStep) asking.Marks {
	marks := asking.Marks{}
	for _, st := range steps {
		if mark := st.mark(); !mark.IsZero() {
			marks[st.Key] = mark
		}
	}
	return marks
}

func (st flowStep) mark() time.Time {
	if st.Entry == nil {
		return time.Time{}
	}
	return st.Entry.Answered
}

func (l flowLists) step(p asking.Pass) flowStep {
	list := l.steps
	if p.Items {
		list = l.items
	}
	i := slices.IndexFunc(list, func(st flowStep) bool { return st.Key == p.Current })
	if i < 0 {
		return flowStep{}
	}
	return list[i]
}

type flowOutcome struct {
	Done  string
	Later bool
	Stay  bool
}

func (out flowOutcome) result(err error) asking.Result {
	switch {
	case err == nil:
		return asking.Result{Done: out.Done, Later: out.Later, Stay: out.Stay}
	case flowElsewhere(err):
		return asking.Result{Elsewhere: true}
	}
	return asking.Result{Err: flowReason(err)}
}

func flowReason(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "no reply in 10 s, so it is not clear if your answer arrived."
	}
	text := callText(err)
	if text == "" {
		return "Clubmate did not say why."
	}
	return strings.TrimSuffix(text, ".") + "."
}

func callText(err error) string {
	text := err.Error()
	if rpcErr, ok := errors.AsType[*jsonrpc2.Error](err); ok {
		text = flowCallLead.ReplaceAllString(rpcErr.Message, "")
	}
	return strings.TrimSpace(text)
}

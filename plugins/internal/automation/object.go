package automation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	RouteJob     = "cron.job"
	RouteTrigger = "triggers.trigger"
	ParamID      = "id"
	ParamRun     = "run"

	idBytes = 8
)

var (
	ErrNoID  = errors.New("invalid_params: id is required")
	viewKeys = []string{"selected/", "run/", "json/", "edit/", "runJson/"}
)

type Guard[P any] struct {
	Seen   string
	Fields func(p P) []any
}

func SeenOf[P any](p P, fields func(p P) []any) string {
	seen, err := pluginsdk.Seen(fields(p)...)
	if err != nil {
		return ""
	}
	return seen
}

func (g Guard[P]) check(p P, noun string) error {
	if g.Fields == nil {
		return nil
	}
	if g.Seen == "" {
		return errors.New("invalid_params: seen is required")
	}
	if g.Seen != SeenOf(p, g.Fields) {
		return pluginsdk.WithReason(contract.ReasonStale, fmt.Errorf("the %s changed after you opened it; look at it and try again", noun))
	}
	return nil
}

func (r *Registry[P]) Lookup(workspace, id string) (P, error) {
	var none P
	if id == "" {
		return none, ErrNoID
	}
	p, ok := r.Items[id]
	if !ok || p.Action().Workspace != workspace {
		return none, pluginsdk.WithReason(contract.ReasonGone, fmt.Errorf("unknown %s %q", r.Noun, id))
	}
	return p, nil
}

func (r *Registry[P]) Get(workspace, id string) (P, error) {
	r.Mu.Lock()
	defer r.Mu.Unlock()
	p, err := r.Lookup(workspace, id)
	if err != nil {
		return p, err
	}
	return p.Clone(), nil
}

func (r *Registry[P]) Mutate(ctx context.Context, cmd pluginsdk.CommandRun, id string, guard Guard[P], change func(P) error) (P, error) {
	var zero P
	for {
		p, err := r.Authorized(ctx, cmd, id)
		if err != nil {
			return zero, err
		}
		if pluginsdk.AppliedState(*p.Ledger(), cmd.RequestID) != "" {
			return Reply(p), nil
		}
		if err := guard.check(p, r.Noun); err != nil {
			return zero, err
		}
		updated := p.Clone()
		if err := change(updated); err != nil {
			return zero, err
		}
		if err := r.Sign(cmd, p.Work(), updated); err != nil {
			return zero, err
		}
		applied := updated.Ledger()
		*applied = pluginsdk.FinishApplied(pluginsdk.StartApplied(*applied, cmd.RequestID, time.Now()), cmd.RequestID)
		saved, err := r.replace(ctx, p, updated)
		if err != nil {
			return zero, err
		}
		if saved {
			return Reply(updated), nil
		}
	}
}

// Sign writes the author of an item after the change of cmd. A new item had no work before.
func (r *Registry[P]) Sign(cmd pluginsdk.CommandRun, before Work, p P) error {
	by, err := Author(*p.Author(), before, p.Work(), cmd.By, r.Noun)
	if err == nil {
		*p.Author() = by
	}
	return err
}

func Reply[P Entry[P]](p P) P {
	out := p.Clone()
	*out.Ledger() = nil
	return out
}

func NewID(prefix string, cmd pluginsdk.CommandRun) string {
	if cmd.RequestID == "" {
		return id.New(prefix)
	}
	args := jsontext.Value(slices.Clone(cmd.Args))
	if args.Canonicalize() != nil {
		args = jsontext.Value(cmd.Args)
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{cmd.RequestID, cmd.ID, cmd.WorkspaceID, string(args)}, "\x00")))
	return prefix + "_" + hex.EncodeToString(sum[:idBytes])
}

// Made finds what the request of cmd made before: the item, or only its name when it is deleted by now. Under r.Mu.
func (r *Registry[P]) Made(ctx context.Context, store Storage[P], cmd pluginsdk.CommandRun, id string) (item P, name string, ok bool, err error) {
	if cmd.RequestID == "" {
		return item, "", false, nil
	}
	if item, ok = r.Items[id]; ok {
		return Reply(item), item.Action().Name, true, nil
	}
	name, ok, err = store.Removed(ctx, cmd.WorkspaceID, id)
	return item, name, ok, err
}

func ClearViewKeys(ctx context.Context, h *pluginsdk.Host) error {
	var errs []error
	for _, key := range viewKeys {
		errs = append(errs, h.StorageDeletePrefix(ctx, key))
	}
	return errors.Join(errs...)
}

func EventID(ev pluginsdk.UIEvent) (string, error) {
	if id, ok := ev.Params[ParamID]; ok {
		return id, noID(id)
	}
	id, err := EventText(ev)
	if err != nil {
		return "", err
	}
	return id, noID(id)
}

func noID(id string) error {
	if id == "" {
		return ErrNoID
	}
	return nil
}

func EventText(ev pluginsdk.UIEvent) (string, error) {
	var text string
	if len(ev.Value) == 0 {
		return "", nil
	}
	if err := json.Unmarshal(ev.Value, &text); err != nil {
		return "", fmt.Errorf("invalid_params: %s value: %w", ev.Action, err)
	}
	return text, nil
}

func EventCommand(ev pluginsdk.UIEvent, command string, args any) (pluginsdk.CommandRun, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return pluginsdk.CommandRun{}, err
	}
	return pluginsdk.CommandRun{
		ID: command, WorkspaceID: ev.WorkspaceID, Args: raw, Agent: ev.Agent, Caller: ev.Caller,
		RequestID: ev.RequestID, By: ev.By, Through: ev.Through,
	}, nil
}

func CommandAction(command string, run func(context.Context, *pluginsdk.Host, pluginsdk.CommandRun) (any, error)) func(context.Context, pluginsdk.UIEvent, string) (sdui.Result, error) {
	return func(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
		cmd, err := EventCommand(ev, command, IDArgs{ID: id})
		if err != nil {
			return sdui.Result{}, err
		}
		_, err = run(ctx, nil, cmd)
		return sdui.Result{}, err
	}
}

func WaitReady(ctx context.Context, ready <-chan struct{}) error {
	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func Pushed(route, id string) sdui.Result {
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: sdui.Params{ParamID: id}}}}
}

func PushedRun(route, id string, r Run) sdui.Result {
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: sdui.Params{ParamID: id, ParamRun: RunID(r)}}}}
}

func FindRun(history []Run, id string) (Run, error) {
	i := slices.IndexFunc(history, func(r Run) bool { return RunID(r) == id })
	if i < 0 {
		return Run{}, pluginsdk.ErrGone
	}
	return history[i], nil
}

func OpenPage(ctx context.Context, h *pluginsdk.Host, workspace, route, id string) error {
	if id == "" {
		return ErrNoID
	}
	return h.ShowPlace(ctx, workspace, route, sdui.Params{ParamID: id})
}

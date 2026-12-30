package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/resources"
	"clubmate/plugins/internal/secretsapi"
)

const (
	finishID    = "finish"
	finishAsk   = "ask"
	finishMerge = "merge"
	afkID       = "afk"
	afkOn       = "on"
	afkOff      = "off"

	finishAskHint   = "In new sessions, Clubmate asks before it commits your changes."
	finishMergeHint = "After tests pass, the agent merges without asking and removes its worktree."

	automaticID     = "automatic"
	automaticTitle  = "Automatic actions"
	limitsID        = "limits"
	limitsTitle     = "Resource limits"
	summaryOff      = "Off"
	summaryKinds    = 3
	summaryKindsFmt = "up to %s"
	summaryWaitFmt  = "%d min max wait"
)

var afkValues = map[string]bool{afkOn: true, "true": true, afkOff: false, "false": false}

var (
	errUnknownMode  = errors.New("unknown mode")
	errModeRight    = errors.New("the permission mode of a session needs the right admin")
	errUnknownValue = errors.New("unknown config value")
)

func (a *app) setMode(ctx context.Context, workspaceID string, args modeArgs) error {
	if !pluginsdk.May(ctx, contract.RightAdmin) {
		return errModeRight
	}
	s, err := a.lookup(workspaceID, args.Session)
	if err != nil {
		return err
	}
	if s.snapshot().Night != "" {
		return errNightMode
	}
	if s.snapshot().isAside() {
		return errAsideMode
	}
	if s.snapshot().quiet() {
		return errQuietMode
	}
	if err := s.snapshot().discussRefusal(); err != nil {
		return err
	}
	s.mu.Lock()
	s.loadLocked()
	known := slices.ContainsFunc(s.modes, func(m harness.Mode) bool { return m.ID == args.Mode })
	worktree, agentID := s.rec.Worktree, s.rec.Agent
	s.mu.Unlock()
	if !known {
		return fmt.Errorf("%w: %s", errUnknownMode, args.Mode)
	}
	if err := a.sendMode(ctx, s, args.Mode); err != nil {
		return err
	}
	return a.storeDefault(ctx, modeStorageKey(agentID, worktree), args.Mode)
}

func (a *app) sendMode(ctx context.Context, s *session, mode string) error {
	p, agentID, err := a.liveProc(s)
	if err != nil {
		return err
	}
	if _, err := p.conn.Set(ctx, agentID, harness.Option{Value: mode}); err != nil {
		return err
	}
	s.mu.Lock()
	s.recordLocked(actorUser, kindSetMode, harness.ModeSet{SessionID: agentID, ModeID: mode})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (a *app) setConfig(ctx context.Context, workspaceID string, args configArgs) error {
	s, err := a.lookup(workspaceID, args.Session)
	if err != nil {
		return err
	}
	if s.snapshot().Night != "" {
		return errNightConfig
	}
	switch args.ID {
	case finishID:
		return a.setFinish(s, args.Value)
	case handoffID:
		return a.setHandoff(s, args.Value)
	case afkID:
		on, known := afkValues[args.Value]
		if !known {
			return fmt.Errorf("%w: %s=%s", errUnknownValue, afkID, args.Value)
		}
		a.setAFK(ctx, s, on, "")
		return nil
	}
	s.mu.Lock()
	s.loadLocked()
	i := slices.IndexFunc(s.configs, func(o harness.ConfigOption) bool { return o.ID == args.ID && pickable(o) })
	var option harness.ConfigOption
	if i >= 0 {
		option = s.configs[i]
	}
	worktree, agentID := s.rec.Worktree, s.rec.Agent
	s.mu.Unlock()
	if i < 0 || !option.Valid(args.Value) {
		return fmt.Errorf("%w: %s=%s", errUnknownValue, args.ID, args.Value)
	}
	if _, err := a.sendConfig(ctx, s, option, args.Value); err != nil {
		return err
	}
	return a.storeDefault(ctx, configStorageKey(agentID, args.ID, worktree), args.Value)
}

func (a *app) sendConfig(ctx context.Context, s *session, option harness.ConfigOption, value string) ([]harness.ConfigOption, error) {
	p, agentID, err := a.liveProc(s)
	if err != nil {
		return nil, err
	}
	options, err := p.conn.Set(ctx, agentID, harness.Option{Config: &option, Value: value})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.recordLocked(actorUser, kindSetConfig, configPayload{ConfigID: option.ID, Value: value, ConfigOptions: options})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return options, nil
}

func pickable(o harness.ConfigOption) bool {
	return (o.Type == harness.ConfigSelect || o.Type == harness.ConfigBoolean) && o.Category != harness.CategoryMode
}

func (a *app) finishDefault(ctx context.Context) string {
	var value string
	if found, err := a.host.StorageGet(ctx, finishKey, &value); err != nil || !found || !validFinish(value) {
		return finishAsk
	}
	return value
}

func (a *app) setFinishDefault(ctx context.Context, value string) error {
	if !validFinish(value) {
		return fmt.Errorf("%w: %s=%s", errUnknownValue, finishID, value)
	}
	if err := a.storeDefault(ctx, finishKey, value); err != nil {
		return err
	}
	a.refreshSettings(ctx)
	return nil
}

func (a *app) refreshSettings(ctx context.Context) {
	awaitRun(ctx, a.settingsMoved())
}

func (a *app) settingsMoved() <-chan struct{} {
	return a.setupChecks.runs.Go("settings", func() {
		ctx := a.host.Own("redraw the settings")
		logError("render settings", a.renderSettings(ctx))
		logError("tell the agent roles", rolesPart(a).tell(ctx))
	})
}

func (a *app) renderSettings(ctx context.Context) error {
	return errors.Join(a.host.Invalidate(ctx, "", routeSettings, nil), a.host.Invalidate(ctx, "", routeRoles, nil))
}

func (a *app) settingsTree(ctx context.Context) sdui.Node {
	options := make([]sdui.Option, 0, len(finishChoices))
	for _, c := range finishChoices {
		options = append(options, sdui.Option{Value: c.value, Label: c.label})
	}
	closeOptions, closeValue := a.closeAfterOptions()
	limitOptions, limitValue := handoffLimitOptions(a.contextRule())
	finish := a.finishDefault(ctx)
	finishHint := finishAskHint
	if finish == finishMerge {
		finishHint = finishMergeHint
	}
	ahead, self, hasSelf := a.aheadEnabled(ctx), a.selfEnabled(ctx), a.self.Prompt() != "" || len(a.self.Skills()) > 0
	automatic := []sdui.Node{
		sdui.SettingRow("Hand off over", handoffHint(a.contextRule()), sdui.WithAction(sdui.Select(handoffLimitID, limitOptions, limitValue), handoffLimitID)),
		sdui.SettingRow("Review the next landing ahead", aheadHint, sdui.WithAction(sdui.Toggle(aheadID, ahead), aheadID)),
		sdui.SettingRow("Self-improvement", selfHint, sdui.WithAction(sdui.Toggle(selfEnabledID, self), selfEnabledID)),
	}
	if hasSelf {
		automatic = append(automatic, sdui.SettingRow("The agent's prompt and skills", "", sdui.WithVariant(sdui.WithConfirm(sdui.Button(selfResetID, "Reset", ""), selfResetConfirm), sdui.VariantDanger)))
	}
	slots := a.resources.Snapshot()
	rows := rolesPart(a).list().Roles
	page := []sdui.Node{
		agentsSection(a.setupChecks.setupState(), a.agentRows(), rows),
		rolePages{a}.group(rows),
		sdui.SettingsMain(
			sdui.SettingRow("When a task is done", finishHint, sdui.WithAction(sdui.WithSegmented(sdui.Select(finishID, options, finish)), finishID)),
			sdui.SettingRow("Close finished sessions after", closeAfterHint, sdui.WithAction(sdui.Select(closeAfterID, closeOptions, closeValue), closeAfterID)),
			sdui.SettingRow("Plain language", plainHint, sdui.WithAction(sdui.Toggle(plainID, a.plainEnabled(ctx)), plainID)),
		),
		sdui.SettingsGroup(automaticID, automaticTitle, automaticSummary(a.contextRule(), ahead, self), automatic...),
		sdui.SettingsGroup(limitsID, limitsTitle, limitsSummary(slots), a.slotSettingsRows(slots)...),
	}
	return sdui.VStack(page...)
}

func automaticSummary(rule handoffRule, ahead, self bool) string {
	var on []string
	if !rule.Never {
		on = append(on, handoffSummary(rule))
	}
	if ahead {
		on = append(on, "Review ahead")
	}
	if self {
		on = append(on, "Self-improvement")
	}
	return cmp.Or(strings.Join(on, " · "), summaryOff)
}

func limitsSummary(v resources.View) string {
	if !v.Enabled {
		return summaryOff
	}
	wait := fmt.Sprintf(summaryWaitFmt, time.Duration(v.MaxWait)/time.Minute)
	if len(v.Kinds) == 0 {
		return wait
	}
	kinds := make([]string, 0, summaryKinds+1)
	for _, k := range v.Kinds[:min(len(v.Kinds), summaryKinds)] {
		kinds = append(kinds, strconv.Itoa(k.Max)+" "+strings.ToLower(k.Label))
	}
	if more := len(v.Kinds) - summaryKinds; more > 0 {
		kinds = append(kinds, "+"+strconv.Itoa(more))
	}
	return fmt.Sprintf(summaryKindsFmt, strings.Join(kinds, ", ")) + " · " + wait
}

func (a *app) settingsEvent(ctx context.Context, ev pluginsdk.UIEvent) error {
	switch ev.Action {
	case agentFixID, actSetupFix:
		return a.agentSettingsEvent(ctx, ev)
	case finishID:
		var value string
		if err := json.Unmarshal(ev.Value, &value); err != nil {
			return fmt.Errorf("%s: %w", finishID, err)
		}
		return a.setFinishDefault(ctx, value)
	case closeAfterID:
		var value string
		if err := json.Unmarshal(ev.Value, &value); err != nil {
			return fmt.Errorf("%s: %w", closeAfterID, err)
		}
		return a.setCloseAfter(ctx, value)
	case handoffLimitID:
		var value string
		if err := json.Unmarshal(ev.Value, &value); err != nil {
			return fmt.Errorf("%s: %w", handoffLimitID, err)
		}
		return a.setHandoffLimit(ctx, value)
	case selfEnabledID:
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return fmt.Errorf("%s: %w", selfEnabledID, err)
		}
		return a.setSelfEnabled(ctx, on)
	case plainID:
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return fmt.Errorf("%s: %w", plainID, err)
		}
		return a.setPlainEnabled(ctx, on)
	case aheadID:
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return fmt.Errorf("%s: %w", aheadID, err)
		}
		return a.setAheadEnabled(ctx, on)
	case selfResetID:
		return a.resetSelf(ctx)
	}
	if isSlotAction(ev.Action) {
		return a.slotSettingsEvent(ctx, ev)
	}
	return fmt.Errorf("unknown action %q", ev.Action)
}

func validFinish(value string) bool {
	return slices.ContainsFunc(finishChoices, func(c settingChoice) bool { return c.value == value })
}

func (a *app) setFinish(s *session, value string) error {
	if !validFinish(value) {
		return fmt.Errorf("%w: %s=%s", errUnknownValue, finishID, value)
	}
	s.mu.Lock()
	s.rec.Finish = value
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	return nil
}

func (a *app) sessionDefaults(ctx context.Context, owner string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var afk bool
	var wg sync.WaitGroup
	if owner == "" {
		wg.Go(func() { afk = a.afkDefault(ctx) })
	}
	finish := a.finishDefault(ctx)
	wg.Wait()
	return finish, afk
}

func (a *app) afkDefault(ctx context.Context) bool {
	var on bool
	if found, err := a.host.StorageGet(ctx, afkKey, &on); err != nil || !found {
		return false
	}
	return on
}

func (a *app) setAFK(ctx context.Context, s *session, on bool, by string) {
	var tell []*session
	if on {
		tell = slices.DeleteFunc(a.subtree(s), func(t *session) bool { return a.effectiveAFK(t.snapshot()) })
	}
	s.mu.Lock()
	switch {
	case !on:
		s.rec.AFKBy = ""
	case by == "" || !s.rec.AFK:
		s.rec.AFKBy = by
	}
	s.rec.AFK = on
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	for _, t := range tell {
		go a.steerText(t, afkTextFor(t.snapshot()))
	}
	if on && by == "" {
		a.connectWaitingAway(ctx, s)
	}
}

func (a *app) effectiveAFK(rec record) bool {
	for r := range a.ancestry(rec) {
		if r.AFK {
			return true
		}
	}
	return false
}

func (a *app) rename(s *session, title string, force bool) string {
	title, names := s.masks.Text(title)
	s.mu.Lock()
	s.leakLocked(secretsapi.SurfaceTranscript, names)
	set := force || !s.rec.TitleSet
	if set {
		s.rec.Title, s.rec.TitleSet = title, true
	}
	title = s.rec.Title
	s.mu.Unlock()
	if set {
		s.changed(changeTitle, true)
	}
	return title
}

func (a *app) setNotify(s *session, policy string) {
	s.mu.Lock()
	s.rec.Notify = storedNotify(policy)
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

func (a *app) effectiveNotify(rec record) string {
	if rec.aboutCard() != nil {
		return notifyMuted
	}
	rank := 0
	for r := range a.ancestry(rec) {
		rank = max(rank, slices.Index(notifyPolicies, cmp.Or(r.Notify, notifyAll)))
	}
	return notifyPolicies[rank]
}

func (p agentPages) settings(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	key := r.Params[paramKind]
	if strings.HasPrefix(key, roleKind) || strings.HasPrefix(key, mainKind) {
		return rolePages{p.a}.sheet(ctx, key)
	}
	if key != "" {
		return p.limitScreen(r, key)
	}
	tree := p.a.settingsTree(ctx)
	pageNodes(&tree, func(n *sdui.Node, name string) {
		if n.ID == selfResetID {
			name = selfResetID
		}
		switch name {
		case actSlotAdd, actSlotEdit:
			delete(n.Props, "action")
			key := "+"
			if name == actSlotEdit {
				key = strings.TrimPrefix(n.ID, actSlotEdit+"/")
			}
			n.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoPresent, Route: routeSettings, Params: map[string]any{"kind": key}, Offline: sdui.OfflineRefuse}}
		case "":
			return
		default:
			event := sdui.OnChange
			if n.Type == "button" {
				event = sdui.OnTap
			}
			action := pageEventAction(name, nil)
			action.Confirm = n.Props["confirm"]
			n.On = map[string]sdui.Action{event: action}
		}
	})
	return sdui.Screen{Tree: tree}, nil
}
func (p agentPages) settingsPress(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	if !e.IsOwnerHere() {
		return sdui.Result{}, errUserAction
	}
	if e.Action == agentPickID {
		return rolePages{p.a}.pick(ctx, e)
	}
	if e.Action == actSlotSave || e.Action == actSlotRemove {
		return p.saveLimit(ctx, e)
	}
	return sdui.Result{}, p.a.settingsEvent(ctx, e)
}

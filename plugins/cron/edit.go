package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/backlogapi"
)

const (
	agentNewCommand = cmdid.AgentsNew
	actSave         = "save"
	fieldName       = "name"
	fieldWhen       = "schedule"
	fieldZone       = "timezone"
	fieldPrompt     = "prompt"
	fieldBranch     = "branch"
	fieldArgs       = "args"
	fieldMissed     = "missed"
	promptLines     = 6
	argsLines       = 4
)

var errNoName = errors.New("give the job a name")

func editView(j *Job, cat agentpick.Catalog) sdui.Node {
	values := editValues(j)
	save := sdui.WithShortcut(sdui.WithVariant(sdui.Button(j.ID+"/submit", "Save", "checkmark"), sdui.VariantPrimary), "cmd+s")
	cancel := sdui.WithShortcut(sdui.WithVariant(sdui.Button(j.ID+"/cancel", "Cancel", ""), sdui.VariantSecondary), "e")
	cancel.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoDismiss}}
	header := sdui.Header(j.Name, sdui.HeaderProps{Icon: "pencil"}, save, cancel)
	field := func(key, id, placeholder string) sdui.Node {
		return sdui.HStack(sdui.MutedText(key), sdui.TextField(id, values[id], placeholder))
	}
	rows := []sdui.Node{
		automation.ForInput(header, "pointer"),
		automation.ForInput(backlogapi.FormTitle("pencil", j.Name), "touch"),
		field("Name", fieldName, "What the job does"),
		field("Schedule", fieldWhen, "0 9 * * 1-5, 15m or 2026-11-02T09:00:00+01:00"),
		field("Time zone", fieldZone, "Local time; used by cron expressions"),
	}
	if promptKey(j) != "" {
		rows = append(rows, sdui.HStack(sdui.MutedText("Prompt"), sdui.WithLines(sdui.TextField(fieldPrompt, values[fieldPrompt], "What the agent should do"), promptLines)))
	} else {
		rows = append(rows, sdui.HStack(sdui.MutedText("Arguments"), sdui.WithLines(sdui.TextField(fieldArgs, values[fieldArgs], "{}"), argsLines)))
	}
	if j.Command == agentNewCommand {
		empty := "the main checkout"
		if j.Owner != "" {
			empty = "the owner's worktree"
		}
		rows = append(rows, agentpick.FormRows(cat, agentpick.FromArgs(j.Args))...)
		rows = append(rows, field("Worktree", fieldBranch, "New worktree branch; empty for "+empty))
	}
	rows = append(rows,
		sdui.HStack(sdui.MutedText("When missed"), sdui.Select(fieldMissed, missedOptions, values[fieldMissed])),
		automation.ForInput(backlogapi.Footer(j.ID, "Save", sdui.VariantPrimary), "touch"),
	)
	submit := sdui.Event(actSave)
	submit.Value = map[string]any{"seen": automation.SeenOf(j, editFields)}
	if j.Command == agentNewCommand {
		maps.Copy(submit.Value.(map[string]any), agentpick.FormValue(cat))
	}
	form := sdui.Form(j.ID+"/"+actSave, rows...)
	form.On = map[string]sdui.Action{sdui.OnSubmit: submit}
	return sdui.Scroll(form)
}

func editValues(j *Job) map[string]string {
	fields := argFields(j)
	values := map[string]string{
		fieldName:   j.Name,
		fieldWhen:   scheduleText(j),
		fieldZone:   j.Schedule.Timezone,
		fieldMissed: cmp.Or(j.Missed, missedOnce),
	}
	if key := promptKey(j); key != "" {
		values[fieldPrompt], _ = fields[key].(string)
	} else {
		values[fieldArgs] = argsText(j.Args)
	}
	if j.Command == agentNewCommand {
		values[fieldBranch], _ = fields["branch"].(string)
	}
	return values
}

func scheduleText(j *Job) string {
	switch s := j.Schedule; {
	case s.Cron != "":
		return s.Cron
	case s.Every != "":
		return s.Every
	case !s.At.IsZero():
		return s.At.In(jobLocation(j)).Format(time.RFC3339)
	}
	return ""
}

func argsText(raw json.RawMessage) string {
	var out bytes.Buffer
	if json.Indent(&out, orEmpty(raw), "", "  ") != nil {
		return string(raw)
	}
	return out.String()
}

func orEmpty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("{}")
	}
	return raw
}

func argFields(j *Job) map[string]any {
	fields := map[string]any{}
	_ = json.Unmarshal(j.Args, &fields)
	if fields == nil {
		fields = map[string]any{}
	}
	return fields
}

func promptKey(j *Job) string {
	switch j.Command {
	case agentNewCommand:
		return "prompt"
	case automation.PromptCommand:
		return "text"
	}
	fields := argFields(j)
	for _, key := range []string{"prompt", "text"} {
		if _, ok := fields[key].(string); ok {
			return key
		}
	}
	return ""
}

func editArgs(j *Job, values map[string]string) (jobArgs, error) {
	for _, field := range slices.Sorted(maps.Keys(editValues(j))) {
		if _, ok := values[field]; !ok {
			return jobArgs{}, fmt.Errorf("invalid_params: the form has no %q", field)
		}
	}
	args := jobArgs{ID: j.ID, Missed: values[fieldMissed]}
	if args.Missed != missedOnce && args.Missed != missedSkip {
		return jobArgs{}, fmt.Errorf("invalid_params: unknown policy %q", args.Missed)
	}
	args.Name = strings.TrimSpace(values[fieldName])
	if args.Name == "" {
		return jobArgs{}, errNoName
	}
	when := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(values[fieldWhen]), "every "))
	zone := strings.TrimSpace(values[fieldZone])
	if when != scheduleText(j) || zone != j.Schedule.Timezone {
		if _, err := time.ParseDuration(when); err == nil {
			args.Every = when
		} else if _, err := time.Parse(time.RFC3339, when); err == nil {
			args.At = when
		} else {
			args.Cron = when
		}
		if args.Cron != "" {
			args.Timezone = zone
		}
	}
	raw, err := editedArgs(j, values)
	if err != nil {
		return jobArgs{}, err
	}
	if raw != nil && !automation.SameJSON(raw, j.Args) {
		args.Args = string(raw)
	}
	return args, nil
}

func editedArgs(j *Job, values map[string]string) (json.RawMessage, error) {
	key := promptKey(j)
	if key == "" {
		text := strings.TrimSpace(values[fieldArgs])
		var fields map[string]any
		if err := json.Unmarshal([]byte(cmp.Or(text, "{}")), &fields); err != nil {
			return nil, fmt.Errorf("arguments: not a JSON object: %w", err)
		}
		return json.Marshal(fields)
	}
	fields := argFields(j)
	fields[key] = values[fieldPrompt]
	if j.Command == agentNewCommand {
		if branch := strings.TrimSpace(values[fieldBranch]); branch != "" {
			fields["branch"] = branch
		} else {
			delete(fields, "branch")
		}
		pick, err := agentpick.FormPick(values, agentpick.FromArgs(j.Args))
		if err != nil {
			return nil, err
		}
		pick.Apply(fields)
	}
	return json.Marshal(fields)
}

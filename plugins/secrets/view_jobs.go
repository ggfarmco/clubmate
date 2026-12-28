package main

import (
	"fmt"
	"slices"

	"clubmate/pkg/sdui"
)

const (
	fieldJob    = "job"
	fieldSecret = "secret"

	refusedText = "A job that runs by itself does not wait for an answer. It needs a grant that stays."
)

func (pg page) refusedRows() []sdui.Node {
	if len(pg.refused) == 0 {
		return nil
	}
	rows := []sdui.Node{sdui.StrongText("Needs you")}
	for _, u := range pg.refused {
		allow := sdui.WithOn(sdui.WithVariant(sdui.Button(actAllowRefused+"/"+u.id(), u.allowLabel(), ""), sdui.VariantSecondary), sdui.OnTap, u.press(actAllowRefused))
		if pg.signs(u.Secret) {
			allow = sdui.WithOn(sdui.WithVariant(sdui.Button(actRules+"/"+u.id(), "Rules…", ""), sdui.VariantSecondary), sdui.OnTap, present(routeRules, map[string]any{paramName: u.Secret}))
		}
		dismiss := sdui.WithOn(sdui.WithVariant(sdui.Button(actDismiss+"/"+u.id(), "Dismiss", ""), sdui.VariantGhost), sdui.OnTap, u.press(actDismiss))
		text := sdui.WithTone(sdui.Text(fmt.Sprintf(needsTitle, pg.jobName(u), u.Secret)), "warning")
		rows = append(rows, sdui.WithGap(sdui.HStack(text, sdui.Spacer(), allow, dismiss), rowGap))
	}
	text := refusedText
	if slices.ContainsFunc(pg.refused, func(u jobUse) bool { return pg.signs(u.Secret) }) {
		text += " A signing key needs rules."
	}
	return append(rows, sdui.MutedText(text))
}

func (u jobUse) press(action string) sdui.Action {
	return event(action, map[string]any{fieldJob: u.id()})
}

func (pg page) signs(name string) bool {
	return slices.ContainsFunc(pg.secrets, func(s Secret) bool { return s.Name == name && s.Kind == kindSigner })
}

func (pg page) jobRows() []sdui.Node {
	var rows []sdui.Node
	if len(pg.standing) > 0 {
		rows = append(rows, sdui.StrongText("Jobs with a grant"))
	}
	for _, u := range pg.standing {
		remove := sdui.WithOn(sdui.WithVariant(sdui.Button(actRemoveJob+"/"+u.id(), "Remove", ""), sdui.VariantGhost), sdui.OnTap, u.press(actRemoveJob))
		row := []sdui.Node{sdui.Text(pg.jobName(u))}
		if u.Name != "" {
			row = append(row, sdui.MutedText(jobKind(u.Job)))
		}
		rows = append(rows, sdui.WithGap(sdui.HStack(append(row, sdui.Spacer(), sdui.Text(u.Secret), remove)...), rowGap))
	}
	if secrets := pg.grantable(); len(pg.jobs) > 0 && len(secrets) > 0 {
		rows = append(rows, sdui.HStack(pg.allowJobButton(secrets), sdui.Spacer()))
	}
	return rows
}

func (pg page) jobName(u jobUse) string {
	if workspace := pg.workspaceName(u.Workspace); u.Name == "" && workspace != "" {
		return u.name() + " in " + workspace
	}
	return u.name()
}

func (pg page) grantable() []sdui.Option {
	var out []sdui.Option
	for _, s := range pg.secrets {
		if s.Policy != policyAuto && s.Kind != kindSigner {
			out = append(out, sdui.Option{Value: s.Name, Label: s.Name})
		}
	}
	return out
}

func (pg page) allowJobButton(secrets []sdui.Option) sdui.Node {
	jobs := pg.jobOptions()
	rows := []sdui.Node{
		propertyRow("Job", sdui.Select(fieldJob, jobs, jobs[0].Value)),
		propertyRow("Secret", sdui.Select(fieldSecret, secrets, secrets[0].Value)),
	}
	rows = append(rows, sdui.HStack(sdui.WithVariant(sdui.Button("allowJob/send", "Allow", ""), sdui.VariantPrimary)))
	form := sdui.WithOn(sdui.Form("allowJob/form", rows...), sdui.OnSubmit, event(actAllowJob, nil))
	return sdui.WithPopover(sdui.WithVariant(sdui.Button("allowJob", "Allow a job…", ""), sdui.VariantSecondary), form)
}

func (pg page) jobOptions() []sdui.Option {
	label := func(j job) string { return j.Name + " · " + jobKind(j.Key) }
	count := map[string]int{}
	for _, j := range pg.jobs {
		count[label(j)]++
	}
	out := make([]sdui.Option, 0, len(pg.jobs))
	for _, j := range pg.jobs {
		text := label(j)
		if count[text] > 1 {
			text += " · " + pg.workspaceName(j.Workspace)
		}
		out = append(out, sdui.Option{Value: j.Key, Label: text})
	}
	return out
}

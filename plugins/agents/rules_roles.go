package main

import (
	"cmp"
	"slices"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
)

// modelFor names the model and the effort of an agent for a role with no pick.
type modelFor func(agentID string) (model, effort string)

// rolePick fills what is Auto: the agent is the main one, and the model is what this agent takes for the role. No failure of an agent leads to another one.
func rolePick(chosen roles.Choice, main string, auto modelFor) roles.Choice {
	chosen.Agent = cmp.Or(chosen.Agent, main)
	if chosen.Model == "" {
		model, effort := auto(chosen.Agent)
		chosen.Model, chosen.Effort = model, cmp.Or(chosen.Effort, effort)
	}
	return chosen
}

// rolesBefore is what each computer with Claude did before the roles. The main agent stays where it is stored.
func rolesBefore(main string, auto func(roles.Role) roles.Choice) roles.Saved {
	out := roles.Saved{Roles: map[roles.Role]roles.Choice{}}
	for _, role := range roles.All {
		if role != roles.Main {
			c := auto(role)
			c.Kept = true
			out.Roles[role] = c
		}
	}
	if main != agentsapi.LegacyAgent {
		out.Jobs, out.Main = agentsapi.LegacyAgent, main
	}
	return out
}

// stepAgent decides who does a step of a graph. A step that names its agent keeps all it says. Else the role does it, and the model of the step counts only when the agent of the role has it. known is false when nobody has seen the models of this agent.
// The second result is the model that the step named and does not get.
func stepAgent(step, role roles.Choice, cat catalogEntry, known bool) (roles.Choice, string) {
	switch {
	case step.Agent != "":
		return step, ""
	case step.Model == "":
		if known && offers(cat.Efforts, step.Effort) {
			role.Effort = step.Effort
		}
		return role, ""
	case step.Model == modelAuto || known && offers(cat.Models, step.Model):
		return roles.Choice{Agent: role.Agent, Model: step.Model, Effort: step.Effort}, ""
	case step.Model == role.Model:
		return role, ""
	}
	return role, step.Model
}

// stepModelNotice is a row of the transcript with the real model, when it is not the one of the step.
func stepModelNotice(rec record) (title, why string) {
	if rec.StepModel == "" {
		return "", ""
	}
	return "Runs on " + rowAgentWords(rec), "The step names the model " + rec.StepModel + ", and Clubmate has not seen it in " + agentLabel(rec.Agent) + ". The agent and the model come from Agent roles."
}

func offers(options []agentsapi.Option, value string) bool {
	return slices.ContainsFunc(options, func(o agentsapi.Option) bool { return o.Value == value })
}

// roleRefusal says why an agent can't do a role. Empty is a yes.
func roleRefusal(role roles.Role, f agent.Facts, texts bool) string {
	switch {
	case f.Gone:
		return agent.GoneText(f.Label)
	case role.Short() && !texts:
		return f.Label + " can't write short texts yet"
	case role == roles.Voice:
		return agent.May(f, agentsapi.ActionVoice).Text
	case role == roles.Review:
		return agent.May(f, agentsapi.ActionReview).Text
	}
	return ""
}

// unready says what the agent of a role lacks now, after its name. installs is true when the work needs no installed agent.
func unready(s runtime.State, installs bool) string {
	switch s {
	case runtime.StateSignIn, runtime.StateSignInFailed, runtime.StateSigningIn:
		return "needs sign-in"
	case runtime.StateNoNode, runtime.StateAbsent, runtime.StateInstalling, runtime.StateInstallFailed:
		if !installs {
			return "isn’t installed"
		}
	}
	return ""
}

// choiceRefusal says what is wrong with a pick of the user.
func choiceRefusal(role roles.Role, c roles.Choice, auto string, cat catalogEntry, known bool) string {
	switch {
	case c.Agent == "" && role == roles.Main:
		return "the main role names its agent"
	case c.Agent == "" && (c.Model != "" || c.Effort != ""):
		return "a model and an effort go with an agent"
	case known && c.Model != "" && c.Model != auto && !offers(cat.Models, c.Model):
		return cat.Agent + " has no model " + c.Model
	case known && c.Effort != "" && len(cat.Efforts) > 0 && !offers(cat.Efforts, c.Effort):
		return cat.Agent + " has no effort " + c.Effort
	}
	return ""
}

package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	rolesID       = "roles"
	rolesTitle    = "Agent roles"
	roleFormID    = "role-form"
	roleAuto      = "Auto"
	mainModel     = "Model for new sessions"
	mainLast      = "Last used in this folder"
	mainStays     = "Existing sessions and roles with a specific agent stay as they are."
	mainModelHint = "A folder without an earlier session uses the default of the agent. A model that you pick in a session counts only there."
	wordsInserted = "Your original words will be inserted."
	reviewOwn     = "A review step with its own agent keeps that choice."
	onlyText      = " It cannot use tools or read project files."
)

var (
	errRoleSeen = errors.New("The account or the agents changed. Look at the form and choose again.")

	// roleWords are the name of a role on the page, what it is inside a sentence, and what the provider of its agent gets.
	roleWords = map[roles.Role]struct{ title, inline, gets string }{
		roles.Voice:     {"Voice assistant", "voice commands", " will receive your voice commands and what the assistant reads to do them. It runs only the commands that voice allows."},
		roles.Dictation: {"Dictation cleanup", "dictation cleanup", " will receive the recognized text and dictionary for cleanup." + onlyText},
		roles.Spoken:    {"Spoken replies and progress", "spoken replies", " will receive the replies and the progress to shorten for speech." + onlyText},
		roles.Summary:   {"Summaries", "summaries", " will receive the text to sum up, and the end of a session's last message to see if it waits for you." + onlyText},
		roles.Classify:  {"Task classification", "task classification", " will receive the text of a task to pick its size." + onlyText},
		roles.Review:    {"Review", "review", " will receive the changes to review and can read the project files. " + reviewOwn},
	}
)

// value is who does a role, as a row says it.
func (r roleRow) value() string {
	name := r.Now.Label
	if r.Agent == "" {
		name = roleAuto
	}
	return strings.Join(nonEmpty(name, r.Now.ModelLabel, upperFirst(r.Now.Effort)), " · ")
}

// mainValue is the model that a new session starts with.
func (r roleRow) mainValue() string {
	if r.Model == "" && r.Effort == "" {
		return mainLast
	}
	return strings.Join(nonEmpty(cmp.Or(r.Now.ModelLabel, "Default model"), upperFirst(r.Effort)), " · ")
}

// trouble says why the agent of a role can't do it now. Empty is no trouble.
func (r roleRow) trouble() string {
	switch {
	case r.Now.Why != "":
		return r.Now.Why + "."
	case r.Now.Unready == "":
		return ""
	case r.Role == roles.Dictation:
		return r.Now.Label + " " + r.Now.Unready + ". " + wordsInserted
	}
	return r.Now.Label + " " + r.Now.Unready + "."
}

// rolesSummary is the folded group in a few words.
func rolesSummary(rows []roleRow, provider string) string {
	var names []string
	auto := true
	for _, r := range rows {
		if r.Role == roles.Main {
			continue
		}
		auto = auto && r.Agent == ""
		if !slices.Contains(names, r.Now.Label) {
			names = append(names, r.Now.Label)
		}
	}
	if auto {
		return strings.Join(nonEmpty(roleAuto, listed(names), provider), " · ")
	}
	return listed(names)
}

func listed(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

func roleRows(rows []roleRow) []sdui.Node {
	var out []sdui.Node
	for _, r := range rows {
		if r.Role == roles.Main {
			continue
		}
		var under []sdui.Node
		if t := r.trouble(); t != "" {
			under = append(under, sdui.WithTone(sdui.Text(t), "warning"))
		}
		if r.Role == roles.Review {
			under = append(under, sdui.MutedText(reviewOwn))
		}
		open := roleSheetButton(actRoleSet+"/"+string(r.Role), r.value(), roleKind+string(r.Role))
		out = append(out, sdui.SettingRowUnder(roleWords[r.Role].title, open, under...))
	}
	return out
}

func roleSheetButton(id, label, kind string) sdui.Node {
	b := sdui.WithVariant(sdui.Button(id, label, ""), sdui.VariantSecondary)
	return onTap(b, sdui.Action{Do: sdui.DoPresent, Route: routeSettings, Params: map[string]any{paramKind: kind}, Offline: sdui.OfflineRefuse})
}

// readRoles is the list that a phone shows. The Mac changes it.
func readRoles(rows []roleRow, computer string) sdui.Node {
	list := make([]sdui.Node, 0, len(rows))
	for _, r := range rows {
		title, value := roleWords[r.Role].title, r.value()
		if r.Role == roles.Main {
			title, value = "New sessions", r.Now.Label+" · "+r.mainValue()
		}
		list = append(list, sdui.SettingRowUnder(title, sdui.MutedText(value)))
		// A line of its own, since a narrow row with a text under it moves the value.
		if t := r.trouble(); t != "" && r.Role != roles.Main {
			list = append(list, sdui.WithTone(sdui.Text(t), "warning"))
		}
	}
	return sdui.VStack(sdui.MutedText("Change these roles in Settings › Agents on "+computer+"."), sdui.SettingsMain(list...))
}

// rolePicks are the agents of the form of a role. The models of an agent begin with the one that it takes for the role by itself.
func rolePicks(row roleRow, main heirChoice, agents []heirChoice, refused map[string]string) []heirChoice {
	auto := heirChoice{ID: pickDefault, Label: roleAuto, Provider: main.Provider, Account: main.Account, Known: main.Known, Current: row.Agent == "", Refused: refused[main.ID]}
	out := []heirChoice{auto}
	for _, c := range agents {
		c.Current = c.ID == row.Agent
		if c.Refused = refused[c.ID]; c.Refused == "" || c.Current {
			out = append(out, c)
		}
	}
	return out
}

func withModel(listed []agentsapi.Option, value, label string) []agentsapi.Option {
	if value == "" || offers(listed, value) {
		return listed
	}
	return append([]agentsapi.Option{{Value: value, Label: label}}, listed...)
}

func roleForm(row roleRow, main string, picks []heirChoice) sdui.Screen {
	words := roleWords[row.Role]
	options := make([]sdui.Option, 0, len(picks))
	current := pickDefault
	send := sdui.Expr("'Use " + roleAuto + "'")
	var fields, notes []sdui.Node
	var bad []string
	for _, c := range picks {
		options = append(options, sdui.Option{Value: c.ID, Label: c.Label})
		if c.Current {
			current = c.ID
		}
		fields = append(fields, c.picks()...)
		about := []sdui.Node{sdui.StrongText(c.about(true)), sdui.Text(c.Provider + words.gets)}
		if c.ID == pickDefault {
			about = append([]sdui.Node{sdui.MutedText("Auto follows the agent of new sessions, now " + main + ".")}, about...)
		} else {
			send = sdui.Expr(c.when() + " ? 'Use " + c.Label + "' : (" + string(send) + ")")
		}
		if c.Refused != "" {
			about, bad = append(about, sdui.WithTone(sdui.Text(c.Refused+"."), "danger")), append(bad, c.when())
		}
		for _, n := range about {
			notes = append(notes, showIf(n, c.when()))
		}
	}
	rows := append([]sdui.Node{sdui.TitleText(words.title), sdui.HStack(sdui.MutedText("Agent"), sdui.Select(handoffFormAgent, options, current))}, fields...)
	rows = append(append(rows, sdui.Divider()), notes...)
	bind := map[string]sdui.Expr{"label": send}
	if len(bad) > 0 {
		bind["disabled"] = sdui.Expr(strings.Join(bad, " || "))
	}
	return roleSheet(words.title, "Use "+roleAuto, actRoleSet, map[string]any{handoffFormSeen: seenModels(picks...)}, bind, rows)
}

func roleSheet(title, button, action string, value map[string]any, bind map[string]sdui.Expr, rows []sdui.Node) sdui.Screen {
	foot := backlogapi.Footer(roleFormID, button, sdui.VariantPrimary)
	send := sdui.WithShortcut(foot.Children[1], flowSendKey)
	send.Bind = bind
	foot.Children[1] = send
	submit := pageEventAction(action, value)
	submit.Title = title
	return sdui.Screen{Tree: sdui.WithOn(sdui.Form(roleFormID, append(rows, foot)...), sdui.OnSubmit, submit), Meta: sdui.ScreenMeta{Title: title}}
}

func mainModelForm(c heirChoice) sdui.Screen {
	rows := []sdui.Node{sdui.TitleText(mainModel), sdui.MutedText(c.Label)}
	if len(c.Models) == 0 {
		// Nothing to save, so only Cancel stays.
		none := roleSheet(mainModel, "", actMainModel, nil, nil, append(rows, sdui.Text("Clubmate learns the models of "+c.Label+" in its first session.")))
		foot := &none.Tree.Children[len(none.Tree.Children)-1]
		foot.Children = foot.Children[:1]
		return none
	}
	for _, n := range c.picks() {
		n.ShowIf = ""
		rows = append(rows, n)
	}
	rows = append(rows, sdui.MutedText(mainModelHint))
	value := map[string]any{handoffFormAgent: c.ID, handoffFormSeen: seenModels(c)}
	return roleSheet(mainModel, "Save", actMainModel, value, nil, rows)
}

func seenModels(agents ...heirChoice) map[string]any {
	seen := map[string]any{}
	for _, c := range agents {
		for _, m := range c.models() {
			seen[c.ID+"."+m] = c.seen(m)
		}
	}
	return seen
}

// mainMove is a new main agent with what it changes for the roles that are Auto.
type mainMove struct {
	To    heirChoice
	Roles []roles.Role
	Lost  []string // why the agent can't do some of them
}

func movesTo(to heirChoice, main string, of func(roles.Role) roles.Choice, refused func(roles.Role) string) mainMove {
	m := mainMove{To: to}
	if to.ID == main {
		return m
	}
	for _, role := range roles.All {
		if role == roles.Main || of(role).Agent != "" {
			continue
		}
		if why := refused(role); why == "" {
			m.Roles = append(m.Roles, role)
		} else if !slices.Contains(m.Lost, why) {
			m.Lost = append(m.Lost, why)
		}
	}
	return m
}

func (m mainMove) asks() bool { return len(m.Roles)+len(m.Lost) > 0 }

func (m mainMove) seen() string {
	words := append([]string{m.To.seen("")}, m.Lost...)
	for _, r := range m.Roles {
		words = append(words, string(r))
	}
	sum := sha256.Sum256([]byte(strings.Join(words, "\x00")))
	return hex.EncodeToString(sum[:6])
}

func (m mainMove) screen() sdui.Screen {
	title := "Use " + m.To.Label + " for new sessions?"
	rows := []sdui.Node{sdui.TitleText(title)}
	if len(m.Roles) > 0 {
		words := make([]string, 0, len(m.Roles))
		for _, r := range m.Roles {
			words = append(words, roleWords[r].inline)
		}
		rows = append(rows, sdui.Text("Auto will also use "+m.To.Label+" for "+listed(words)+"."))
	}
	for _, why := range m.Lost {
		rows = append(rows, sdui.WithTone(sdui.Text(why+"."), "warning"))
	}
	rows = append(rows, sdui.StrongText(m.To.about(true)), sdui.MutedText(mainStays))
	return roleSheet(title, "Use "+m.To.Label, actRoleConfirm, map[string]any{handoffFormSeen: m.seen()}, nil, rows)
}

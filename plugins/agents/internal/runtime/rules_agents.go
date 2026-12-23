package runtime

import (
	"cmp"
	"slices"
	"strings"

	"clubmate/pkg/texts"
)

const (
	SignInNone SignInPhase = iota
	SignInOpen
	SignInChecking
)

const (
	StateReady         State = "ready"
	StateChecking      State = "checking"
	StateUnused        State = "unused"
	StateAbsent        State = "not installed"
	StateInstalling    State = "installing"
	StateInstallFailed State = "install failed"
	StateSignIn        State = "sign in"
	StateSigningIn     State = "signing in"
	StateSignInFailed  State = "failed"
	StateNoNode        State = "no node"

	FixInstall Fix = "install"
	FixSignIn  Fix = "signIn"
	FixCancel  Fix = "cancel"

	ToneWarning = "warning"
	ToneDanger  = "danger"

	SignInFailedLead  = "Sign-in failed."
	InstallFailedLead = "Couldn’t install."

	notFinished    = "It wasn’t finished in 10 minutes."
	signInEnded    = "It ended before you finished."
	npmOffline     = "npm can’t reach registry.npmjs.org."
	diskFull       = "The disk is full."
	npmErrorPrefix = "npm error "
	reasonRunes    = 140
)

var (
	npmOfflineCodes = []string{"ENOTFOUND", "EAI_AGAIN", "ECONNREFUSED", "ECONNRESET", "ETIMEDOUT"}
	npmDetailWords  = []string{"code ", "syscall ", "errno ", "path ", "A complete log", "command ", "npm error"}
)

type State string

type Fix string

type SignInPhase int

type AgentFacts struct {
	NoNode        bool
	Checking      bool
	Installed     bool
	Ran           bool
	SignedIn      bool
	SignedOut     bool
	Waits         bool
	Installing    bool
	InstallFailed string
	SignIn        SignInPhase
	SignInFailed  string
}

type AgentLine struct {
	Lead   string
	Tone   string
	Text   string
	Fix    Fix
	Button string
}

type Start struct {
	Agent  string
	Caller string
	Pick   string
	ByUser bool
}

func (s Start) ID(fallback string, known []string) string {
	id := cmp.Or(s.Agent, s.Caller)
	if id == "" && s.ByUser && slices.Contains(known, s.Pick) {
		id = s.Pick
	}
	return cmp.Or(id, fallback)
}

func (f AgentFacts) State() State {
	switch {
	case f.NoNode:
		return StateNoNode
	case f.Installing:
		return StateInstalling
	case f.SignIn == SignInOpen:
		return StateSigningIn
	case f.SignIn == SignInChecking:
		return StateChecking
	case f.InstallFailed != "" && !f.Installed:
		return StateInstallFailed
	case f.SignInFailed != "" && (f.Waits || f.SignedOut):
		return StateSignInFailed
	case f.Waits || f.SignedOut:
		return StateSignIn
	case f.Checking:
		return StateChecking
	case !f.Installed && !f.Ran:
		return StateAbsent
	case !f.Ran && !f.SignedIn:
		return StateUnused
	}
	return StateReady
}

func (f AgentFacts) Failure() string {
	switch f.State() {
	case StateInstallFailed:
		return f.InstallFailed
	case StateSignInFailed:
		return f.SignInFailed
	}
	return ""
}

func (s State) Listed() State {
	switch s {
	case StateChecking, StateUnused, StateNoNode:
		return StateReady
	case StateInstallFailed:
		return StateAbsent
	}
	return s
}

func (s State) Failed() bool {
	return s == StateInstallFailed || s == StateSignInFailed
}

func (s State) PhoneNote(label, size, failure string) string {
	switch s {
	case StateAbsent:
		return label + " installs when you send" + sized(", ", size) + ". It may ask you to sign in on your Mac."
	case StateInstalling:
		return label + " is installing on your Mac. It may then ask you to sign in there."
	case StateInstallFailed:
		return InstallFailedNote(label, failure)
	case StateSignIn, StateSignInFailed:
		return label + " needs you to sign in on your Mac."
	}
	return ""
}

func InstallFailedNote(label, failure string) string {
	return "Couldn’t install " + label + ". " + failure
}

func (s State) Word(size string) string {
	switch s {
	case StateAbsent:
		return "install" + sized(" · ", size)
	case StateInstalling:
		return "installing…"
	case StateInstallFailed:
		return "couldn’t install"
	case StateSignIn:
		return "sign in"
	case StateSigningIn:
		return "signing in…"
	case StateSignInFailed:
		return "sign-in failed"
	case StateNoNode:
		return "needs Node"
	}
	return ""
}

func (s State) Line(picked bool, size, failure string) AgentLine {
	switch s {
	case StateReady:
		return AgentLine{Text: "Ready."}
	case StateChecking:
		return AgentLine{Text: "Checking…"}
	case StateUnused:
		return AgentLine{Text: "Installed. The first session may ask you to sign in."}
	case StateAbsent:
		return AgentLine{Text: absentText(picked, size), Fix: FixInstall, Button: "Install"}
	case StateInstalling:
		return AgentLine{Text: "Installing" + sized(", ", size) + "…"}
	case StateInstallFailed:
		return AgentLine{Lead: InstallFailedLead, Tone: ToneDanger, Text: failure, Fix: FixInstall, Button: "Try again"}
	case StateSignIn:
		tone := ""
		if picked {
			tone = ToneWarning
		}
		return AgentLine{Lead: "Needs sign-in.", Tone: tone, Fix: FixSignIn, Button: "Sign in…"}
	case StateSigningIn:
		return AgentLine{Text: "Signing in. Finish in your browser.", Fix: FixCancel, Button: "Cancel"}
	case StateSignInFailed:
		return AgentLine{Lead: SignInFailedLead, Tone: ToneDanger, Text: failure, Fix: FixSignIn, Button: "Try again"}
	}
	return AgentLine{}
}

func absentText(picked bool, size string) string {
	switch {
	case picked:
		return "Not installed. Your next session installs it" + sized(", ", size) + "."
	case size == "":
		return "Not installed."
	}
	return "Not installed. It takes " + size + "."
}

func sized(sep, size string) string {
	if size == "" {
		return ""
	}
	return sep + size
}

type SignInEnd struct {
	Canceled bool
	Late     bool
	Login    Login
	Waits    bool
	Failed   bool
	Output   string
}

func (e SignInEnd) Failure() string {
	switch {
	case e.Canceled, e.Login.In && !e.Waits:
		return ""
	case e.Late:
		return notFinished
	case e.Failed:
		return cmp.Or(lastLine(e.Output), signInEnded)
	case e.Login.Known && !e.Login.In:
		return signInEnded
	}
	return ""
}

func InstallReason(output string) string {
	if slices.ContainsFunc(npmOfflineCodes, func(code string) bool { return strings.Contains(output, code) }) {
		return npmOffline
	}
	switch {
	case strings.Contains(output, "ENOSPC"):
		return diskFull
	case strings.Contains(output, "signal: killed"):
		return notFinished
	}
	first := ""
	for line := range strings.Lines(output) {
		line = strings.TrimSpace(line)
		text, own := strings.CutPrefix(line, npmErrorPrefix)
		text = strings.TrimSpace(text)
		if own && text != "" && !slices.ContainsFunc(npmDetailWords, func(w string) bool { return strings.HasPrefix(text, w) }) {
			return texts.Clip(strings.TrimPrefix(text, "notarget "), reasonRunes)
		}
		if first == "" {
			first = line
		}
	}
	return texts.Clip(first, reasonRunes)
}

func lastLine(text string) string {
	last := ""
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" {
			last = line
		}
	}
	return texts.Clip(last, reasonRunes)
}

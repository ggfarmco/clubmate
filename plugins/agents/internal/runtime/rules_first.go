package runtime

const (
	SetupChecking    = "checking"
	SetupOK          = "ok"
	SetupNodeMissing = "node_missing"
	SetupNodeOld     = "node_old"
	SetupSignedOut   = "signed_out"
	SetupGitMissing  = "git_missing"

	FirstPick    First = "pick"
	FirstNode    First = "node"
	FirstWaiting First = "waiting"
	FirstGated   First = "gated"
	FirstChoice  First = "choice"
	FirstSignIn  First = "signIn"
	FirstGit     First = "git"
	FirstStart   First = "start"
)

type First string

type SetupFacts struct {
	Checked    bool
	Node       string
	GitMissing bool
	SignedOut  bool
	Picked     bool
	ChoiceOpen bool
}

type FirstFacts struct {
	Setup     SetupFacts
	SigningIn bool
	Gated     bool
	Fresh     bool
}

func (f SetupFacts) State() string {
	switch {
	case !f.Checked:
		return SetupChecking
	case f.Node != "":
		return f.Node
	case f.SignedOut && f.Picked && !f.ChoiceOpen:
		return SetupSignedOut
	case f.GitMissing:
		return SetupGitMissing
	}
	return SetupOK
}

func (f FirstFacts) Screen() First {
	s := f.Setup
	needed := s.Checked && s.SignedOut && (s.Picked || f.Gated)
	switch {
	case s.Node != "":
		return FirstNode
	case needed && f.SigningIn:
		return FirstWaiting
	case needed && f.Gated && (s.ChoiceOpen || !s.Picked):
		return FirstGated
	case needed && s.ChoiceOpen:
		return FirstChoice
	case needed:
		return FirstSignIn
	case s.GitMissing:
		return FirstGit
	case f.Fresh:
		return FirstStart
	}
	return FirstPick
}

func (f FirstFacts) Offers() bool {
	return f.Setup.ChoiceOpen && !f.Gated
}
